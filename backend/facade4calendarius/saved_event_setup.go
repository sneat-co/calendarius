package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dal4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/receipts4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
	"github.com/sneat-co/sneat-go-core/validate"
)

const savedEventReviewDuration = 10 * time.Minute

// ErrSavedEventUnavailable means the optional setup or its preview is unavailable.
var ErrSavedEventUnavailable = fmt.Errorf("%w: saved event details are unavailable", facade.ErrConflict)

// NewSavedEventCreateProof gives the trusted host claims to seal immediately
// after a confirmed original create. On a create replay the DBO is today's
// snapshot and cannot prove the original schedule.
func NewSavedEventCreateProof(spaceID coretypes.SpaceID, createRequestID string, created dto4calendarius.CreateHappeningResponse) (dto4calendarius.SavedEventCreateProof, error) {
	key := dto4calendarius.SavedEventKey{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID}, EventID: created.ID}
	if created.AlreadyApplied != nil || created.Dbo.CreatedBy == "" || created.Dbo.CreatedAt.IsZero() {
		return dto4calendarius.SavedEventCreateProof{}, ErrSavedEventUnavailable
	}
	if err := validateSavedEventKey(key); err != nil {
		return dto4calendarius.SavedEventCreateProof{}, err
	}
	if err := validateSavedEventRequestID(createRequestID); err != nil {
		return dto4calendarius.SavedEventCreateProof{}, err
	}
	schedule, err := savedEventScheduleOf(&created.Dbo)
	if err != nil {
		return dto4calendarius.SavedEventCreateProof{}, err
	}
	return dto4calendarius.SavedEventCreateProof{
		Key: key, CreatorID: created.Dbo.CreatedBy, CreateRequestID: createRequestID,
		CreatedAt: created.Dbo.CreatedAt.Truncate(time.Microsecond), ScheduleFingerprint: schedule.fingerprint(),
	}, nil
}

// GetSavedEventSetup returns the current authorized card state using keyed reads.
func GetSavedEventSetup(ctx facade.ContextWithUser, request dto4calendarius.SavedEventSetupRequest, access SavedEventAccess) (result dto4calendarius.SavedEventSetup, err error) {
	authority := SavedEventAuthority{Edit: true, ContactsRead: request.IncludeParticipants}
	err = readSavedEvent(ctx, request.SavedEventKey, authority, access, func(ctx facade.ContextWithUser, tx dal.ReadTransaction, params *dal4spaceus.SpaceWorkerParams, event *dbo4calendarius.HappeningDbo, schedule savedEventSchedule) error {
		if err := verifySavedEventCreate(ctx, access, request.SavedEventKey, request.CreateToken, event, schedule); err != nil {
			return err
		}
		review, err := reviewSavedEvent(event, params.Started.Add(savedEventReviewDuration))
		if err != nil {
			return err
		}
		result = dto4calendarius.SavedEventSetup{
			Title: event.Title, LocalStartDate: schedule.Timing.Start.Date,
			CanAddExpectedCost: canAddSavedEventCost(event, schedule), Review: review,
		}
		if request.IncludeParticipants {
			members, err := access.ListSavedEventMembers(ctx, tx, params.Space)
			if err != nil {
				return err
			}
			result.Participants = slices.Clone(members)
			for i := range result.Participants {
				result.Participants[i].AlreadyParticipating = savedEventHasParticipant(event, result.Participants[i].ContactID)
			}
		}
		return nil
	})
	if err != nil {
		return dto4calendarius.SavedEventSetup{}, err
	}
	return result, nil
}

func readSavedEvent(
	ctx facade.ContextWithUser, key dto4calendarius.SavedEventKey, authority SavedEventAuthority, access SavedEventAccess,
	read func(facade.ContextWithUser, dal.ReadTransaction, *dal4spaceus.SpaceWorkerParams, *dbo4calendarius.HappeningDbo, savedEventSchedule) error,
) error {
	if err := validateSavedEventKey(key); err != nil {
		return err
	}
	db, err := facade.GetSneatDB(ctx)
	if err != nil {
		return err
	}
	return db.RunReadonlyTransaction(ctx, func(txCtx context.Context, tx dal.ReadTransaction) error {
		ctx := facade.NewContextWithUser(txCtx, ctx.User())
		params := dal4spaceus.NewSpaceWorkerParams(ctx.User(), key.SpaceID)
		if err := authorizeSavedEvent(ctx, tx, params, key, authority, access); err != nil {
			return err
		}
		entry := dbo4calendarius.NewHappeningEntry(key.SpaceID, key.EventID)
		schedule, err := loadSavedEvent(ctx, tx, key, entry, params.UserID())
		if err != nil {
			return err
		}
		return read(ctx, tx, params, entry.Data, schedule)
	})
}

