package facade4calendarius

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

// RecurringFacade implements the public recurring-happenings contract over a
// Calendarius database. Consumers receive projections, never Calendarius DBOs.
type RecurringFacade struct {
	db             dal.DB
	writeAuthorize RecurringWriteAuthorizer
}

// NewRecurringFacade constructs the recurring-happenings contract facade.
func NewRecurringFacade(db dal.DB) *RecurringFacade {
	return &RecurringFacade{db: db}
}

func recurringHappeningKey(spaceID, happeningID string) *dalrecord.Key {
	spaceKey := dalrecord.NewKeyWithID(dbo4spaceus.SpacesCollection, spaceID)
	extKey := dalrecord.NewKeyWithParentAndID(spaceKey, "ext", const4calendarius.ExtensionID)
	return dalrecord.NewKeyWithParentAndID(extKey, const4calendarius.HappeningsCollection, happeningID)
}

func recurringProjection(spaceID, id string, dbo *dbo4calendarius.HappeningDbo) calendariusmodels.RecurringHappening {
	extensions := make(map[string]json.RawMessage, len(dbo.Ext))
	for extensionID, data := range dbo.Ext {
		switch data := data.(type) {
		case json.RawMessage: // Compatibility with records written before object storage.
			extensions[string(extensionID)] = append(json.RawMessage(nil), data...)
		case []byte: // Firestore decoders may expose the legacy RawMessage as bytes.
			extensions[string(extensionID)] = append(json.RawMessage(nil), data...)
		case []any:
			// Firestore encoded the old json.RawMessage alias as an arrayValue of
			// integer codepoints. Decode that exact legacy representation while
			// retaining ordinary JSON arrays as arrays.
			if legacy, ok := legacyRawMessage(data); ok {
				extensions[string(extensionID)] = legacy
				break
			}
			encoded, err := json.Marshal(data)
			if err == nil {
				extensions[string(extensionID)] = encoded
			}
		default:
			encoded, err := json.Marshal(data)
			if err == nil {
				extensions[string(extensionID)] = encoded
			}
		}
	}
	return calendariusmodels.RecurringHappening{
		ID:           id,
		SpaceID:      spaceID,
		Active:       dbo.Status == dbo4calendarius.HappeningStatusActive,
		Extensions:   extensions,
		Participants: append([]string(nil), dbo.ParticipantIDs...),
		Version:      dbo.Version,
	}
}

func legacyRawMessage(values []any) (json.RawMessage, bool) {
	data := make([]byte, len(values))
	for i, value := range values {
		var codepoint int64
		switch value := value.(type) {
		case int:
			codepoint = int64(value)
		case int64:
			codepoint = value
		case float64:
			codepoint = int64(value)
			if float64(codepoint) != value {
				return nil, false
			}
		default:
			return nil, false
		}
		if codepoint < 0 || codepoint > 255 {
			return nil, false
		}
		data[i] = byte(codepoint)
	}
	if !json.Valid(data) {
		return nil, false
	}
	return json.RawMessage(data), true
}

// ListActiveRecurring returns active recurring happenings of the requested
// kind across every Space. Happenings live under
// spaces/{spaceID}/ext/calendarius/happenings, so this is a collection-group
// query (a root "happenings" query matches nothing in Firestore).
func (f *RecurringFacade) ListActiveRecurring(ctx context.Context, kind string) ([]calendariusmodels.RecurringHappening, error) {
	query := dal.From(dal.NewCollectionGroupRef(const4calendarius.HappeningsCollection, "")).
		NewQuery().
		SelectIntoRecord(func() dalrecord.Record {
			return dalrecord.NewRecordWithData(
				dalrecord.NewIncompleteKey(const4calendarius.HappeningsCollection, reflect.String, nil),
				new(dbo4calendarius.HappeningDbo),
			).SetError(nil)
		})
	records, err := dal.ExecuteQueryAndReadAllToRecords(ctx, query, f.db)
	if err != nil {
		return nil, fmt.Errorf("list recurring happenings: %w", err)
	}
	result := make([]calendariusmodels.RecurringHappening, 0, len(records))
	for _, record := range records {
		dbo, _ := record.Data().(*dbo4calendarius.HappeningDbo)
		if dbo == nil || dbo.Type != dbo4calendarius.HappeningTypeRecurring || dbo.Status != dbo4calendarius.HappeningStatusActive || string(dbo.Kind) != kind {
			continue
		}
		if spaceID, id, ok := calendariusHappeningLocation(record.Key()); ok {
			result = append(result, recurringProjection(spaceID, id, dbo))
		}
	}
	return result, nil
}

// calendariusHappeningLocation extracts (spaceID, happeningID) from a
// collection-group key, accepting both a parent-chained key and a key whose
// ID is the full "spaces/{s}/ext/calendarius/happenings/{id}" path. Keys of
// other modules' "happenings" collections are rejected.
func calendariusHappeningLocation(key *dalrecord.Key) (spaceID, happeningID string, ok bool) {
	if key == nil {
		return "", "", false
	}
	id := fmt.Sprint(key.ID)
	segments := strings.Split(id, "/")
	if len(segments) == 1 {
		var parents []string
		for parent := key.Parent(); parent != nil; parent = parent.Parent() {
			parents = append([]string{parent.Collection(), fmt.Sprint(parent.ID)}, parents...)
		}
		segments = append(append(parents, key.Collection()), id)
	}
	if len(segments) != 6 || segments[0] != dbo4spaceus.SpacesCollection || segments[2] != "ext" ||
		segments[3] != string(const4calendarius.ExtensionID) || segments[4] != const4calendarius.HappeningsCollection ||
		segments[1] == "" || segments[5] == "" {
		return "", "", false
	}
	return segments[1], segments[5], true
}

