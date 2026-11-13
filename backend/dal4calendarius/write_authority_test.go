// Copyright 2026 Sneat Co.
package dal4calendarius

import (
	"context"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/require"
)

type ordinaryWriteReadFailure struct {
	dal.ReadTransaction
	err error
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
