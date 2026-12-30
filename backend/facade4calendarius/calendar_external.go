package facade4calendarius

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/internal/googlecal"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	cal "google.golang.org/api/calendar/v3"
)

type externalCommand = dto4calendarius.ExternalCalendarCommand
type externalView = dto4calendarius.ExternalView
type externalChoice = dto4calendarius.ExternalChoice
type privateSources struct {
	Choices     []externalChoice
	TitleAccess map[string]string
}

func (c CalendarConnections) External(ctx facade.ContextWithUser, r externalCommand) (externalView, error) {
	var zero, result externalView
	if err := r.Validate(); err != nil {
		return zero, err
	}
	if !c.googleEnabled() {
		return zero, errPrivateCalendar
	}
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		return zero, errPrivateCalendar
	}
	user := ctx.User()
	workTx := func(ctx context.Context, tx dal.ReadTransaction, write dal.ReadwriteTransaction) error {
		result = zero
		p, err := c.load(ctx, tx, user.GetUserID())
		if err != nil {
			return err
		}
		g := &p.Google
		if g.ID != r.ConnectionID || g.Reader.Refresh == "" || g.ReadGeneration == "" || g.Delivery.Stopping != "" {
			return facade.ErrConflict
		}
		member := dal4spaceus.NewSpaceWorkerParams(user, r.SpaceID)
		auth, err := publicationMembership(ctx, tx, member)
		if err != nil {
			return err
		}
		result.ConnectionID = g.ID
		if r.Action == "events" && len(g.Sources.Choices) == 0 {
			result.EmptySelection = true
			return nil
		}
		work, cancel := context.WithTimeout(ctx, deliveryLimit)
		defer cancel()
		client, err := c.Google.client().Service(work, g.Reader)
		if err != nil {
			return err
		}
		sources, err := googlecal.Catalog(work, client, g.ReadGeneration, g.Destination.CalendarID)
		if err != nil {
			return err
		}
		switch r.Action {
		case "select":
			if err = g.Sources.selectCalendars(r.Selection, sources); err != nil {
				return err
			}
			g.ID = rand.Text()
			result.ConnectionID = g.ID
			result.Selection = g.Sources.Choices
			return c.save(ctx, write, p)
		case "catalog":
			for _, src := range sources {
				result.Calendars = append(result.Calendars, src.ExternalCalendar)
			}
			slices.SortFunc(result.Calendars, func(a, b dto4calendarius.ExternalCalendar) int {
				return cmp.Or(cmp.Compare(a.Label, b.Label), cmp.Compare(a.Key, b.Key))
			})
			for _, choice := range g.Sources.Choices {
				if _, ok := sources[choice.Key]; ok {
					result.Selection = append(result.Selection, choice)
				} else {
					result.Missing++
				}
			}
			return nil
		default:
			if member.Space.Data.Timezone == nil || member.Space.Data.Timezone.Iana == "" {
				result.Problem = "Choose a time zone for this Space to show private events."
				return nil
			}
			result.Zone = member.Space.Data.Timezone.Iana
			return c.visibleEvents(work, client, r, &result, g.Sources.Choices, sources, user.GetUserID(), tx, g, auth)
		}
	}
	if r.Action == "select" {
		err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return workTx(ctx, tx, tx) })
	} else {
		err = db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error { return workTx(ctx, tx, nil) })
	}
	if err != nil {
		return zero, err
	}
	return result, nil
}
func (s *privateSources) selectCalendars(choices []externalChoice, sources map[string]googlecal.Source) error {
	epochs := make(map[string]string)
	for _, choice := range choices {
		if _, ok := sources[choice.Key]; !ok {
			return facade.ErrConflict
		}
		if choice.Titles {
			epoch := s.TitleAccess[choice.Key]
			if epoch == "" {
				epoch = rand.Text()
			}
			epochs[choice.Key] = epoch
		}
	}
	s.Choices = choices
	s.TitleAccess = epochs
	return nil
}

type overlayCursor struct {
	Index   int
	Tokens  map[int]string
	Expires int64
}

