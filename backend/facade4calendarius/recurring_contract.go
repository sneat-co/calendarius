package facade4calendarius

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

// RecurringFacade implements the public recurring-happenings contract over a
// Calendarius database. Consumers receive projections, never Calendarius DBOs.
type RecurringFacade struct {
	db dal.DB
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

func recurringProjection(id string, dbo *dbo4calendarius.HappeningDbo) calendariusmodels.RecurringHappening {
	extensions := make(map[string]json.RawMessage, len(dbo.Ext))
	for extensionID, data := range dbo.Ext {
		extensions[string(extensionID)] = data
	}
	return calendariusmodels.RecurringHappening{
		ID:         id,
		Active:     dbo.Status == dbo4calendarius.HappeningStatusActive,
		Extensions: extensions,
	}
}

// ListActiveRecurring returns active recurring happenings of the requested kind.
func (f *RecurringFacade) ListActiveRecurring(ctx context.Context, kind string) ([]calendariusmodels.RecurringHappening, error) {
	query := dal.From(dal.NewRootCollectionRef(const4calendarius.HappeningsCollection, "")).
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
		id, _ := record.Key().ID.(string)
		if id != "" {
			result = append(result, recurringProjection(id, dbo))
		}
	}
	return result, nil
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
	return recurringProjection(happeningID, dbo), nil
}

// SetExtensionData updates one extension-owned blob without changing calendar fields.
func (f *RecurringFacade) SetExtensionData(ctx context.Context, spaceID, happeningID, extensionID string, data json.RawMessage) error {
	return f.db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		dbo := new(dbo4calendarius.HappeningDbo)
		record := dalrecord.NewRecordWithData(recurringHappeningKey(spaceID, happeningID), dbo)
		if err := tx.Get(ctx, record); err != nil {
			return err
		}
		if dbo.Ext == nil {
			dbo.Ext = make(map[coretypes.ExtID]json.RawMessage)
		}
		dbo.Ext[coretypes.ExtID(extensionID)] = data
		return tx.Set(ctx, record)
	})
}

// ExpandOccurrences delegates recurring-slot math to Calendarius.
func (f *RecurringFacade) ExpandOccurrences(ctx context.Context, spaceID, happeningID, timezone string, from, to time.Time) ([]calendariusmodels.Occurrence, error) {
	dbo := new(dbo4calendarius.HappeningDbo)
	record := dalrecord.NewRecordWithData(recurringHappeningKey(spaceID, happeningID), dbo)
	if err := f.db.Get(ctx, record); err != nil {
		if dalrecord.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	location := time.UTC
	if timezone != "" {
		if loaded, err := time.LoadLocation(timezone); err == nil {
			location = loaded
		}
	}
	expanded := dbo4calendarius.Occurrences(dbo.Slots, &dbo.Adjustments, from, to, location)
	result := make([]calendariusmodels.Occurrence, 0, len(expanded))
	for _, occurrence := range expanded {
		result = append(result, calendariusmodels.Occurrence{Start: occurrence.Start, End: occurrence.End})
	}
	return result, nil
}
