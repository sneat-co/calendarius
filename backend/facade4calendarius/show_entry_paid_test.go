package facade4calendarius

import (
	"errors"
	"testing"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	contract "github.com/sneat-co/sneat-ext-contracts/calendarius/facade4calendarius"
	"github.com/stretchr/testify/require"
)

func TestShowEntryForPayment(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	brief, err := port.ShowEntryForPayment(ctx, db, testShowRef)
	require.NoError(t, err)
	require.Equal(t, testShowRef.ShowID, brief.ID)
	require.False(t, brief.Canceled)
	missing := testShowRef
	missing.ShowID = "another"
	brief, err = port.ShowEntryForPayment(ctx, db, missing)
	require.Nil(t, brief)
	require.ErrorIs(t, err, ErrShowEntryNotFound)
	_, err = port.ShowEntryForPayment(ctx, nil, testShowRef)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrShowEntryNotFound)
	for _, tc := range []struct {
		label  string
		change func(*dbo4calendarius.HappeningDbo)
		want   error
	}{
		{"original tombstone", func(e *dbo4calendarius.HappeningDbo) { e.Status = dbo4calendarius.HappeningStatusDeleted }, ErrShowEntryNotFound},
		{"foreign tombstone", func(e *dbo4calendarius.HappeningDbo) {
			e.Status = dbo4calendarius.HappeningStatusDeleted
			delete(e.Ext, testShowExt.ID)
		}, contract.ErrEventHappeningCorrupt},
		{"competing marker", func(e *dbo4calendarius.HappeningDbo) { e.Ext["foreign"] = e.Ext[testShowExt.ID] }, contract.ErrEventHappeningCorrupt},
		{"corrupt tombstone", func(e *dbo4calendarius.HappeningDbo) { e.Title = ""; e.Status = dbo4calendarius.HappeningStatusDeleted }, contract.ErrEventHappeningCorrupt},
		{"unknown status", func(e *dbo4calendarius.HappeningDbo) { e.Status = "unknown" }, contract.ErrEventHappeningCorrupt},
	} {
		t.Run(tc.label, func(t *testing.T) {
			got, e := port.ShowEntryForPayment(ctx, &alteringGetter{ReadSession: db, alter: tc.change}, testShowRef)
			require.Nil(t, got)
			require.ErrorIs(t, e, tc.want)
			require.Equal(t, errors.Is(tc.want, ErrShowEntryNotFound), errors.Is(e, ErrShowEntryNotFound))
		})
	}
}
