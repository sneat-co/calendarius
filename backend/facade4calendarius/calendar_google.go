package facade4calendarius

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/internal/googlecal"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"golang.org/x/oauth2"
	cal "google.golang.org/api/calendar/v3"
)

type GoogleOptions struct {
	ClientID, ClientSecret, RedirectURL, AppOrigin string
	Transport                                      http.RoundTripper
	Enqueue                                        func(context.Context, string, string, int64, time.Duration) error
}

func (g *GoogleOptions) client() googlecal.Client {
	return googlecal.Client{ClientID: g.ClientID, ClientSecret: g.ClientSecret, RedirectURL: g.RedirectURL, Transport: g.Transport}
}
func (c CalendarConnections) GoogleOrigin() string {
	if !c.googleEnabled() {
		return ""
	}
	return c.Google.AppOrigin
}
func (c CalendarConnections) googleEnabled() bool {
	g := c.Google
	if g == nil || g.ClientID == "" || g.ClientSecret == "" || g.Enqueue == nil || c.Cipher == nil {
		return false
	}
	u, e := url.Parse(g.RedirectURL)
	app, e2 := url.Parse(g.AppOrigin)
	return e == nil && e2 == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Path == "/v0/calendar/google/callback" && u.RawQuery == "" && u.Fragment == "" && app.Scheme == "https" && app.Hostname() != "" && app.User == nil && g.AppOrigin == "https://"+app.Host
}

type googleAttempt struct {
	State, Verifier, Callback string
	Expires                   time.Time
	SpaceID                   coretypes.SpaceID
	Read, Claimed             bool
}

type googleSettings struct {
	ID, Email      string
	Attempt        googleAttempt
	Destination    googlecal.Destination
	Writer, Reader googlecal.Grant
	Matches        map[string]string
	ReadGeneration string
	Sources        privateSources
	Selections     []googleSelection
	Delivery       deliveryState
}

func (p calendarSettings) connections() int {
	n := len(p.Feeds)
	if p.Google.Writer.Refresh != "" || p.Google.Reader.Refresh != "" || p.Google.Attempt.Expires.After(time.Now()) {
		n++
	}
	return n
}
func (g googleSettings) selection(sid coretypes.SpaceID) int {
	return slices.IndexFunc(g.Selections, func(s googleSelection) bool { return s.Selection.SpaceID == sid })
}
func (g googleSettings) status(sid coretypes.SpaceID, now time.Time) dto4calendarius.GoogleCalendarStatus {
	state := dto4calendarius.GoogleCalendarStatus{
		ID: g.ID, Email: g.Email, Connected: g.Writer.Refresh != "" && g.Destination.CalendarID != "",
		Pending: g.Writer.Refresh != "" && g.Destination.CalendarID == "", Reading: g.Reader.Refresh != "" && g.ReadGeneration != "",
		Problem: g.Delivery.Problem, Cleaning: g.Delivery.Stopping != ""}
	if i := g.selection(sid); i >= 0 {
		state.Publishing = g.Selections[i].Stopping.IsZero()
		state.HappeningIDs = g.Selections[i].Selection.HappeningIDs
		if !g.Selections[i].Stopping.IsZero() {
			state.Cleaning = true
		}
		if g.Selections[i].Problem != "" {
			state.Problem = g.Selections[i].Problem
		}
		state.ShowTitle = g.Selections[i].Selection.ShowTitle
	}
	for _, s := range g.Selections {
		if s.Selection.SpaceID != sid {
			state.OtherSpaces++
		}
	}
	if i := g.selection(sid); i >= 0 && !g.Selections[i].Success.IsZero() {
		state.LastSuccess = g.Selections[i].Success.UTC().Format(time.RFC3339)
	}
	if state.Problem == "" && g.Delivery.Generation != "" && now.Unix() > g.Delivery.Due+900 {
		state.Problem = "Updates are overdue. Retry to restart delivery."
	}
	return state
}

type googleCommand = dto4calendarius.GoogleCalendarCommand
type googleResult = dto4calendarius.GoogleCalendarResult
type googleMutation func(context.Context, dal.ReadwriteTransaction, *googleSettings) error

// Each setup transition performs one private read and one write. Provider
// operations run only after the preceding claim has committed.
func (c CalendarConnections) changeGoogle(ctx facade.ContextWithUser, r googleCommand, mutate googleMutation) (googleResult, error) {
	var result googleResult
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		return result, errPrivateCalendar
	}
	uid := ctx.User().GetUserID()
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p, err := c.load(ctx, tx, uid)
		if err != nil {
			return err
		}
		if r.ConnectionID != p.Google.ID {
			return facade.ErrConflict
		}
		if r.Action == "publish" {
			i := p.feed(r.SpaceID)
			if (i >= 0 && (!r.AllowOverlap || p.Feeds[i].ID != r.OtherID)) || i < 0 && r.OtherID != "" {
				return facade.ErrConflict
			}
		}
		previous := p.Google.Delivery.Generation
		if err = mutate(ctx, tx, &p.Google); err != nil {
			return err
		}
		// Enqueue the named seed under the settings lock before commit.
		// Failure aborts the change, leaving the previous generation active.
		// A task for a failed commit has a unique, uncommitted generation.
		if next := p.Google.Delivery; next.Generation != "" && next.Generation != previous {
			if err = c.enqueue(ctx, uid, next); err != nil {
				return errPrivateCalendar
			}
		}
		p.Google.ID = rand.Text()
		result.Status = p.Google.status(r.SpaceID, time.Now())
		return c.save(ctx, tx, p)
	})
	if err != nil {
		return googleResult{}, err
	}
	return result, nil
}

