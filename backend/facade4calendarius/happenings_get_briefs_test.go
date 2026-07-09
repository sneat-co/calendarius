package facade4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

func TestGetRecurringHappeningBriefs_InvalidRequest(t *testing.T) {
	ctx := facade.NewContextWithUserID(context.Background(), "user1")
	// Empty SpaceID should fail validation before any DB access
	_, err := GetRecurringHappeningBriefs(ctx, dto4spaceus.SpaceRequest{})
	if err == nil {
		t.Error("expected validation error for missing SpaceID")
	}
}

func TestGetRecurringHappeningBriefs_ValidRequest_DBError(t *testing.T) {
	// Override facade.GetSneatDB to return an error instead of panicking,
	// so we can verify the function passes validation and propagates DB errors correctly.
	dbErr := errors.New("test: no DB configured")
	origGetSneatDB := facade.GetSneatDB
	defer func() { facade.GetSneatDB = origGetSneatDB }()
	facade.GetSneatDB = func(_ context.Context) (dal.DB, error) {
		return nil, dbErr
	}

	ctx := facade.NewContextWithUserID(context.Background(), "user1")
	_, err := GetRecurringHappeningBriefs(ctx, dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID("space1")})
	if err == nil {
		t.Error("expected an error when DB is unavailable")
	}
	if !errors.Is(err, dbErr) {
		t.Errorf("expected error to wrap DB error, got: %v", err)
	}
}
