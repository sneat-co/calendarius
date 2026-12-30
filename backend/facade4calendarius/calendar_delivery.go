package facade4calendarius

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/internal/googlecal"
	"github.com/sneat-co/calendarius/backend/internal/icalendar"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
)

type googleSelection struct {
	Selection feedSelection
	Stopping  time.Time
	Cleared   time.Time
	Failed    time.Time
	Problem   string
	Success   time.Time
}
type deliveryState struct {
	Generation string
	Due        int64
	Next       int
	Success    time.Time
	Problem    string
	Stopping   string
	Started    time.Time
}

const residualWarning = "Some Google copies may remain. Check the managed calendar and remove them manually."
const disconnectedWarning = "Check your Google account permissions and remove access manually. " + residualWarning
const deliveryLimit = 15 * time.Second

func (c CalendarConnections) enqueue(ctx context.Context, uid string, state deliveryState) error {
	if state.Generation == "" {
		return nil
	}
	return c.Google.Enqueue(ctx, uid, state.Generation, state.Due, max(0, time.Until(time.Unix(state.Due, 0))))
}

func (c CalendarConnections) configureGoogle(ctx facade.ContextWithUser, r googleCommand) (googleResult, error) {
	user := ctx.User()
	return c.changeGoogle(ctx, r, func(ctx context.Context, tx dal.ReadwriteTransaction, g *googleSettings) error {
		now := time.Now().UTC()
		if g.Delivery.Stopping != "" && r.Action != "retry" && r.Action != "revoke_now" {
			return facade.ErrConflict
		}
		i := g.selection(r.SpaceID)
		switch r.Action {
		case "forget":
			if g.Writer.Refresh != "" || g.Reader.Refresh != "" || len(g.Selections) != 0 {
				return facade.ErrConflict
			}
			*g = googleSettings{Matches: g.Matches}
			return nil
		case "publish":
			if g.Writer.Refresh == "" || g.Destination.CalendarID == "" {
				return facade.ErrConflict
			}
			p := dal4spaceus.NewSpaceWorkerParams(user, r.SpaceID)
			auth, err := publicationMembership(ctx, tx, p)
			if err != nil {
				return err
			}
			sel := feedSelection{SpaceID: r.SpaceID, Authority: auth, ShowTitle: r.ShowTitle, HappeningIDs: r.HappeningIDs}
			a, err := publicationAgenda(ctx, tx, p, sel, now)
			if err == nil {
				_, err = a.forPublication(sel)
			}
			if err != nil {
				return errPrivateCalendar
			}
			if i >= 0 {
				g.Selections[i] = googleSelection{Selection: sel}
			} else {
				g.Selections = append(g.Selections, googleSelection{Selection: sel})
				i = len(g.Selections) - 1
			}
		case "stop_publish":
			if i < 0 {
				return facade.ErrConflict
			}
			g.Selections[i].stop(now)
		case "stop_read":
			// A reader-only account must confirm full disconnect before
			// revocation. Never discard the last revocable grant here.
			if g.Writer.Refresh == "" {
				return facade.ErrConflict
			}
			g.Reader = googlecal.Grant{}
			g.ReadGeneration = ""
			g.Sources = privateSources{}
			g.Attempt = googleAttempt{}
			return nil
		case "disconnect", "revoke_now":
			g.Attempt = googleAttempt{}
			g.ReadGeneration = ""
			g.Sources = privateSources{}
			g.Delivery.Stopping = r.Action
			g.Delivery.Started = now
			for j := range g.Selections {
				g.Selections[j].stop(now)
			}
		case "retry":
			if len(g.Selections) == 0 && g.Delivery.Stopping == "" {
				return facade.ErrConflict
			}
			g.resume()
		}
		g.startDelivery(now, max(i, 0))
		return nil
	})
}
func (g *googleSettings) startDelivery(now time.Time, i int) {
	g.Delivery.Generation = rand.Text()
	g.Delivery.Due = now.Unix()
	g.Delivery.Next = i
	g.Delivery.Problem = ""
}
func (g *googleSettings) resume() {
	for j := range g.Selections {
		g.Selections[j].Failed = time.Time{}
		g.Selections[j].Problem = ""
	}
}
func (target *googleSelection) stop(now time.Time) {
	*target = googleSelection{Selection: target.Selection, Stopping: now}
}

