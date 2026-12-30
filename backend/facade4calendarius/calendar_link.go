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

const reviewConflict = "This selection may overlap an existing happening or be unavailable. Check your happenings or try another date scope. Nothing was changed."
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
	var fact googlecal.Fact
	if stored && r.Scope == "series" {
		fact, err = src.ReadMaster(work, client, ref.ID, zone)
	} else {
		fact, err = src.ReadFact(work, client, ref.ID, r.Scope, zone, ref.Anchor)
	}
	expected := ref.Original
	if r.Scope == "future" && ref.Anchor != "" {
		expected = ref.Anchor
	}
	key := digest(src.ID, fact.Series)
	if err == nil && (ref.Group != sourceKey(r.SpaceID, fact.UID, fact.Organizer) || ref.Identity != key || r.Scope != "series" && expected != fact.Original) {
		return zero, ref, "", facade.ErrConflict
	}
	return fact, ref, key, err
}

type linkReview struct {
	requestHash string
	view        comparison
	request     linkCommand
	source      googlecal.Fact
	ref         sourceRef
	authority   calendarMembership
	settings    *privateSettings
	claim       calendarClaim
	record      record.Record
	decision    calendarDecision
	key         string
	existing    dbo4calendarius.HappeningEntry
	proposed    *dbo4calendarius.HappeningDbo
}