// Work on calendar dates in UTC first. Resolve each local boundary
// independently, including days whose first valid clock time is 01:00.
func civilBoundary(day time.Time, zone *time.Location) time.Time {
	minSec, maxSec := day.Unix()-86400, day.Unix()+86400
	label := day.Format(time.DateOnly)
	for minSec < maxSec {
		mid := minSec + (maxSec-minSec)/2
		if time.Unix(mid, 0).In(zone).Format(time.DateOnly) < label {
			minSec = mid + 1
		} else {
			maxSec = mid
		}
	}
	return time.Unix(minSec, 0).In(zone)
}
func (c CalendarConnections) visibleEvents(ctx context.Context, client *cal.Service, r externalCommand, result *externalView, choices []externalChoice, sources map[string]googlecal.Source, uid string, tx dal.ReadTransaction, g *googleSettings, auth calendarMembership) error {
	zone, err := time.LoadLocation(result.Zone)
	if err != nil {
		return errPrivateCalendar
	}
	if r.Date == "" {
		r.Date = time.Now().In(zone).Format(time.DateOnly)
	}
	day, _ := time.Parse(time.DateOnly, r.Date)
	if r.Days == 7 {
		day = day.AddDate(0, 0, -(int(day.Weekday())+6)%7)
	}
	result.Date = day.Format(time.DateOnly)
	from, to := civilBoundary(day, zone), civilBoundary(day.AddDate(0, 0, r.Days), zone)
	binding := []byte(fmt.Sprintf("overlay/%q/%q/%q/%q/%d/%q", uid, r.SpaceID, r.ConnectionID, result.Date, r.Days, result.Zone))
	cursor := overlayCursor{Expires: time.Now().Add(5 * time.Minute).Unix(), Tokens: map[int]string{}}
	if r.Cursor != "" {
		encrypted, e := base64.RawURLEncoding.DecodeString(r.Cursor)
		raw, e2 := c.Cipher.Open(encrypted, binding)
		if e != nil || e2 != nil || json.Unmarshal(raw, &cursor) != nil || cursor.Index < 0 || cursor.Index >= len(choices) || cursor.Expires <= time.Now().Unix() {
			return facade.ErrConflict
		}
	}
	// A continuation may include previously displayed rows. Refuse the
	// whole view when even a source on an earlier page is no longer listed.
	for _, choice := range choices {
		if _, ok := sources[choice.Key]; !ok {
			result.Problem = "A selected calendar is unavailable. Choose private calendars to review or remove it."
			return nil
		}
	}
	// A page contains up to five sources and never more than 100 entries.
	// Finish each group before advancing, no partial success on failure.
	first, last := cursor.Index, min(len(choices), cursor.Index+5)
	type part struct {
		rows []googlecal.ExternalRow
		page googlecal.Page
		err  error
	}
	parts := make([]part, last)
	var wg sync.WaitGroup
	for i := first; i < last; i++ {
		choice := choices[i]
		src := sources[choice.Key]
		token, active := cursor.Tokens[i]
		if len(cursor.Tokens) > 0 && !active {
			continue
		}
		wg.Go(func() {
			p := &parts[i]
			p.page = googlecal.Page{Token: token, Limit: 100 / (last - first)}
			p.rows, p.err = src.Visible(ctx, client, from, to, choice.Titles, &p.page)
		})
	}
	wg.Wait()
	cursor.Tokens = map[int]string{}
	var rows []personalRow
	for i := first; i < last; i++ {
		p := parts[i]
		if p.err != nil {
			return errPrivateCalendar
		}
		for _, row := range p.rows {
			rows = append(rows, personalRow{row, choices[i].Key, sources[choices[i].Key].ID})
		}
		if p.page.Token != "" {
			cursor.Tokens[i] = p.page.Token
		}
	}
	if len(cursor.Tokens) == 0 {
		cursor.Index = last
	}
	if cursor.Index < len(choices) {
		cursor.Expires = time.Now().Add(5 * time.Minute).Unix()
		data, _ := json.Marshal(cursor)
		encrypted, e := c.Cipher.Seal(data, binding)
		if e != nil {
			return errPrivateCalendar
		}
		result.Next = base64.RawURLEncoding.EncodeToString(encrypted)
	}
	if err = c.matchExternal(ctx, tx, r.SpaceID, uid, g, rows, result, auth); err != nil {
		return err
	}
	slices.SortStableFunc(result.Events, func(a, b dto4calendarius.ExternalEvent) int { return cmp.Compare(a.Start, b.Start) })
	return nil
}
