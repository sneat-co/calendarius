package facade4calendarius

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

// CalendarCipher is the host's authenticated platform envelope service.
type CalendarCipher interface {
	Seal(data, binding []byte) ([]byte, error)
	Open(data, binding []byte) ([]byte, error)
}

// CalendarConnections must only be configured after the host verifies the
// server-only Firestore rules and disables URL and body logs at the ingress.
type CalendarConnections struct {
	Cipher          CalendarCipher
	SubscriptionURL string
}

type feedSelection struct {
	SpaceID      coretypes.SpaceID
	ID           string
	Digest       [32]byte
	ShowTitle    bool
	HappeningIDs []string
	LastFetch    string
}

type calendarSettings struct {
	Feeds          []feedSelection
	LastFetchWrite time.Time
}

type privateSettings struct {
	userID string
	data   *dbo4calendarius.PrivateCalendarSettings
	record record.Record
	calendarSettings
}

var (
	errPrivateCalendar = errors.New("private calendar unavailable")
	errCalendarLimit   = fmt.Errorf("%w: calendar settings limit reached", facade.ErrConflict)
)

func (c CalendarConnections) appleEnabled() bool {
	u, err := url.Parse(c.SubscriptionURL)
	return c.Cipher != nil && err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && !u.ForceQuery
}

func (c CalendarConnections) load(ctx context.Context, tx dal.ReadTransaction, uid string) (*privateSettings, error) {
	p := &privateSettings{userID: uid, data: new(dbo4calendarius.PrivateCalendarSettings)}
	p.record = record.NewRecordWithData(dbo4calendarius.NewCalendarSettingsKey(uid), p.data)
	if err := tx.Get(ctx, p.record); err != nil {
		if record.IsNotFound(err) {
			return p, nil
		}
		return nil, errPrivateCalendar
	}
	raw, err := c.Cipher.Open(p.data.Sealed, []byte("settings/"+uid))
	if err != nil || json.Unmarshal(raw, &p.calendarSettings) != nil {
		return nil, errPrivateCalendar
	}
	return p, nil
}

func (c CalendarConnections) save(ctx context.Context, tx dal.ReadwriteTransaction, p *privateSettings) error {
	if len(p.Feeds) > 10 {
		return errCalendarLimit
	}
	raw, _ := json.Marshal(p.calendarSettings)
	sealed, err := c.Cipher.Seal(raw, []byte("settings/"+p.userID))
	if err != nil {
		return errPrivateCalendar
	}
	// Leave room for the document path, field names and wire overhead.
	if len(sealed) > 255000 {
		return errCalendarLimit
	}
	p.data.Sealed = sealed
	return tx.Set(ctx, p.record)
}

func (s calendarSettings) feed(spaceID coretypes.SpaceID) int {
	return slices.IndexFunc(s.Feeds, func(f feedSelection) bool { return f.SpaceID == spaceID })
}

type feedLocator struct {
	UID     string
	SpaceID coretypes.SpaceID
	ID      string
}

func (c CalendarConnections) issue(uid string, f *feedSelection) (string, error) {
	f.ID = rand.Text()
	secret := rand.Text()
	f.Digest = sha256.Sum256([]byte(secret))
	f.LastFetch = ""
	data, _ := json.Marshal(feedLocator{uid, f.SpaceID, f.ID})
	sealed, err := c.Cipher.Seal(data, []byte("feed"))
	if err != nil {
		return "", errPrivateCalendar
	}
	return c.SubscriptionURL + "?k=" + base64.RawURLEncoding.EncodeToString(sealed) + "." + secret, nil
}

// Command operates on the signed-in user's connections. A Space member may
// publish only their own selection. Stale clicks cannot replace a newer URL.
func (c CalendarConnections) Command(ctx facade.ContextWithUser, r dto4calendarius.CalendarCommand) (dto4calendarius.CalendarConnections, error) {
	var result dto4calendarius.CalendarConnections
	if err := r.Validate(); err != nil {
		return result, err
	}
	if !c.appleEnabled() {
		return result, nil
	}
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		return result, errPrivateCalendar
	}
	user := ctx.User()
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		result = dto4calendarius.CalendarConnections{AppleAvailable: true}
		if r.Action != "apple_remove" {
			params := dal4spaceus.NewSpaceWorkerParams(user, r.SpaceID)
			if err := params.RequireSpaceMember(ctx, tx); err != nil {
				return err
			}
			if params.Space.Data.Timezone == nil || params.Space.Data.Timezone.Iana == "" {
				result.Problem = "Choose a time zone for this Space before publishing."
			} else if r.Action == "status" {
				schedule, readErr := publicationAgenda(ctx, tx, params, feedSelection{SpaceID: r.SpaceID}, time.Now())
				if readErr != nil {
					result.Problem = "Cannot load the schedule. Check the Space time zone and try again. Devices may still show older entries."
				} else {
					schedule.preview(&result)
				}
			}
		}
		p, err := c.load(ctx, tx, user.GetUserID())
		if err != nil {
			return err
		}
		i := p.feed(r.SpaceID)
		if r.Action != "status" {
			if r.Action != "apple_remove" && result.Problem != "" {
				return nil
			}
			if r.Action == "apple_create" {
				if i >= 0 || r.ConnectionID != "" {
					return facade.ErrConflict
				}
				p.Feeds = append(p.Feeds, feedSelection{SpaceID: r.SpaceID})
				i = len(p.Feeds) - 1
			} else if i < 0 || p.Feeds[i].ID != r.ConnectionID {
				return facade.ErrConflict
			}
			if r.Action == "apple_remove" {
				p.Feeds = slices.Delete(p.Feeds, i, i+1)
				return c.save(ctx, tx, p)
			}
			if slices.ContainsFunc(r.HappeningIDs, func(id string) bool { return strings.TrimSpace(id) == "" || len(id) > 256 }) {
				return facade.ErrBadRequest
			}
			f := &p.Feeds[i]
			f.ShowTitle, f.HappeningIDs = r.ShowTitle, r.HappeningIDs
			result.IssuedURL, err = c.issue(user.GetUserID(), f)
			if err != nil {
				return err
			}
			if err = c.save(ctx, tx, p); err != nil {
				return err
			}
		}
		if i >= 0 {
			f := p.Feeds[i]
			result.Apple = &dto4calendarius.Subscription{ID: f.ID, ShowTitle: f.ShowTitle, HappeningIDs: f.HappeningIDs, LastFetch: f.LastFetch}
		}
		return nil
	})
	if err != nil {
		return dto4calendarius.CalendarConnections{}, err
	}
	return result, nil
}