// DeliverGoogle executes a short, fenced batch. The settings record and
// native authority stay in the same transaction through the conditional
// writes. A transaction retry must start with a fresh remote inventory.
// The successor is enqueued only after commit. A redelivery of an older
// task of the same chain repairs a lost enqueue without replaying writes.
func (c CalendarConnections) DeliverGoogle(ctx context.Context, uid, generation string, due int64) error {
	if !c.googleEnabled() || generation == "" {
		return errPrivateCalendar
	}
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		return errPrivateCalendar
	}
	var next deliveryState
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		next = deliveryState{}
		p, err := c.load(ctx, tx, uid)
		if err != nil {
			return err
		}
		g := &p.Google
		if g.Delivery.Generation != generation {
			// A named seed may race the still-open settings transaction on
			// an optimistic datastore. Keep it retryable beyond the maximum
			// transaction lifetime. An aborted generation can do no work.
			if time.Now().Unix() < due+300 {
				return googlecal.ErrRetry
			}
			return nil
		}
		now := time.Now().UTC()
		if due == g.Delivery.Due && now.Unix() < due {
			return googlecal.ErrRetry
		}
		if due != g.Delivery.Due {
			next = g.Delivery
			return nil
		}
		work, cancel := context.WithTimeout(ctx, deliveryLimit)
		defer cancel()
		c.runBatch(work, tx, uid, g, now)
		next = g.Delivery
		return c.save(ctx, tx, p)
	})
	if err != nil {
		return errPrivateCalendar
	}
	return c.enqueue(ctx, uid, next)
}

func (c CalendarConnections) runBatch(ctx context.Context, tx dal.ReadTransaction, uid string, g *googleSettings, now time.Time) {
	d := &g.Delivery
	if d.Stopping == "revoke_now" || d.Stopping != "" && (len(g.Selections) == 0 || now.Sub(d.Started) >= 24*time.Hour) {
		c.revoke(ctx, g, now)
		return
	}
	i := d.Next % len(g.Selections)
	target := &g.Selections[i]
	more, err := c.deliverSpace(ctx, tx, uid, g, target, now)
	g.checkpoint(i, now, more, err)
}
func (g *googleSettings) checkpoint(i int, now time.Time, more bool, err error) {
	target := &g.Selections[i]
	d := &g.Delivery
	count := len(g.Selections)
	delay := 15 * time.Minute / time.Duration(count)
	switch {
	case err != nil:
		if target.Failed.IsZero() {
			target.Failed = now
		}
		failed := target.Failed
		if now.Sub(target.Failed) < 24*time.Hour || d.Stopping != "" {
			target.Problem = "Google updates paused. Check the calendar, sharing and guests, then retry."
			if errors.Is(err, googlecal.ErrGrant) {
				target.Problem = "Reconnect the original Google account."
			}
			var issue publicationProblem
			if errors.As(err, &issue) {
				target.Problem = issue.Error()
			}
		} else if !target.Stopping.IsZero() {
			d.Problem = residualWarning
			g.Selections = slices.Delete(g.Selections, i, i+1)
			g.ID = rand.Text()
		}
		delay = min(delay, time.Minute<<min(4, int(now.Sub(failed)/time.Minute)))
		var retry googlecal.RetryAfter
		if errors.As(err, &retry) {
			delay = max(delay, min(24*time.Hour, retry.Until.Sub(now).Round(time.Second)+time.Second))
		}
	case more:
		target.Failed = time.Time{}
		target.Problem = ""
		target.Cleared = time.Time{}
		delay = time.Second
	default:
		target.Success = now
		target.Failed = time.Time{}
		target.Problem = ""
		if !target.Stopping.IsZero() {
			// Wait beyond the maximum lifetime of old calls and verify an empty
			// inventory again. A delayed insert restarts cleanup.
			if target.Cleared.IsZero() {
				target.Cleared = now
				delay = min(delay, 2*deliveryLimit)
			} else if now.Sub(target.Cleared) >= 2*deliveryLimit {
				g.Selections = slices.Delete(g.Selections, i, i+1)
				g.ID = rand.Text()
				delay = time.Second
			}
		}
		d.Success = now
	}
	d.Next = i + 1
	// Deletion shifts the following Space into the current position.
	if more || len(g.Selections) < count {
		d.Next = i
	}
	if len(g.Selections) == 0 && d.Stopping == "" {
		d.Generation = ""
		return
	}
	wake := now.Add(delay)
	if d.Stopping != "" {
		wake = minWake(wake, d.Started)
	}
	for _, v := range g.Selections {
		wake = minWake(wake, v.Stopping)
	}
	d.Due = max(now.Unix()+1, wake.Unix())
}