func (c CalendarConnections) GoogleCommand(ctx facade.ContextWithUser, r googleCommand) (googleResult, error) {
	var zero googleResult
	if err := r.Validate(); err != nil {
		return zero, err
	}
	if !c.googleEnabled() {
		return zero, errPrivateCalendar
	}
	switch r.Action {
	case "begin_publish", "begin_read":
		user := ctx.User()
		attempt := googleAttempt{State: rand.Text(), Verifier: oauth2.GenerateVerifier(), Expires: time.Now().Add(10 * time.Minute), Callback: c.Google.RedirectURL, SpaceID: r.SpaceID, Read: r.Action == "begin_read"}
		result, err := c.changeGoogle(ctx, r, func(ctx context.Context, tx dal.ReadwriteTransaction, g *googleSettings) error {
			if g.Delivery.Stopping != "" {
				return facade.ErrConflict
			}
			if _, err := publicationMembership(ctx, tx, dal4spaceus.NewSpaceWorkerParams(user, r.SpaceID)); err != nil {
				return err
			}
			g.Attempt = attempt
			return nil
		})
		if err != nil {
			return zero, err
		}
		result.AuthorizationURL = c.Google.client().Consent(attempt.Read, attempt.State, attempt.Verifier)
		redirect, _ := url.Parse(c.Google.RedirectURL)
		result.RedirectOrigin = "https://" + redirect.Host
		return result, nil
	case "finish":
		return c.finishGoogle(ctx, r)
	case "recover":
		return c.recoverGoogle(ctx, r)
	default:
		return c.configureGoogle(ctx, r)
	}
}

func (c CalendarConnections) finishGoogle(ctx facade.ContextWithUser, r googleCommand) (googleResult, error) {
	var zero googleResult
	var attempt googleAttempt
	var destination googlecal.Destination
	claimed, err := c.changeGoogle(ctx, r, func(_ context.Context, _ dal.ReadwriteTransaction, g *googleSettings) error {
		attempt = g.Attempt
		destination = g.Destination
		if attempt.State != r.State || attempt.Claimed || attempt.SpaceID != r.SpaceID || attempt.Callback != c.Google.RedirectURL || !time.Now().Before(attempt.Expires) || g.Delivery.Stopping != "" {
			return facade.ErrConflict
		}
		g.Attempt.Claimed = true
		g.Attempt.Verifier = ""
		return nil
	})
	if err != nil {
		return zero, err
	}
	client := c.Google.client()
	grant, err := client.Exchange(ctx, attempt.Read, r.Code, attempt.Verifier)
	if err != nil {
		return zero, err
	}
	// Confirm token refresh before committing any new creation marker.
	var service *cal.Service
	if !attempt.Read && destination.Marker == "" {
		service, err = client.Service(ctx, grant)
		if err != nil {
			return zero, err
		}
	}
	creating := false
	r.ConnectionID = claimed.Status.ID
	saved, err := c.changeGoogle(ctx, r, func(_ context.Context, _ dal.ReadwriteTransaction, g *googleSettings) error {
		creating = false
		if g.Destination.Subject != "" && g.Destination.Subject != grant.Subject {
			return errors.New("reconnect the original Google account")
		}
		g.Destination.Subject, g.Email = grant.Subject, grant.Email
		g.Attempt = googleAttempt{}
		if attempt.Read {
			g.Reader = grant
			g.ReadGeneration = rand.Text()
			g.Sources = privateSources{}
		} else {
			g.Writer = grant
			if g.Destination.Marker == "" {
				creating = true
				g.Delivery.Problem = ""
				g.Destination.Marker = rand.Text()
			} else if g.Destination.CalendarID == "" {
				g.Delivery.Problem = "Check Google Calendar settings for the calendar ID to finish setup."
			} else if g.Delivery.Problem == disconnectedWarning {
				g.Delivery.Problem = residualWarning
			}
			if len(g.Selections) > 0 {
				g.resume()
				g.startDelivery(time.Now(), 0)
			}
		}
		destination = g.Destination
		return nil
	})
	if err != nil {
		return zero, err
	}
	if !creating {
		return saved, nil
	}
	id, err := destination.Create(ctx, service)
	if err != nil {
		return saved, nil
	}
	r.ConnectionID = saved.Status.ID
	return c.confirmCalendar(ctx, r, id)
}

func (c CalendarConnections) confirmCalendar(ctx facade.ContextWithUser, r googleCommand, id string) (googleResult, error) {
	return c.changeGoogle(ctx, r, func(_ context.Context, _ dal.ReadwriteTransaction, g *googleSettings) error {
		g.Destination.CalendarID = id
		g.Delivery.Problem = ""
		return nil
	})
}
func (c CalendarConnections) recoverGoogle(ctx facade.ContextWithUser, r googleCommand) (googleResult, error) {
	var credentials googlecal.Grant
	var d googlecal.Destination
	locked, err := c.changeGoogle(ctx, r, func(_ context.Context, _ dal.ReadwriteTransaction, g *googleSettings) error {
		if g.Destination.Marker == "" || g.Writer.Refresh == "" || g.Destination.CalendarID != "" || g.Delivery.Stopping != "" {
			return facade.ErrConflict
		}
		credentials, d = g.Writer, g.Destination
		return nil
	})
	if err != nil {
		return googleResult{}, err
	}
	d.CalendarID = r.CalendarID
	client := c.Google.client()
	s, err := client.Service(ctx, credentials)
	if err != nil || d.Verify(ctx, s) != nil {
		return googleResult{}, googlecal.ErrUnsafe
	}
	r.ConnectionID = locked.Status.ID
	return c.confirmCalendar(ctx, r, d.CalendarID)
}
