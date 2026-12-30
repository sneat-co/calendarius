package facade4calendarius

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/internal/googlecal"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

type linkParams = dal4spaceus.ModuleSpaceWorkerParams[*dbo4calendarius.CalendariusSpaceDbo]

const reviewConflict = "Already recognized or no longer available. Review your existing happenings. Nothing was changed."
const unsupportedSource = "View only. Check the original calendar. Import supports timed events on one day and simple weekly series of up to 100 dates in the Space time zone. Try just this occurrence if the series has exceptions."

func referenceBinding(uid string, sid coretypes.SpaceID) []byte {
	return []byte(fmt.Sprintf("external/%q/%q", uid, sid))
}
func (c CalendarConnections) reference(uid string, sid coretypes.SpaceID, ref sourceRef) (string, error) {
	raw, _ := json.Marshal(ref)
	encrypted, err := c.Cipher.Seal(raw, referenceBinding(uid, sid))
	if err != nil {
		return "", errPrivateCalendar
	}
	return base64.RawURLEncoding.EncodeToString(encrypted), nil
}
func (c CalendarConnections) readFact(ctx context.Context, r linkCommand, p *privateSettings, zone *time.Location, stored bool) (googlecal.Fact, sourceRef, string, error) {
	var ref sourceRef
	var zero googlecal.Fact
	g := &p.Google
	data, e := base64.RawURLEncoding.DecodeString(r.Reference)
	raw, e2 := c.Cipher.Open(data, referenceBinding(p.userID, r.SpaceID))
	if e != nil || e2 != nil || json.Unmarshal(raw, &ref) != nil || !ref.valid(g, stored) || g.ID != r.ConnectionID || g.Reader.Refresh == "" || g.ReadGeneration == "" || g.Delivery.Stopping != "" {
		return zero, ref, "", facade.ErrConflict
	}
	work, cancel := context.WithTimeout(ctx, deliveryLimit)
	defer cancel()
	client, err := c.Google.client().Service(work, g.Reader)
	if err != nil {
		return zero, ref, "", err
	}
	sources, err := googlecal.Catalog(work, client, g.ReadGeneration, g.Destination.CalendarID)
	if err != nil {
		return zero, ref, "", err
	}
	src, ok := sources[ref.Key]
	if !ok {
		return zero, ref, "", facade.ErrConflict
	}
	fact, err := src.ReadFact(work, client, ref.ID, r.Scope, zone)
	key := digest(src.ID, fact.Series)
	if err == nil && (ref.Group != sourceKey(r.SpaceID, fact.UID, fact.Organizer) || ref.Identity != key || r.Scope != "series" && ref.Original != fact.Original) {
		return zero, ref, "", facade.ErrConflict
	}
	return fact, ref, key, err
}

type linkReview struct {
	view      comparison
	request   linkCommand
	source    googlecal.Fact
	ref       sourceRef
	authority calendarMembership
	settings  *privateSettings
	claim     calendarClaim
	record    record.Record
	decision  calendarDecision
	key       string
	existing  dbo4calendarius.HappeningEntry
	proposed  *dbo4calendarius.HappeningDbo
}

func (c CalendarConnections) Link(ctx facade.ContextWithUser, r linkCommand) (comparison, error) {
	var result, zero comparison
	if err := r.Validate(); err != nil {
		return zero, err
	}
	if !c.googleEnabled() {
		return zero, errPrivateCalendar
	}
	err := dal4spaceus.RunModuleSpaceWorkerWithUserCtx(ctx, r.SpaceID, moduleID, new(dbo4calendarius.CalendariusSpaceDbo),
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *linkParams) error {
			result = zero
			if err := dal4calendarius.CheckUngatedSpaceWrite(params.Space.Data); err != nil {
				return err
			}
			auth, err := publicationMembership(ctx, tx, params.SpaceWorkerParams)
			if err != nil {
				return err
			}
			tz := params.Space.Data.Timezone
			if tz == nil || tz.Iana == "" {
				return errPrivateCalendar
			}
			zone, err := time.LoadLocation(tz.Iana)
			if err != nil {
				return errPrivateCalendar
			}
			uid := params.UserID()
			p, err := c.load(ctx, tx, uid)
			if err != nil {
				return err
			}
			current := r
			var known *calendarClaim
			if current.Reference == "" {
				if current.ConnectionID == "" {
					current.ConnectionID = p.Google.ID
				}
				known, err = loadLinkedTarget(ctx, tx, p, auth, &current)
				if err != nil {
					return err
				}
			}
			fact, ref, identity, err := c.readFact(ctx, current, p, zone, known != nil)
			if err != nil {
				return err
			}
			review := linkReview{authority: auth, request: current, settings: p, ref: ref, source: fact, view: comparison{Zone: zone.String()}}
			if known != nil {
				review.claim = *known
			}
			if err = review.prepare(ctx, tx, identity); err != nil {
				return err
			}
			if r.Action != "preview" && !review.view.Saved {
				if review.view.Preview == "" || r.Preview != review.view.Preview {
					return facade.ErrConflict
				}
				if err = review.commit(ctx, tx, params, c); err != nil {
					return err
				}
				review.view.Saved = true
			}
			result = review.view
			return nil
		})
	if errors.Is(err, googlecal.ErrViewOnly) {
		return comparison{Problem: unsupportedSource}, nil
	}
	if errors.Is(err, facade.ErrConflict) {
		return comparison{Problem: reviewConflict}, nil
	}
	if err != nil {
		return zero, errPrivateCalendar
	}
	return result, nil
}

