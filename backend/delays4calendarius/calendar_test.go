package delays4calendarius

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/strongo/delaying"
)

type calendarTestDelay struct {
	delaying.Delayer
	name string
}

func (d *calendarTestDelay) EnqueueWork(_ context.Context, p delaying.Params, _ ...any) error {
	if d.name == delaying.TaskName(p) {
		return delaying.ErrTaskExists
	}
	d.name = delaying.TaskName(p)
	return nil
}
func TestCalendarQueue(t *testing.T) {
	old := calendarDelay
	defer func() { calendarDelay = old }()
	calendarDelay = nil
	enqueue := func(due int64) error { return EnqueueCalendar(t.Context(), "user", "generation", due, time.Minute) }
	require.Error(t, enqueue(1))
	d := &calendarTestDelay{}
	CalendarQueue(nil)(func(string, any) delaying.Delayer { return d })
	require.NoError(t, enqueue(1))
	key := d.name
	require.NotContains(t, key, "user")
	require.NoError(t, enqueue(1))
	require.Equal(t, key, d.name)
	require.NoError(t, enqueue(2))
	require.NotEqual(t, key, d.name)
}
