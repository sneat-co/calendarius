package facade4calendarius

import (
	"cmp"
	"context"
	"crypto/rand"
	"slices"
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
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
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
		if _, err = publicationMembership(ctx, tx, member); err != nil {
			return err
		}
		result.ConnectionID = g.ID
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
			return c.save(ctx, tx, p)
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
				return errPrivateCalendar
			}
			result.Zone = member.Space.Data.Timezone.Iana
			return visibleEvents(work, client, r, &result, g.Sources.Choices, sources)
		}
	})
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
func visibleEvents(ctx context.Context, client *cal.Service, r externalCommand, result *externalView, choices []externalChoice, sources map[string]googlecal.Source) error {
	zone, err := time.LoadLocation(result.Zone)
	if err != nil || len(choices) == 0 {
		return errPrivateCalendar
	}
	if r.Date == "" {
		r.Date = time.Now().In(zone).Format(time.DateOnly)
	}
	from, _ := time.ParseInLocation(time.DateOnly, r.Date, zone)
	if r.Days == 7 {
		from = from.AddDate(0, 0, -(int(from.Weekday())+6)%7)
	}
	result.Date = from.Format(time.DateOnly)
	to := from.AddDate(0, 0, r.Days)
	for _, choice := range choices {
		src, ok := sources[choice.Key]
		if !ok {
			return facade.ErrConflict
		}
		rows, err := src.Visible(ctx, client, from, to, choice.Titles)
		if err != nil || len(result.Events)+len(rows) > 100 {
			return errPrivateCalendar
		}
		for _, row := range rows {
			result.Events = append(result.Events, row.Display)
		}
	}
	slices.SortStableFunc(result.Events, func(a, b dto4calendarius.ExternalEvent) int { return cmp.Compare(a.Start, b.Start) })
	return nil
}
