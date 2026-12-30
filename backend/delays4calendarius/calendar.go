package delays4calendarius

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/strongo/delaying"
)

const calendarWorker = "calendariusDelivery"

var calendarDelay delaying.Delayer

func CalendarQueue(deliver func(context.Context, string, string, int64) error) func(func(string, any) delaying.Delayer) {
	return func(register func(string, any) delaying.Delayer) { calendarDelay = register(calendarWorker, deliver) }
}
func EnqueueCalendar(ctx context.Context, uid, generation string, due int64, delay time.Duration) error {
	if calendarDelay == nil {
		return errors.New("calendar queue unavailable")
	}
	key := fmt.Sprintf("cal-%x", sha256.Sum256(fmt.Appendf(nil, "%q/%q/%d", uid, generation, due)))
	params := delaying.WithTaskName(const4calendarius.QueueHappeningBrief, calendarWorker, delay, key)
	err := calendarDelay.EnqueueWork(ctx, params, uid, generation, due)
	if delaying.IsTaskExists(err) {
		return nil
	}
	return err
}