func minWake(wake, stop time.Time) time.Time {
	if limit := stop.Add(24 * time.Hour); !stop.IsZero() && wake.After(limit) {
		return limit
	}
	return wake
}
func (target googleSelection) checkActive(now time.Time) error {
	if !target.Failed.IsZero() && now.Sub(target.Failed) >= 24*time.Hour {
		return googlecal.ErrRetry
	}
	return nil
}
func (c CalendarConnections) deliverSpace(ctx context.Context, tx dal.ReadTransaction, uid string, g *googleSettings, target *googleSelection, now time.Time) (bool, error) {
	sel := target.Selection
	user := facade.NewContextWithUserID(ctx, uid).User()
	p := dal4spaceus.NewSpaceWorkerParams(user, sel.SpaceID)
	var events []icalendar.Event
	if target.Stopping.IsZero() {
		auth, err := publicationMembership(ctx, tx, p)
		switch {
		case errors.Is(err, dal4spaceus.ErrNotSpaceMember) || err == nil && auth != sel.Authority:
			target.stop(now)
			g.ID = rand.Text()
		case err != nil:
			return false, err
		default:
			// Even a paused publication continues to check authority, so it
			// can clean up on departure. Preserve the actionable error.
			if err = target.checkActive(now); err == nil {

				a, e := publicationAgenda(ctx, tx, p, sel, now)
				err = e
				if err == nil {
					if err = g.filterCopies(ctx, tx, uid, sel.SpaceID, a); err == nil {
						events, err = a.forPublication(sel)
					}
				}
			}
			if err != nil {
				return false, err
			}
		}
	}
	if !target.Stopping.IsZero() && now.Sub(target.Stopping) >= 24*time.Hour {
		target.Failed = target.Stopping
		return false, googlecal.ErrRetry
	}
	client := c.Google.client()
	api, err := client.Service(ctx, g.Writer)
	if err != nil {
		return false, err
	}
	destination := g.Destination
	destination.Scope = string(sel.SpaceID)
	return destination.Reconcile(ctx, api, events, func(ctx context.Context) error { return ctx.Err() })
}

func (c CalendarConnections) revoke(ctx context.Context, g *googleSettings, now time.Time) {
	grant := g.Writer
	if grant.Refresh == "" {
		grant = g.Reader
	}
	problem := ""
	if len(g.Selections) > 0 {
		problem = residualWarning
	}
	if grant.Refresh != "" && c.Google.client().Revoke(ctx, grant) != nil {
		if g.Delivery.Stopping != "revoke_now" && now.Sub(g.Delivery.Started) < 24*time.Hour {
			wake := minWake(now.Add(time.Minute), g.Delivery.Started)
			g.Delivery.Due = max(now.Unix()+1, wake.Add(time.Second-time.Nanosecond).Unix())
			g.Delivery.Problem = disconnectedWarning
			return
		}
		problem = disconnectedWarning
	}
	*g = googleSettings{ID: rand.Text(), Email: g.Email, Matches: g.Matches, Destination: g.Destination, Delivery: deliveryState{Problem: problem}}
}
