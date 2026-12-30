package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/internal/googlecal"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

const sourcesCollection = "calendariusSources"

type linkCommand = dto4calendarius.CalendarLinkCommand
type comparison = dto4calendarius.CalendarComparison
type linkFields = dto4calendarius.LinkFields

type calendarClaim struct {
	recordID  string                      // Query metadata only. Never persisted.
	Owner     string                      `firestore:"owner" json:"owner"`
	Identity  string                      `firestore:"identity" json:"identity"`
	Account   string                      `firestore:"account" json:"account"`
	TargetIDs []string                    `firestore:"targetIDs" json:"targetIDs"`
	Choices   map[string]calendarDecision `firestore:"choices" json:"choices"`
}
type calendarDecision struct {
	Target, Scope, Mode, Epoch string
	Lookup                     string
	Authority                  calendarMembership
	Original                   string
	Source, Native             fieldPrints
	Publish                    bool
	Last                       string
}
type fieldPrints struct{ Title, Schedule, Status string }

func digest(values ...any) string {
	data, _ := json.Marshal(values)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func fingerprint(f *linkFields) fieldPrints {
	return fieldPrints{digest(f.Title), digest(f.Start, f.End, f.Through), digest(f.Cancelled)}
}
func (p fieldPrints) changes(f *linkFields) (fields []string) {
	now := fingerprint(f)
	if p.Title != now.Title {
		fields = append(fields, "title")
	}
	if p.Schedule != now.Schedule {
		fields = append(fields, "time")
	}
	if p.Status != now.Status {
		fields = append(fields, "cancellation")
	}
	return
}
func sourceKey(sid coretypes.SpaceID, uid, organizer string) string {
	return "src_" + digest(sid, uid, organizer)
}
func claimRecord(sid coretypes.SpaceID, key string, c *calendarClaim) record.Record {
	return record.NewRecordWithData(dbo4spaceus.NewSpaceModuleItemKey(sid, moduleID, sourcesCollection, key), c)
}
func saveClaim(ctx context.Context, tx dal.ReadwriteTransaction, rec record.Record, c *calendarClaim) error {
	data, _ := json.Marshal(c)
	if len(data) > 250000 || len(c.Choices) > 100 {
		return errCalendarLimit
	}
	return tx.Set(ctx, rec)
}
func (c calendarClaim) choice(original, scope string) (string, calendarDecision, error) {
	key := digest(original)
	if d, ok := c.Choices[key]; ok && d.Scope == scope {
		return key, d, nil
	}
	// Never extend a series across previously materialized exceptions. A
	// different original instance may be claimed independently by its owner.
	for _, d := range c.Choices {
		if d.Scope != "one" || scope != "one" || d.Original == original {
			return "", calendarDecision{}, facade.ErrConflict
		}
	}
	return key, calendarDecision{}, nil
}

// An organizer or invitation UID change must not let an already bound
// provider ID start a second claim. The first matching document suffices
// to refuse an insert. This query uses the automatic single-field index.
func rejectRegroup(ctx context.Context, tx dal.ReadTransaction, sid coretypes.SpaceID, identity string) error {
	parent := coretypes.NewSpaceModuleKey(sid, moduleID)
	q := dal.From(dal.NewCollectionRef(sourcesCollection, "", parent)).NewQuery().WhereField("identity", dal.Equal, identity).Limit(1).SelectIntoRecord(func() record.Record {
		return record.NewRecordWithIncompleteKey(sourcesCollection, reflect.String, new(calendarClaim))
	})
	found, err := dal.ExecuteQueryAndReadAllToRecords(ctx, q, tx)
	if err != nil || len(found) > 0 {
		return facade.ErrConflict
	}
	return nil
}

func claimsFor(ctx context.Context, tx dal.ReadTransaction, sid coretypes.SpaceID, ids []string) ([]*calendarClaim, error) {
	parent := coretypes.NewSpaceModuleKey(sid, moduleID)
	q := dal.From(dal.NewCollectionRef(sourcesCollection, "", parent)).NewQuery().WhereArrayContainsAny("targetIDs", ids).Limit(31).SelectIntoRecord(func() record.Record {
		return record.NewRecordWithIncompleteKey(sourcesCollection, reflect.String, new(calendarClaim))
	})
	records, err := dal.ExecuteQueryAndReadAllToRecords(ctx, q, tx)
	if err != nil || len(records) > 30 {
		return nil, errPrivateCalendar
	}
	result := make([]*calendarClaim, 0, len(records))
	for _, r := range records {
		claim := r.Data().(*calendarClaim)
		claim.recordID = r.Key().ID.(string)
		result = append(result, claim)
	}
	return result, nil
}

// Personal confirmations never affect another recipient's delivery.
func matchProof(identity string, d calendarDecision) string {
	return digest(identity, d.Original, d.Scope)
}
func personalKey(account string, sid coretypes.SpaceID, id string) string {
	return digest(account, sid, id)
}
func (g googleSettings) filterCopies(ctx context.Context, tx dal.ReadTransaction, uid string, sid coretypes.SpaceID, a *agenda) error {
	ids := make([]string, len(a.items))
	for i, item := range a.items {
		ids[i] = item.EventID
	}
	omit, err := g.suppressedIDs(ctx, tx, uid, sid, ids)
	if err != nil {
		return err
	}
	a.items = slices.DeleteFunc(a.items, func(item agendaItem) bool { return omit[item.EventID] })
	return nil
}

// Preview and delivery must agree about which copies to hide. Preview
// supplies only the distinct choices on the visible page, never all links.
func (g googleSettings) suppressedIDs(ctx context.Context, tx dal.ReadTransaction, uid string, sid coretypes.SpaceID, ids []string) (map[string]bool, error) {
	account := digest(g.Destination.Subject)
	omit := map[string]bool{}
	for _, id := range ids {
		if g.Matches[personalKey(account, sid, id)] != "" {
			omit[id] = true
		}
	}
	slices.Sort(ids)
	for page := range slices.Chunk(slices.Compact(ids), 30) {
		claims, err := claimsFor(ctx, tx, sid, page)
		if err != nil {
			return nil, err
		}
		for _, claim := range claims {
			if claim.Owner != uid || claim.Account != account {
				continue
			}
			for _, d := range claim.Choices {
				// For the owner there is one preference per target. An
				// additional personal match proves recognition only.
				omit[d.Target] = !d.Publish
			}
		}
	}
	return omit, nil
}

// References are short-lived, authenticated and bound to this session's
// private choices, the caller, and the destination Space.
type sourceRef struct {
	Key, ID, Epoch, Group, Identity, Original, Anchor string
	Expires                                           int64
}

func (r sourceRef) valid(g *googleSettings, stored bool) bool {
	return r.ID != "" && r.Epoch != "" && g.Sources.TitleAccess[r.Key] == r.Epoch && (stored || time.Now().Unix() < r.Expires)
}

type personalRow struct {
	googlecal.ExternalRow
	key, calendar string
}

func (c CalendarConnections) matchExternal(ctx context.Context, tx dal.ReadTransaction, sid coretypes.SpaceID, uid string, g *googleSettings, rows []personalRow, out *externalView, auth calendarMembership) error {
	claims := map[string]*calendarClaim{}
	var batch []record.Record
	for _, row := range rows {
		if row.UID == "" || row.Organizer == "" {
			continue
		}
		key := sourceKey(sid, row.UID, row.Organizer)
		if claims[key] == nil {
			claims[key] = new(calendarClaim)
			batch = append(batch, claimRecord(sid, key, claims[key]))
		}
	}
	if len(batch) > 0 {
		if err := tx.GetMulti(ctx, batch); err != nil {
			return errPrivateCalendar
		}
	}
	account := digest(g.Reader.Subject)
	for _, row := range rows {
		key := sourceKey(sid, row.UID, row.Organizer)
		claim := claims[key]
		display := row.Display
		identity := digest(row.calendar, row.Series)
		if claim != nil {
			anchor := ""
			for _, d := range claim.Choices {
				if d.Scope == "one" && d.Original != row.Original || d.Scope == "future" && row.Original < d.Original {
					continue
				}
				owned := claim.Owner == uid && claim.Identity == identity && claim.Account == account
				if row.ID != "" && (owned || g.Matches[personalKey(account, sid, d.Target)] == matchProof(identity, d)) {
					display.Recognized = true
					display.Scope = d.Scope
					if d.Scope == "future" {
						anchor = d.Original
					}
					if owned && d.Authority == auth && d.Mode == "link" && d.Epoch == g.Sources.TitleAccess[row.key] {
						display.LinkedTarget = d.Target
					}
				}
			}
			if row.ID != "" {
				ref := sourceRef{Anchor: anchor, Key: row.key, ID: row.ID, Group: key, Identity: identity, Original: row.Original, Epoch: g.Sources.TitleAccess[row.key], Expires: time.Now().Add(10 * time.Minute).Unix()}
				value, err := c.reference(uid, sid, ref)
				if err != nil {
					return err
				}
				display.Reference = value
				display.Repeated = row.Original != ""
			}
		}
		// Prior recognition is not proof of an identical current time.
		// Never hide a busy interval or imply availability on that basis.
		out.Events = append(out.Events, display)
	}
	return nil
}