// GetRecurring returns one recurring happening projection.
func (f *RecurringFacade) GetRecurring(ctx context.Context, spaceID, happeningID string) (calendariusmodels.RecurringHappening, error) {
	dbo := new(dbo4calendarius.HappeningDbo)
	record := dalrecord.NewRecordWithData(recurringHappeningKey(spaceID, happeningID), dbo)
	if err := f.db.Get(ctx, record); err != nil {
		return calendariusmodels.RecurringHappening{}, err
	}
	if dbo.Type != dbo4calendarius.HappeningTypeRecurring {
		return calendariusmodels.RecurringHappening{}, fmt.Errorf("happening %s is not recurring", happeningID)
	}
	return recurringProjection(spaceID, happeningID, dbo), nil
}

// SetExtensionData updates one extension-owned blob without changing calendar
// fields. Validation failures wrap calendariusmodels.ErrInvalidRecurringRequest
// and come before anything is read or authorized; a key owned by a managing
// extension is refused with dal4calendarius.ManagedEntryError.
func (f *RecurringFacade) SetExtensionData(ctx context.Context, spaceID, happeningID, extensionID string, data json.RawMessage) error {
	if err := calendariusmodels.ValidateRecurringSpaceID(spaceID); err != nil {
		return err
	}
	if err := calendariusmodels.ValidateRecurringHappeningID(happeningID); err != nil {
		return err
	}
	if strings.TrimSpace(extensionID) == "" {
		return fmt.Errorf("%w: extensionID is required", calendariusmodels.ErrInvalidRecurringRequest)
	}
	if err := calendariusmodels.ValidateRecurringExtensionData(data); err != nil {
		return err
	}
	var decoded map[string]any
	_ = json.Unmarshal(data, &decoded) // a JSON object: validated above
	if err := dal4calendarius.RefuseManagedExtKeys(map[string]json.RawMessage{extensionID: data}); err != nil {
		return err
	}
	actorUID := recurringContextActor(ctx)
	return f.db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := f.authorizeRecurringWrite(ctx, tx, RecurringWriteRequest{SpaceID: spaceID, ActorUID: actorUID, HappeningID: happeningID, Action: RecurringWriteSetExtension}); err != nil {
			return err
		}
		dbo := new(dbo4calendarius.HappeningDbo)
		record := dalrecord.NewRecordWithData(recurringHappeningKey(spaceID, happeningID), dbo)
		if err := tx.Get(ctx, record); err != nil {
			return err
		}
		// A managed show's ext is the managing extension's: no other key joins it.
		if err := dal4calendarius.GuardManagedEntry(dbo); err != nil {
			return err
		}
		if dbo.Ext == nil {
			dbo.Ext = make(map[coretypes.ExtID]any)
		}
		dbo.Ext[coretypes.ExtID(extensionID)] = decoded
		return tx.Set(ctx, record)
	})
}

// ExpandOccurrences implements contract4calendarius.RecurringHappeningsFacade:
// each slot uses its own stored IANA zone (timezone is the fallback for legacy
// slots), and per-date day records (cancellations, reschedules) are applied.
func (f *RecurringFacade) ExpandOccurrences(ctx context.Context, spaceID, happeningID, timezone string, from, to time.Time) ([]calendariusmodels.Occurrence, error) {
	var fallback *time.Location
	if timezone != "" {
		var err error
		if fallback, err = calendariusmodels.LoadRecurringTimeZone(timezone); err != nil {
			return nil, err
		}
	}
	dbo := new(dbo4calendarius.HappeningDbo)
	record := dalrecord.NewRecordWithData(recurringHappeningKey(spaceID, happeningID), dbo)
	if err := f.db.Get(ctx, record); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if dbo.Status == dbo4calendarius.HappeningStatusDeleted || dbo.Status == dbo4calendarius.HappeningStatusArchived {
		return nil, nil
	}
	dates, err := dbo4calendarius.RecurringDisplayDates(dbo.Slots, from, to, fallback)
	if err != nil {
		return nil, err
	}
	days := make(map[string]*dbo4calendarius.CalendarDayDbo, len(dates))
	if len(dates) != 0 {
		records := make([]dalrecord.Record, 0, len(dates))
		for _, date := range dates {
			day := dbo4calendarius.NewCalendarDayEntry(coretypes.SpaceID(spaceID), date)
			days[date] = day.Data
			records = append(records, day.Record)
		}
		if err := f.db.GetMulti(ctx, records); err != nil {
			return nil, fmt.Errorf("load calendar days: %w", err)
		}
	}
	if err := loadAmbiguousMoveSources(ctx, f.db, coretypes.SpaceID(spaceID), days, from, to, false, func(moved dbo4calendarius.MovedOccurrence) bool {
		slot := dbo.Slots[moved.SlotID]
		return moved.HappeningID == happeningID && slot != nil && slot.Repeats == dbo4calendarius.RepeatPeriodWeekly
	}); err != nil {
		return nil, fmt.Errorf("load moved occurrence sources: %w", err)
	}
	expanded, err := dbo4calendarius.ExpandRecurring(happeningID, dbo.Slots, &dbo.Adjustments, days, from, to, fallback)
	if err != nil {
		return nil, err
	}
	result := make([]calendariusmodels.Occurrence, 0, len(expanded))
	for _, occurrence := range expanded {
		result = append(result, calendariusmodels.Occurrence{
			Start: occurrence.Start, End: occurrence.End,
			HappeningID: happeningID, SlotID: occurrence.SlotID, LocalDate: occurrence.LocalDate,
			OriginalStart: occurrence.OriginalStart, Cancelled: occurrence.Cancelled || dbo.Status == dbo4calendarius.HappeningStatusCanceled, Rescheduled: occurrence.Rescheduled,
		})
	}
	return result, nil
}