func (v *linkReview) prepare(ctx context.Context, tx dal.ReadTransaction, identity string) error {
	r, f := v.request, v.source
	uid, account := v.settings.userID, digest(v.settings.Google.Reader.Subject)
	c := &v.claim
	v.record = claimRecord(r.SpaceID, sourceKey(r.SpaceID, f.UID, f.Organizer), c)
	if c.Owner == "" {
		if err := tx.Get(ctx, v.record); record.IsNotFound(err) {
			*c = calendarClaim{Owner: uid, Account: account, Identity: identity, Choices: map[string]calendarDecision{}}
		} else if err != nil {
			return err
		}
	}
	var err error
	v.key, v.decision, err = c.choice(f.Original, r.Scope)
	if err != nil {
		return err
	}
	d := v.decision
	owner := c.Owner == uid && c.Account == account && c.Identity == identity
	v.view.State = "new"
	if !owner {
		// A cross-account grouping is only a candidate, never proof. Require
		// a user-selected, accessible target before exposing a match.
		if r.Target == "" || d.Target != r.Target || c.Owner == uid {
			return facade.ErrConflict
		}
		v.view.State = "candidate"
		if v.settings.Google.Matches[personalKey(account, r.SpaceID, r.Target)] {
			v.view.State = "matched"
			v.view.Suppressed = true
		}
	} else if d.Target != "" {
		if r.Target != "" && r.Target != d.Target {
			return facade.ErrConflict
		}
		v.view.State = d.Mode
		v.view.Suppressed = !d.Publish
		if d.Mode == "link" && (d.Authority != v.authority || d.Epoch != v.ref.Epoch) {
			v.view.State = "ended"
		}
	}
	v.view.Target = r.Target
	if d.Target != "" {
		v.view.Target = d.Target
	}
	if f.Cancelled {
		if !owner || d.Mode != "link" || v.view.State != "link" {
			return facade.ErrConflict
		}
		v.view.Source = &linkFields{Cancelled: true}
	} else {
		v.proposed, err = nativeSource(f)
		if err != nil {
			return err
		}
		v.view.Source = linkSummary(v.proposed)
	}
	if id := v.view.Target; id != "" {
		v.existing = dbo4calendarius.NewHappeningEntry(r.SpaceID, id)
		if err = tx.Get(ctx, v.existing.Record); err != nil {
			return facade.ErrConflict
		}
		if err = v.checkTarget(ctx, tx); err != nil {
			return err
		}
		v.view.Native = linkSummary(v.existing.Data)
		if d.Target == "" {
			claims, err := claimsFor(ctx, tx, r.SpaceID, []string{id})
			if err != nil || len(claims) != 0 {
				return facade.ErrConflict
			}
			v.view.State = "existing"
		}
	}
	if owner && d.Target != "" {
		if r.Action != "preview" && d.Last == digest(r) {
			v.view.Saved = true
			return nil
		}
		v.view.SourceChanges = d.Source.changes(v.view.Source)
		v.view.NativeChanges = d.Native.changes(v.view.Native)
	}
	// Bind every field and the current source, grant, authority and claim to
	// this comparison. A changed provider or native version must be reviewed.
	v.view.Preview = digest(v.settings.Google.ID, v.ref.Epoch, v.authority, r.SpaceID, r.Target, r.Scope, r.Reference, f, v.view, c, v.existing.Data)
	return nil
}

// A linked happening remains checkable even if Google no longer includes
// it in the current window. Only a verified target lookup can reuse the
// stored locator. Disconnect and selection changes invalidate its epoch.
func loadLinkedTarget(ctx context.Context, tx dal.ReadTransaction, p *privateSettings, auth calendarMembership, r *linkCommand) (*calendarClaim, error) {
	found, err := claimsFor(ctx, tx, r.SpaceID, []string{r.Target})
	if err != nil || len(found) != 1 || found[0].Owner != p.userID || found[0].Account != digest(p.Google.Reader.Subject) {
		return nil, facade.ErrConflict
	}
	for _, d := range found[0].Choices {
		if d.Target == r.Target && d.Mode == "link" && d.Authority == auth && d.Lookup != "" {
			r.Scope = d.Scope
			r.Reference = d.Lookup
			return found[0], nil
		}
	}
	return nil, facade.ErrConflict
}
