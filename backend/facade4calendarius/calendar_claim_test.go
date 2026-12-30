package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"github.com/dal-go/dalgo/dal"
	dbo "github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/internal/googlecal"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

type claimFailure struct{ dal.ReadTransaction }

func (claimFailure) ExecuteQueryToRecordsReader(context.Context, dal.Query) (dal.RecordsReader, error) {
	return nil, errors.New("offline")
}
func TestClaimGuards(t *testing.T) {
	ctx := t.Context()
	g := googleSettings{Matches: map[string]string{personalKey(digest(""), "family", "h"): "matched"}}
	a := &agenda{items: []agendaItem{{}}}
	a.items[0].EventID = "h"
	require.Error(t, g.filterCopies(ctx, claimFailure{}, "u", "family", a))
	require.Len(t, a.items, 1)
	c := calendarClaim{Choices: map[string]calendarDecision{}}
	for i := range 101 {
		c.Choices[fmt.Sprint(i)] = calendarDecision{}
	}
	require.Error(t, saveClaim(ctx, nil, nil, &c))
	_, slot := firstSlot(new(dbo.HappeningDbo))
	require.Nil(t, slot)
	t0 := time.Date(2026, 1, 6, 9, 0, 0, 0, time.UTC)
	f := googlecal.Fact{Title: "School", Start: t0, End: t0.Add(time.Hour)}
	h, err := nativeSource(f)
	require.NoError(t, err)
	v := linkReview{proposed: h, source: f, view: comparison{Zone: "UTC", Target: "h"}}
	v.existing = dbo.NewHappeningEntry("family", "h")
	v.existing.Data, err = nativeSource(f)
	require.NoError(t, err)
	v.existing.Data.Slots["s1"].TimeZone = "Europe/Paris"
	require.Error(t, v.checkTarget(ctx, nil))
	v.existing.Data.Slots["s1"].TimeZone = "UTC"
	v.existing.Data.Slots["s1"].Repeats = dbo.RepeatPeriodDaily
	require.Error(t, v.checkTarget(ctx, nil))
	v.request.Title, v.request.Time = "keep", "keep"
	require.Error(t, v.updateTarget(ctx, nil, nil))
	f.Start = t0.Add(time.Second)
	_, err = nativeSource(f)
	require.Error(t, err)
	f.Start, f.Title = t0, ""
	_, err = nativeSource(f)
	require.Error(t, err)
	c = calendarClaim{Choices: map[string]calendarDecision{"first": {Original: "first", Scope: "one"}}}
	_, _, err = c.choice("next", "one")
	require.NoError(t, err)
}
