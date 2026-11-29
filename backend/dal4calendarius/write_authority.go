// Copyright 2026 Sneat Co.
package dal4calendarius

import (
	"context"
	"fmt"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

// CheckUngatedSpaceWrite is the ordinary Calendar write boundary. Callers use
// the Space loaded in their owning transaction, never a preflight snapshot.
// Product-gated homes require an explicitly authorized owning service path.
func CheckUngatedSpaceWrite(space *dbo4spaceus.SpaceDbo) error {
	if space == nil || space.InviteGate != "" {
		return fmt.Errorf("%w: gated Calendar writes require owning service authority", facade.ErrUnauthorized)
	}
	return nil
}

// AuthorizeOrdinaryCalendarWrite covers direct writers without a space worker.
func AuthorizeOrdinaryCalendarWrite(ctx context.Context, tx dal.ReadTransaction, spaceID coretypes.SpaceID) error {
	if tx == nil || coretypes.ValidateSpaceID(spaceID) != nil {
		return facade.ErrUnauthorized
	}
	space := dbo4spaceus.NewSpaceEntry(spaceID)
	if err := tx.Get(ctx, space.Record); err != nil {
		return err
	}
	return CheckUngatedSpaceWrite(space.Data)
}
