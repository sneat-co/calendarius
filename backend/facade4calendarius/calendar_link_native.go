package facade4calendarius

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	dbo "github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/internal/googlecal"
	"github.com/sneat-co/sneat-go-core/facade"
)

func nativeSource(f googlecal.Fact) (*dbo.HappeningDbo, error) {
	slot := new(dbo.HappeningSlot)
	for _, at := range []time.Time{f.Start, f.End} {
		actual, ok := agendaInstant(at.Format(time.DateOnly), at.Format("15:04"), "", at.Location())
		if !ok || !actual.Equal(at) {
			return nil, googlecal.ErrViewOnly
		}
	}
	if !f.Start.Before(f.End) || f.End.Format("15:04") <= f.Start.Format("15:04") {
		return nil, googlecal.ErrViewOnly
	}
	slot.Start = dbo.DateTime{Date: f.Start.Format(time.DateOnly), Time: f.Start.Format("15:04")}
	slot.End = dbo.DateTime{Date: f.WeeklyThrough, Time: f.End.Format("15:04")}
	slot.TimeZone = f.Start.Location().String()
	slot.Repeats = dbo.RepeatPeriodOnce
	h := new(dbo.HappeningDbo)
	h.Status, h.Title, h.Type = dbo.HappeningStatusActive, f.Title, dbo.HappeningTypeSingle
	if f.WeeklyThrough != "" {
		h.Type = dbo.HappeningTypeRecurring
		slot.Repeats = dbo.RepeatPeriodWeekly
		slot.Weekdays = []string{strings.ToLower(f.Start.Weekday().String()[:2])}
	}
	h.Slots = map[string]*dbo.HappeningSlot{"s1": slot}
	if strings.ContainsAny(h.Title, "\n\r\x00") || h.HappeningBase.Validate() != nil {
		return nil, googlecal.ErrViewOnly
	}
	return h, nil
}
func firstSlot(h *dbo.HappeningDbo) (string, *dbo.HappeningSlot) {
	for k, s := range h.Slots {
		return k, s
	}
	return "", nil
}
func linkSummary(h *dbo.HappeningDbo) *linkFields {
	_, slot := firstSlot(h)
	result := &linkFields{Title: h.Title, Start: slot.Start.Date + " " + slot.Start.Time, End: slot.End.Time, Cancelled: h.Status == dbo.HappeningStatusCanceled}
	if h.Type == dbo.HappeningTypeRecurring {
		result.Through = slot.End.Date
	}
	return result
}
func (v *linkReview) checkTarget(ctx context.Context, tx dal.ReadTransaction) error {
	h := v.existing.Data
	if h.Status != dbo.HappeningStatusActive || h.Kind != "" || h.SourceLinkedDateTask != nil || len(h.Slots) != 1 || !h.Adjustments.IsEmpty() || dal4calendarius.GuardManagedEntry(h) != nil {
		return facade.ErrConflict
	}
	_, s := firstSlot(h)
	if s == nil || s.Start.Date == "" || s.Start.Time == "" || s.End.Time == "" || s.TimeZone != "" && s.TimeZone != v.view.Zone || s.UTCOffset != "" || s.EndUTCOffset != "" {
		return facade.ErrConflict
	}
	if !v.source.Cancelled {
		_, want := firstSlot(v.proposed)
		if h.Type != v.proposed.Type || s.Repeats != want.Repeats || !slices.Equal(s.Weekdays, want.Weekdays) || h.Type == dbo.HappeningTypeRecurring && (s.Start.Date != want.Start.Date || s.End.Date != want.End.Date) || h.Type == dbo.HappeningTypeSingle && s.End.Date != "" && s.End.Date != s.Start.Date {
			return facade.ErrConflict
		}
	}
	if h.Type == dbo.HappeningTypeRecurring {
		var req exportRequest
		req.SpaceID = v.request.SpaceID
		req.HappeningID = v.view.Target
		days, err := exportAdjustments(ctx, tx, req)
		if err != nil || len(days) > 0 {
			return facade.ErrConflict
		}
	}
	return nil
}
func (v *linkReview) updateTarget(ctx context.Context, tx dal.ReadwriteTransaction, params *linkParams) error {
	h := v.existing.Data
	r := v.request
	var changes []update.Update
	if v.source.Cancelled {
		switch r.Cancellation {
		case "cancel":
			changes = h.MarkAsCanceled(CreateCancellation(params.UserID(), ""))
		case "keep":
		default:
			return facade.ErrConflict
		}
	} else {
		if r.Title != "source" && r.Title != "keep" || r.Time != "source" && r.Time != "keep" {
			return facade.ErrConflict
		}
		if r.Title == "source" {
			h.Title = v.proposed.Title
		}
		if r.Time == "source" {
			key, old := firstSlot(h)
			old.HappeningSlotTiming = v.proposed.Slots["s1"].HappeningSlotTiming
			changes = append(changes, update.ByFieldPath([]string{"slots", key}, old))
			if h.Type == dbo.HappeningTypeSingle {
				h.Dates = []string{old.Start.Date}

			}
		}
	}
	// Write the current title even when retaining both fields. This fences two
	// competing claims on the same target without adding a field to it.
	changes = append(changes, update.ByFieldName("title", h.Title))
	if h.Version > 0 {
		h.Version++
		changes = append(changes, update.ByFieldName("version", h.Version))
	}
	if err := h.Validate(); err != nil {
		return facade.ErrConflict
	}
	if h.Type == dbo.HappeningTypeSingle && r.Time == "source" && !v.source.Cancelled {
		changes = append(changes, h.UpdatesWhenDatesChanged()...)
	}
	if h.Type == dbo.HappeningTypeRecurring {
		brief := dbo.NewCalendarHappeningBriefFromDbo(h)
		params.SpaceModuleEntry.Record.MarkAsChanged()
		params.SpaceModuleUpdates = append(params.SpaceModuleUpdates, update.ByFieldPath([]string{dbo.RecurringHappeningsField, v.view.Target}, brief))
	}
	v.view.Native = linkSummary(h)
	return tx.Update(ctx, v.existing.Key, changes)
}
func (v *linkReview) commit(ctx context.Context, tx dal.ReadwriteTransaction, params *linkParams, c CalendarConnections) error {
	r, d, state := v.request, v.decision, v.view.State
	account := digest(v.settings.Google.Reader.Subject)
	switch r.Action {
	case "match", "publish", "suppress":
		if state == "matched" && !v.view.OwnerCopy || state == "candidate" && r.Action == "match" {
			g := &v.settings.Google
			if g.Matches == nil {
				g.Matches = map[string]string{}
			}
			key := personalKey(account, r.SpaceID, v.view.Target)
			if r.Action == "publish" {
				delete(g.Matches, key)
			} else {
				g.Matches[key] = matchProof(v.ref.Identity, d)
			}
			return c.save(ctx, tx, v.settings)
		}
		if r.Action == "match" || state == "candidate" || d.Target == "" {
			return facade.ErrConflict
		}
		d.Publish = r.Action == "publish"
	case "unlink":
		if state != "link" {
			return facade.ErrConflict
		}
		d.Mode = "ended"
		d.Lookup = ""
	default:
		switch r.Action {
		case "import":
			if state != "new" {
				return facade.ErrConflict
			}
		case "link":
			if state == "link" || state == "candidate" || state == "matched" {
				return facade.ErrConflict
			}
		case "apply":
			if state != "link" {
				return facade.ErrConflict
			}
		}
		if v.view.Target == "" {
			created, err := createHappeningTx(ctx, tx, v.proposed, params)
			if err != nil {
				return err
			}
			v.view.Target = created.ID
			v.view.Native = linkSummary(v.proposed)
		} else if err := v.updateTarget(ctx, tx, params); err != nil {
			return err
		}
		if d.Target == "" {
			v.claim.TargetIDs = append(v.claim.TargetIDs, v.view.Target)
		}
		d.Scope, d.Target, d.Original = r.Scope, v.view.Target, v.source.Original
		d.Mode = "link"
		if r.Action == "link" {
			d.Lookup = r.Reference
		}
		if r.Scope == "series" && r.Action == "link" {
			ref := v.ref
			ref.ID, ref.Original = v.source.Series, ""
			value, err := c.reference(v.settings.userID, r.SpaceID, ref)
			if err != nil {
				return err
			}
			d.Lookup = value
		}
		if r.Action == "import" {
			d.Mode = "import"
			d.Lookup = ""
		}
		d.Epoch, d.Authority = v.ref.Epoch, v.authority
		d.Source, d.Native = fingerprint(v.view.Source), fingerprint(v.view.Native)
	}
	d.Last = v.requestHash
	v.claim.Choices[v.key] = d
	return saveClaim(ctx, tx, v.record, &v.claim)
}
