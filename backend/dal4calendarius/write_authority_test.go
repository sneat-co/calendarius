// Copyright 2026 Sneat Co.
package dal4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/require"
)

type ordinaryWriteReadFailure struct {
	dal.ReadTransaction
	err error
}

func TestCalendarWriteAuthorityUsesCurrentCallerTransaction(t *testing.T) {
	const spaceID = coretypes.SpaceID("authority_space")
	const userID = "authority_user"
	db := sneatcoretesting.NewMemoryDB()
	seedTestSpace(t, db, spaceID, userID)
	seedHappening(t, db, spaceID, userID, "happening", dbo4calendarius.HappeningKindActivity, dbo4calendarius.HappeningTypeSingle)
	ctx := facade.NewContextWithUserID(facade.WithSneatDB(t.Context(), db), userID)
	request := dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: spaceID}, HappeningID: "happening", HappeningType: dbo4calendarius.HappeningTypeSingle}
	checkOrdinary := func() error {
		return db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return AuthorizeOrdinaryCalendarWrite(ctx, tx, spaceID)
		})
	}
	require.NoError(t, checkOrdinary())
	space := dbo4spaceus.NewSpaceEntry(spaceID)
	require.NoError(t, db.Get(ctx, space.Record))
	space.Data.InviteGate = "product-owned"
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, space.Record) }))
	require.ErrorIs(t, checkOrdinary(), facade.ErrUnauthorized, "an earlier ungated read is not current authority")
	workerCalls, authorizationCalls := 0, 0
	worker := func(c facade.ContextWithUser, tx dal.ReadwriteTransaction, params *HappeningWorkerParams) error {
		workerCalls++
		require.Equal(t, userID, c.User().GetUserID())
		require.Equal(t, "happening", params.Happening.ID)
		return nil
	}
	require.ErrorIs(t, RunHappeningSpaceWorker(ctx, request, worker), facade.ErrUnauthorized)
	require.Zero(t, workerCalls)
	refusal := errors.New("owning service authority revoked")
	authorize := func(c context.Context, tx dal.ReadwriteTransaction) error {
		authorizationCalls++
		require.Equal(t, userID, facade.GetUserContext(c).GetUserID())
		current := dbo4spaceus.NewSpaceEntry(spaceID)
		require.NoError(t, tx.Get(c, current.Record))
		require.Equal(t, "product-owned", current.Data.InviteGate)
		return refusal
	}
	require.ErrorIs(t, RunHappeningSpaceWorkerWithWriteAuthorization(ctx, request, authorize, worker), refusal)
	require.Equal(t, 1, authorizationCalls)
	require.Zero(t, workerCalls, "service refusal precedes happening effects")
	// Explicit trusted callback contract control, not proof of a native SYSTEM
	// principal: that concrete composition is qualified by the host SDK.
	refusal = nil
	require.NoError(t, RunHappeningSpaceWorkerWithWriteAuthorization(ctx, request, authorize, worker))
	require.Equal(t, 2, authorizationCalls, "every invocation reacquires current authority")
	require.Equal(t, 1, workerCalls)
	unchanged := dbo4calendarius.NewHappeningEntry(spaceID, "happening")
	require.NoError(t, db.Get(ctx, unchanged.Record))
	require.Equal(t, int64(1), unchanged.Data.Version)
	require.Equal(t, "Test Happening", unchanged.Data.Title)
}

func (tx ordinaryWriteReadFailure) Get(context.Context, record.Record) error { return tx.err }
func TestOrdinaryCalendarWriteAuthorityFailsClosedWithoutMaskingReads(t *testing.T) {
	require.ErrorIs(t, CheckUngatedSpaceWrite(nil), facade.ErrUnauthorized)
	require.NoError(t, CheckUngatedSpaceWrite(&dbo4spaceus.SpaceDbo{}))
	space := new(dbo4spaceus.SpaceDbo)
	space.InviteGate = "any.product"
	require.ErrorIs(t, CheckUngatedSpaceWrite(space), facade.ErrUnauthorized)
	require.ErrorIs(t, AuthorizeOrdinaryCalendarWrite(context.Background(), nil, "space"), facade.ErrUnauthorized)
	require.ErrorIs(t, AuthorizeOrdinaryCalendarWrite(context.Background(), ordinaryWriteReadFailure{}, "bad/space"), facade.ErrUnauthorized)
	injected := errors.New("actual transaction read failure")
	require.ErrorIs(t, AuthorizeOrdinaryCalendarWrite(context.Background(), ordinaryWriteReadFailure{err: injected}, "space"), injected)
	called := false
	err := RunHappeningSpaceWorkerWithWriteAuthorization(nil, dto4calendarius.HappeningRequest{}, nil, func(facade.ContextWithUser, dal.ReadwriteTransaction, *HappeningWorkerParams) error {
		called = true
		return nil
	})
	require.ErrorIs(t, err, facade.ErrUnauthorized)
	require.False(t, called)
}
