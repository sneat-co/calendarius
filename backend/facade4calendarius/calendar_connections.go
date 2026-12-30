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
	Google          *GoogleOptions
}

type feedSelection struct {
	Authority    calendarMembership
	SpaceID      coretypes.SpaceID
	ID           string
	Digest       [32]byte
	ShowTitle    bool
	HappeningIDs []string
	LastFetch    string
}

type calendarSettings struct {
	Google         googleSettings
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
	if p.connections() > 10 || len(p.Google.Selections) > 50 {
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
	// Host capability only. Opening a happening never reads private
	// settings or a source claim to decide which actions to show.
	if r.Action == "availability" {
		return dto4calendarius.CalendarConnections{GoogleAvailable: c.googleEnabled(), AppleAvailable: c.appleEnabled()}, nil
	}
	if !c.appleEnabled() && (r.Action != "status" || !c.googleEnabled()) {
		return result, nil
	}
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		return result, errPrivateCalendar
	}
	user := ctx.User()
	err = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		result = dto4calendarius.CalendarConnections{AppleAvailable: c.appleEnabled()}
		p, err := c.load(ctx, tx, user.GetUserID())
		if err != nil {
			return err
		}
		if c.googleEnabled() {
			status := p.Google.status(r.SpaceID, time.Now())
			result.Google = &status
		} else if p.Google.selection(r.SpaceID) >= 0 {
			result.PausedGoogleID = p.Google.ID
		}
		i := p.feed(r.SpaceID)
		if r.Action == "apple_remove" {
			if i < 0 || p.Feeds[i].ID != r.ConnectionID {
				return facade.ErrConflict
			}
			p.Feeds = slices.Delete(p.Feeds, i, i+1)
			return c.save(ctx, tx, p)
		}
		if r.Action != "status" {
			overlap := p.Google.selection(r.SpaceID) >= 0
			if (c.googleEnabled() || overlap) && r.OtherID != p.Google.ID || overlap && !r.AllowOverlap {
				return facade.ErrConflict
			}
		}
		var sel = feedSelection{SpaceID: r.SpaceID, HappeningIDs: r.HappeningIDs, ShowTitle: r.ShowTitle}
		if r.Action == "status" {
			for j, f := range p.Feeds {
				if i == j {
					sel = f
					result.Apple = f.summary()
				} else {
					result.OtherLinks = append(result.OtherLinks, dto4calendarius.OtherLink{ID: f.ID, SpaceID: string(f.SpaceID)})
				}
			}
		} else if r.Action == "apple_create" {
			if i >= 0 || r.ConnectionID != "" {
				return facade.ErrConflict
			}
			if p.connections() >= 10 {
				result.Problem = "You already have 10 calendar links. Revoke one before adding another."
				return nil
			}
		} else if i < 0 || p.Feeds[i].ID != r.ConnectionID {
			return facade.ErrConflict
		}
		params := dal4spaceus.NewSpaceWorkerParams(user, r.SpaceID)
		membership, accessErr := publicationMembership(ctx, tx, params)
		if accessErr != nil {
			if r.Action != "status" && !errors.Is(accessErr, dal4spaceus.ErrNotSpaceMember) {
				return errPrivateCalendar
			}
			if r.Action != "status" && !slices.Contains(params.Space.Data.UserIDs, user.GetUserID()) {
				return accessErr
			}
			result.Problem = "Cannot verify continuous membership. Check your Space access. Existing links may be revoked below."
			return nil
		}
		if params.Space.Data.Timezone == nil || params.Space.Data.Timezone.Iana == "" {
			result.Problem = "Choose a time zone for this Space before publishing."
			return nil
		}
		if r.Action == "status" && i >= 0 && sel.Authority != membership {
			result.Paused = "Access changed. Replace this link to resume sharing."
		}
		if r.Action == "status" && r.Preview {
			sel.HappeningIDs = r.HappeningIDs
			sel.ShowTitle = r.ShowTitle
			result.Paused = ""
		}
		sel.Authority = membership
		selection := sel
		if r.Action == "status" && r.Discover && !r.Preview {
			selection.HappeningIDs = nil
		}
		schedule, readErr := publicationAgenda(ctx, tx, params, selection, time.Now())
		if readErr != nil {
			result.Problem = "Cannot load the schedule. Check the Space time zone and try again. Devices may still show older entries."
			return nil
		}
		if r.Action == "status" {
			if r.Discover && !r.Preview {
				result.Offset = r.Offset
			}
			selected := sel.HappeningIDs
			if r.GoogleSelection && r.Discover && !r.Preview && result.Google != nil {
				selected = result.Google.HappeningIDs
			}
			schedule.preview(&result, selected, time.Now())
			if r.GoogleSelection && r.Preview && result.Google != nil {
				ids := make([]string, len(result.Choices))
				for i, choice := range result.Choices {
					ids[i] = choice.ID
				}
				omit, queryErr := p.Google.suppressedIDs(ctx, tx, user.GetUserID(), r.SpaceID, ids)
				if queryErr != nil {
					result.Problem = "Cannot check for duplicate Google events. Try the preview again."
					return nil
				}
				result.Choices = slices.DeleteFunc(result.Choices, func(choice dto4calendarius.CalendarChoice) bool { return omit[choice.ID] })
				result.ExcludedCopies = len(ids) - len(result.Choices)
			}
		}
		if _, previewErr := schedule.forPublication(sel); previewErr != nil {
			result.Paused = previewErr.Error()
			if r.Action != "status" || r.Preview {
				result.Problem = result.Paused
			}
			return nil
		}
		if r.Action == "status" {
			return nil
		}
		result.IssuedURL, err = c.issue(user.GetUserID(), &sel)
		if err != nil {
			return err
		}
		if i < 0 {
			p.Feeds = append(p.Feeds, sel)
		} else {
			p.Feeds[i] = sel
		}
		result.Apple = sel.summary()
		return c.save(ctx, tx, p)
	})
	if err != nil {
		return dto4calendarius.CalendarConnections{}, err
	}
	return result, nil
}
func (f feedSelection) summary() *dto4calendarius.Subscription {
	return &dto4calendarius.Subscription{ID: f.ID, ShowTitle: f.ShowTitle, HappeningIDs: f.HappeningIDs, LastFetch: f.LastFetch}
}
