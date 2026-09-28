package facade4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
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
	ctx := facade.WithSneatDBProvider(context.Background(), func(_ context.Context) (dal.DB, error) {
		return nil, dbErr
	})

	userCtx := facade.NewContextWithUserID(ctx, "user1")
	_, err := GetRecurringHappeningBriefs(userCtx, dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID("space1")})
	if err == nil {
		t.Error("expected an error when DB is unavailable")
	}
	if !errors.Is(err, dbErr) {
		t.Errorf("expected error to wrap DB error, got: %v", err)
	}
}

func TestGetRecurringHappeningBriefs_Success(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedCalendariusModuleRecord(t, ctx, db)
	userCtx := facade.NewContextWithUserID(ctx, pricesTestUserID)
	createTaggedHappening(t, userCtx, "guitar")

	briefs, err := GetRecurringHappeningBriefs(userCtx, dto4spaceus.SpaceRequest{SpaceID: pricesTestSpaceID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assert.Len(t, briefs, 1)
}
