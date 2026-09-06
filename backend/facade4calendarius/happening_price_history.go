// Copyright (c) 2026 Sneat.co

package facade4calendarius

import (
	"context"
	"fmt"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
)

func appendHappeningPriceRevision(
	ctx context.Context,
	tx dal.ReadwriteTransaction,
	params *dal4calendarius.HappeningWorkerParams,
	before, after []*dbo4calendarius.HappeningPrice,
	reason string,
) error {
	revision := params.Happening.Data.PriceRevision + 1
	if revision > dbo4calendarius.MaxPriceRevisions {
		return fmt.Errorf("happening price history exceeds %d revisions", dbo4calendarius.MaxPriceRevisions)
	}
	history := &dbo4calendarius.HappeningPriceRevisionDbo{
		Revision: revision, Before: before, After: after,
		Actor: params.UserID(), At: time.Now().UTC(), Reason: reason,
		EarliestKnown: params.Happening.Data.PriceRevision == 0,
	}
	if err := history.Validate(); err != nil {
		return fmt.Errorf("happening price revision is invalid: %w", err)
	}
	if err := tx.Insert(ctx, dbo4calendarius.NewHappeningPriceRevisionRecord(params.Space.ID, params.Happening.ID, revision, history)); err != nil {
		return fmt.Errorf("failed to append happening price revision: %w", err)
	}
	params.Happening.Data.PriceRevision = revision
	params.HappeningUpdates = append(params.HappeningUpdates, update.ByFieldName("priceRevision", revision))
	return nil
}
