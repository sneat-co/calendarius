package facade4calendarius

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/calendarius/backend/internal/icalendar"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/facade"
)

var ErrSubscriptionGone = errors.New("subscription unavailable")

type CalendarSnapshot struct {
	Body, ETag string
}

func (c CalendarConnections) locate(token string) (feedLocator, [32]byte, error) {
	var loc feedLocator
	part, secret, _ := strings.Cut(token, ".")
	digest := sha256.Sum256([]byte(secret))
	if !c.appleEnabled() || len(token) > 8192 || secret == "" {
		return loc, digest, ErrSubscriptionGone
	}
	enc, err := base64.RawURLEncoding.Strict().DecodeString(part)
	if err != nil {
		return loc, digest, ErrSubscriptionGone
	}
	data, err := c.Cipher.Open(enc, []byte("feed"))
	if err != nil || json.Unmarshal(data, &loc) != nil || loc.UID == "" || loc.SpaceID == "" {
		return loc, digest, ErrSubscriptionGone
	}
	return loc, digest, nil
}

// Subscription rechecks the digest and membership in the same transaction
// that builds the full snapshot. Callers may only evaluate If-None-Match
// after this succeeds. No error reveals the account or the bearer token.
func (c CalendarConnections) Subscription(ctx context.Context, token string, now time.Time) (CalendarSnapshot, error) {
	loc, digest, err := c.locate(token)
	if err != nil {
		return CalendarSnapshot{}, err
	}
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		return CalendarSnapshot{}, errPrivateCalendar
	}
	user := facade.NewContextWithUserID(ctx, loc.UID).User()
	var out CalendarSnapshot
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p, err := c.load(ctx, tx, loc.UID)
		if err != nil {
			return err
		}
		i := p.feed(loc.SpaceID)
		if i < 0 || loc.ID != p.Feeds[i].ID || subtle.ConstantTimeCompare(digest[:], p.Feeds[i].Digest[:]) != 1 {
			return ErrSubscriptionGone
		}
		f := &p.Feeds[i]
		params := dal4spaceus.NewSpaceWorkerParams(user, loc.SpaceID)
		membership, err := publicationMembership(ctx, tx, params)
		var events []icalendar.Event
		switch {
		case errors.Is(err, dal4spaceus.ErrNotSpaceMember) || err == nil && membership != f.Authority:
			// A complete, empty publication removes this Space on client refresh.
			// Authorization is checked on every subsequent fetch too.
		case err != nil:
			return errPrivateCalendar
		default:
			a, err := publicationAgenda(ctx, tx, params, *f, now)
			if err == nil {
				events, err = a.forPublication(*f)
			}
			if err != nil {
				return errPrivateCalendar
			}
		}
		out, err = encodeSnapshot(events, now, icalendar.Encode)
		if err == nil && now.Sub(p.LastFetchWrite) >= time.Hour {
			f.LastFetch = now.UTC().Format(time.RFC3339)
			p.LastFetchWrite = now.UTC()
			return c.save(ctx, tx, p)
		}
		return err
	})
	if err != nil {
		return CalendarSnapshot{}, err
	}
	return out, nil
}

func encodeSnapshot(events []icalendar.Event, now time.Time, encode func([]icalendar.Event, time.Time) (string, bool)) (CalendarSnapshot, error) {
	body, ok := encode(events, now)
	stable, valid := encode(events, time.Unix(0, 0))
	if !ok || !valid {
		return CalendarSnapshot{}, errPrivateCalendar
	}
	return CalendarSnapshot{Body: body, ETag: fmt.Sprintf("W/\"%x\"", sha256.Sum256([]byte(stable)))}, nil
}

func publicationAgenda(ctx context.Context, tx dal.ReadTransaction, params *dal4spaceus.SpaceWorkerParams, sel feedSelection, now time.Time) (*agenda, error) {
	tz := params.Space.Data.Timezone
	if tz == nil {
		return nil, errPrivateCalendar
	}
	zone, err := calendariusmodels.LoadRecurringTimeZone(tz.Iana)
	if err != nil {
		return nil, err
	}
	today := now.In(zone).Format(time.DateOnly)
	a := agendaInZone(dto4calendarius.AgendaRequest{From: addDays(today, -30), To: addDays(today, 180)}, zone, tz.Iana)
	a.publishing = true
	if err = a.readPublication(ctx, tx, sel); err != nil {
		return nil, err
	}
	a.sort()
	return a, nil
}

// Only the signed-in member gets the selector and invalid-item warnings.
// The capability URL returns only the approved projection.
func (a *agenda) preview(out *dto4calendarius.CalendarConnections) {
	out.Limited = a.limited
	out.Zone, out.From, out.To = a.zone.String(), a.from, a.to
	shown := map[string]bool{}
	for _, item := range a.items {
		if len(out.Choices) >= 100 {
			out.Limited = true
			break
		}
		if item.Status != dto4calendarius.AgendaStatusActive || shown[item.EventID] {
			continue
		}
		shown[item.EventID] = true
		out.Choices = append(out.Choices, dto4calendarius.CalendarChoice{ID: item.EventID, Title: cmp.Or(item.Title, "Busy"), Start: item.Start, End: item.End})
	}
	for _, u := range a.unreadable {
		if u.Reason != string(agendaNoDate) {
			warning := cmp.Or(u.Title, u.EventID) + " — " + u.Reason
			if !slices.Contains(out.Warnings, warning) {
				out.Warnings = append(out.Warnings, warning)
			}
		}
	}
}

func publicationEvents(items []agendaItem, sel feedSelection) ([]icalendar.Event, error) {
	var events []icalendar.Event
	seen := map[string]bool{}
	for _, item := range items {
		if item.Status != dto4calendarius.AgendaStatusActive || len(sel.HappeningIDs) > 0 && !slices.Contains(sel.HappeningIDs, item.EventID) {
			continue
		}
		id := icalendar.UID(string(sel.SpaceID), item.EventID, item.SlotID, item.localDate)
		if seen[id] {
			return nil, errPrivateCalendar
		}
		seen[id] = true
		title := "Busy"
		if sel.ShowTitle && strings.TrimSpace(item.Title) != "" {
			title = item.Title
		}
		layout := time.RFC3339
		if item.AllDay {
			layout = time.DateOnly
		}
		start, e1 := time.Parse(layout, item.Start)
		end, e2 := time.Parse(layout, item.End)
		if item.AllDay {
			end = end.AddDate(0, 0, 1)
		}
		if e1 != nil || e2 != nil || !end.After(start) {
			return nil, errPrivateCalendar
		}
		events = append(events, icalendar.Event{UID: id, Title: title, Start: start, End: end, AllDay: item.AllDay})
	}
	return events, nil
}