func validateSavedEventKey(key dto4calendarius.SavedEventKey) error {
	if err := key.Validate(); err != nil {
		return err
	}
	if !validSavedEventItemID(key.EventID) {
		return fmt.Errorf("%w: invalid event ID", facade.ErrBadRequest)
	}
	return nil
}

func validSavedEventItemID(id string) bool {
	return len(id) <= 150 && validate.RecordID(id) == nil && id != "." && id != ".." && !strings.ContainsAny(id, "/\x00\r\n")
}

func validateSavedEventRequestID(id string) error {
	if id == "" {
		return fmt.Errorf("%w: request ID is required", facade.ErrBadRequest)
	}
	return (receipts4spaceus.WithRequestID{RequestID: id}).ValidateRequestID()
}

func authorizeSavedEvent(ctx facade.ContextWithUser, tx dal.ReadTransaction, params *dal4spaceus.SpaceWorkerParams, key dto4calendarius.SavedEventKey, authority SavedEventAuthority, access SavedEventAccess) error {
	if access == nil {
		return facade.ErrUnauthorized
	}
	if err := params.AuthorizeSpaceAccess(ctx, tx); err != nil {
		return err
	}
	if params.Space.Data.Type != coretypes.SpaceTypeFamily || params.Space.Data.Status != dbmodels.StatusActive {
		return facade.ErrUnauthorized
	}
	if authority.Edit {
		if err := dal4calendarius.CheckUngatedSpaceWrite(params.Space.Data); err != nil {
			return err
		}
	}
	return access.AuthorizeSavedEvent(ctx, tx, params.Space, key, authority)
}

func verifySavedEventCreate(ctx context.Context, access SavedEventAccess, key dto4calendarius.SavedEventKey, token string, event *dbo4calendarius.HappeningDbo, schedule savedEventSchedule) error {
	proof, err := access.OpenSavedEventCreateProof(ctx, token)
	if err != nil {
		return err
	}
	if proof.Key != key || proof.CreatorID != event.CreatedBy || !proof.CreatedAt.Equal(event.CreatedAt.Truncate(time.Microsecond)) ||
		proof.ScheduleFingerprint != schedule.fingerprint() || validateSavedEventRequestID(proof.CreateRequestID) != nil {
		return ErrSavedEventUnavailable
	}
	return nil
}

func reviewSavedEvent(event *dbo4calendarius.HappeningDbo, expiresAt time.Time) (dto4calendarius.SavedEventReview, error) {
	encoded, err := json.Marshal(event)
	if err != nil {
		return dto4calendarius.SavedEventReview{}, fmt.Errorf("encode saved event snapshot: %w", err)
	}
	return dto4calendarius.SavedEventReview{
		Version: event.Version, PriceRevision: event.PriceRevision, StateFingerprint: savedEventFingerprint(encoded), ExpiresAt: expiresAt.UTC(),
	}, nil
}

func savedEventFingerprint(encoded []byte) string {
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func savedEventHasParticipant(event *dbo4calendarius.HappeningDbo, contactID string) bool {
	item := event.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][contactID]
	return item != nil && item.RolesOfItem[string(dbo4calendarius.HappeningParticipantRoleParticipant)] != nil
}

func loadSavedEvent(ctx context.Context, tx dal.ReadTransaction, key dto4calendarius.SavedEventKey, entry dbo4calendarius.HappeningEntry, userID string) (savedEventSchedule, error) {
	if err := tx.Get(ctx, entry.Record); record.IsNotFound(err) {
		return savedEventSchedule{}, ErrSavedEventUnavailable
	} else if err != nil {
		return savedEventSchedule{}, err
	}
	if entry.Data.CreatedBy != userID || entry.Data.CreatedAt.IsZero() {
		return savedEventSchedule{}, ErrSavedEventUnavailable
	}
	schedule, err := savedEventScheduleOf(entry.Data)
	if err != nil {
		return schedule, err
	}
	day := dbo4calendarius.NewCalendarDayEntry(key.SpaceID, schedule.Timing.Start.Date)
	if err = tx.Get(ctx, day.Record); err != nil && !record.IsNotFound(err) {
		return savedEventSchedule{}, err
	}
	adjustment, _ := day.Data.GetAdjustment(entry.ID, schedule.SlotID)
	if !adjustment.IsEmpty() {
		return savedEventSchedule{}, ErrSavedEventUnavailable
	}
	return schedule, nil
}