func (c CalendarConnections) Link(ctx facade.ContextWithUser, r linkCommand) (comparison, error) {
	var result, zero comparison
	if err := r.Validate(); err != nil {
		return zero, err
	}
	if !c.googleEnabled() {
		return comparison{Problem: "Google Calendar is unavailable. No changes were made."}, nil
	}
	var attempted string
	err := dal4spaceus.RunModuleSpaceWorkerWithUserCtx(ctx, r.SpaceID, moduleID, new(dbo4calendarius.CalendariusSpaceDbo),
		func(ctx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *linkParams) error {
			// The module worker reuses the supplied map on transaction retry.
			delete(params.SpaceModuleEntry.Data.RecurringHappenings, attempted)
			attempted = ""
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
			if r.Action == "manage" || r.Management {
				result, err = c.manageTarget(ctx, tx, p, auth, r)
				return err
			}
			current := r
			var known *calendarClaim
			if current.Reference == "" {
				if current.ConnectionID == "" {
					current.ConnectionID = p.Google.ID
				}
				known, err = loadLinkedTarget(ctx, tx, p, auth, &current, digest(r))
				if err == nil && current.Reference == "" {
					result = comparison{Saved: true, Target: r.Target}
					return nil
				}
				if err != nil {
					return err
				}
			}
			fact, ref, identity, err := c.readFact(ctx, current, p, zone, known != nil)
			if err != nil {
				return err
			}
			review := linkReview{requestHash: digest(r), authority: auth, request: current, settings: p, ref: ref, source: fact, view: comparison{Zone: zone.String()}}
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
				if review.view.State == "new" {
					attempted = review.view.Target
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
			if err := rejectRegroup(ctx, tx, r.SpaceID, identity); err != nil {
				return err
			}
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
		if r.Target == "" || d.Target != r.Target {
			return facade.ErrConflict
		}
		v.view.State = "candidate"
		v.view.OwnerCopy = c.Owner == uid && c.Account == account
		if v.settings.Google.Matches[personalKey(account, r.SpaceID, r.Target)] == matchProof(identity, d) {
			v.view.State = "matched"
			v.view.Suppressed = !v.view.OwnerCopy || !d.Publish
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
		sameRequest := (owner || v.view.OwnerCopy) && d.Target != "" && r.Action != "preview" && d.Last == v.requestHash
		// A recipient who already removed their personal suppression can
		// safely retry. Never undo a different confirmed match.
		alreadyReleased := v.view.State == "candidate" && !v.view.OwnerCopy && r.Action == "publish" && v.settings.Google.Matches[personalKey(account, r.SpaceID, id)] == ""
		if sameRequest || alreadyReleased || v.view.State == "matched" && r.Action == "match" {
			v.view.Saved = true
			return nil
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
		v.view.SourceChanges = d.Source.changes(v.view.Source)
		v.view.NativeChanges = d.Native.changes(v.view.Native)
	}
	// Bind every field and the current source, grant, authority and claim to
	// this comparison. A changed provider or native version must be reviewed.
	v.view.Preview = digest(v.settings.Google.ID, v.ref.Epoch, v.authority, r.SpaceID, r.Target, r.Scope, r.Reference, f, v.view, c, v.existing.Data)
	return nil
}

// Local controls stay available if an event disappears, a selected
// calendar is hidden, or a schedule can no longer be compared.
func (c calendarClaim) decisionFor(target string) (string, calendarDecision, bool) {
	for k, d := range c.Choices {
		if d.Target == target {
			return k, d, true
		}
	}
	return "", calendarDecision{}, false
}
func (c CalendarConnections) manageTarget(ctx context.Context, tx dal.ReadwriteTransaction, p *privateSettings, auth calendarMembership, r linkCommand) (comparison, error) {
	var zero comparison
	g := &p.Google
	subject := g.Reader.Subject
	if subject == "" {
		subject = g.Destination.Subject
	}
	if subject == "" || r.ConnectionID != "" && r.ConnectionID != g.ID {
		return zero, facade.ErrConflict
	}
	target := dbo4calendarius.NewHappeningEntry(r.SpaceID, r.Target)
	if err := tx.Get(ctx, target.Record); err != nil || dal4calendarius.GuardManagedEntry(target.Data) != nil {
		return zero, facade.ErrConflict
	}
	account := digest(subject)
	found, err := claimsFor(ctx, tx, r.SpaceID, []string{r.Target})
	var claim *calendarClaim
	if err == nil && len(found) == 1 {
		claim = found[0]
	} else {
		claim = &calendarClaim{}
	}
	key, d, ok := claim.decisionFor(r.Target)
	local := personalKey(account, r.SpaceID, r.Target)
	owner := claim.Owner == p.userID && claim.Account == account
	personal := g.Matches[local] != ""
	if err == nil && !owner && !personal && r.Action == "publish" {
		return comparison{Saved: true}, nil
	}
	if !ok || !owner && !personal {
		return zero, facade.ErrConflict
	}
	v := comparison{Management: true, Target: r.Target, State: d.Mode, Suppressed: !d.Publish}
	if v.State == "link" {
		v.State = "ended"
		for _, epoch := range g.Sources.TitleAccess {
			if d.Authority == auth && d.Epoch == epoch {
				v.State = "link"
				break
			}
		}
	}
	if !owner {
		v.State = "matched"
		v.Suppressed = true
	}
	v.Preview = digest("manage", auth, r.SpaceID, r.Target, claim, account, g.ID, personal, target.Data)
	if r.Action == "manage" {
		return v, nil
	}
	if owner && d.Last == digest(r) {
		v.Saved = true
		return v, nil
	}
	if v.Preview != r.Preview {
		return zero, facade.ErrConflict
	}
	v.Saved = true
	if !owner {
		if r.Action != "publish" {
			return zero, facade.ErrConflict
		}
		delete(g.Matches, local)
		return v, c.save(ctx, tx, p)
	}
	if r.Action == "unlink" {
		if v.State != "link" {
			return zero, facade.ErrConflict
		}
		d.Mode, d.Lookup = "ended", ""
	} else {
		d.Publish = r.Action == "publish"
	}
	d.Last = digest(r)
	claim.Choices[key] = d
	return v, saveClaim(ctx, tx, claimRecord(r.SpaceID, claim.recordID, claim), claim)
}

// A linked happening remains checkable even if Google no longer includes
// it in the current window. Only a verified target lookup can reuse the
// stored locator. Disconnect and selection changes invalidate its epoch.
func loadLinkedTarget(ctx context.Context, tx dal.ReadTransaction, p *privateSettings, auth calendarMembership, r *linkCommand, requestHash string) (*calendarClaim, error) {
	found, err := claimsFor(ctx, tx, r.SpaceID, []string{r.Target})
	if err != nil || len(found) != 1 || found[0].Owner != p.userID || found[0].Account != digest(p.Google.Reader.Subject) {
		return nil, facade.ErrConflict
	}
	for _, d := range found[0].Choices {
		if d.Target == r.Target && d.Authority == auth && d.Mode == "ended" && r.Action == "unlink" && d.Last == requestHash {
			return found[0], nil
		}
		if d.Target == r.Target && d.Mode == "link" && d.Authority == auth && d.Lookup != "" {
			r.Scope = d.Scope
			r.Reference = d.Lookup
			return found[0], nil
		}
	}
	return nil, facade.ErrConflict
}
