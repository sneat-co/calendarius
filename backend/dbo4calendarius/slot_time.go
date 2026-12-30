package dbo4calendarius

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sneat-co/sneat-go-core/validate"
	"github.com/strongo/validation"
)

// RepeatPeriod defines repeat mode
type RepeatPeriod = string

const (
	// RepeatPeriodOnce = "once"
	RepeatPeriodOnce RepeatPeriod = "once"

	// RepeatPeriodDaily = "daily"
	RepeatPeriodDaily RepeatPeriod = "daily"

	// RepeatPeriodWeekly = "weekly"
	RepeatPeriodWeekly RepeatPeriod = "weekly"

	// RepeatPeriodMonthly = "monthly"
	RepeatPeriodMonthly RepeatPeriod = "monthly"

	// RepeatPeriodYearly = "yearly"
	RepeatPeriodYearly RepeatPeriod = "yearly"
)

var KnownRepeatPeriods = []RepeatPeriod{
	RepeatPeriodOnce,
	RepeatPeriodDaily,
	RepeatPeriodWeekly,
	RepeatPeriodMonthly,
	RepeatPeriodYearly,
}

func IsKnownRepeatPeriod(repeat RepeatPeriod) bool {
	return slices.Contains(KnownRepeatPeriods, repeat)
}

// WeekdayCode defines weekday 2 chars code. Values: mo, tu, we, th, fr, sa, su
type WeekdayCode = string

const (
	// Monday2 = "mo"
	Monday2 WeekdayCode = "mo"

	// Tuesday2 = "tu"
	Tuesday2 WeekdayCode = "tu"

	// Wednesday2 = "we"
	Wednesday2 WeekdayCode = "we"

	// Thursday2 = "th"
	Thursday2 WeekdayCode = "th"

	// Friday2 = "fr"
	Friday2 WeekdayCode = "fr"

	// Saturday2 = "sa"
	Saturday2 WeekdayCode = "sa"

	// Sunday2 = "su"
	Sunday2 WeekdayCode = "su"
)

// DateTime DTO
type DateTime struct {
	Date string `json:"date,omitempty" firestore:"date,omitempty"`
	Time string `json:"time,omitempty" firestore:"time,omitempty"`
}

// Validate returns error if not valid
func (v DateTime) Validate() error {
	if v.Date != "" {
		if _, err := validate.DateString(v.Date); err != nil {
			return validation.NewErrBadRecordFieldValue("date", err.Error())
		}
	}
	if v.Time != "" {
		if err := validate.IsValidateTime(v.Time); err != nil {
			return validation.NewErrBadRecordFieldValue("time", err.Error())
		}
	}
	if v.Date == "" && v.Time == "" {
		return validation.NewErrBadRecordFieldValue("date|time", "either date or time or both fields should have value")
	}
	return nil
}

const (
	SlotStatusActive   = ""
	SlotStatusCanceled = "canceled"
)

func IsKnownSlotStatus(status string) bool {
	switch status {
	case SlotStatusActive, SlotStatusCanceled:
		return true
	}
	return false
}

type SlotStatus string

func (v SlotStatus) IsValid() bool {
	return IsKnownSlotStatus((string)(v))
}

// Timing DTO
type Timing struct {
	Start             DateTime `json:"start" firestore:"start"` // is required field
	End               DateTime `json:"end,omitempty" firestore:"end,omitempty"`
	DurationInMinutes int      `json:"durationInMinutes,omitempty" firestore:"durationInMinutes,omitempty"`
	// TimeZone is an explicit IANA TZDB name for event-planning slots. UTCOffset
	// and EndUTCOffset select an unambiguous instant across DST folds. Legacy
	// non-event slots may omit all three fields and keep their existing timing
	// validation semantics.
	TimeZone     string `json:"timeZone,omitempty" firestore:"timeZone,omitempty"`
	UTCOffset    string `json:"utcOffset,omitempty" firestore:"utcOffset,omitempty"`
	EndUTCOffset string `json:"endUTCOffset,omitempty" firestore:"endUTCOffset,omitempty"`
}

// SnapshotEnd uses recorded elapsed minutes only when they reproduce the
// complete stored local endpoint. This resolves either end of a DST fold
// without changing how incomplete legacy adjustments are interpreted.
func (v Timing) SnapshotEnd(start time.Time) (time.Time, bool) {
	if v.TimeZone == "" || v.TimeZone != start.Location().String() || v.UTCOffset != "" || v.EndUTCOffset != "" ||
		start.Format(editLocalClock) != v.Start.Date+"T"+v.Start.Time ||
		v.DurationInMinutes < 0 || int64(v.DurationInMinutes) > math.MaxInt64/int64(time.Minute) {
		return time.Time{}, false
	}
	end := start.Add(time.Duration(v.DurationInMinutes) * time.Minute)
	return end, end.Format(editLocalClock) == v.End.Date+"T"+v.End.Time
}

// Validate returns error if not valid
func (v Timing) Validate() error {
	if err := v.Start.Validate(); err != nil {
		return err
	}
	if err := v.End.Validate(); err != nil {
		return err
	}
	if v.DurationInMinutes < 0 {
		return validation.NewErrBadRecordFieldValue("durationInMinutes", "should be positive, got: "+strconv.Itoa(v.DurationInMinutes))
	}
	return nil
}

// HappeningSlotTiming DTO
type HappeningSlotTiming struct {
	Timing
	Repeats RepeatPeriod `json:"repeats" firestore:"repeats"`

	Weekdays []WeekdayCode `json:"weekdays,omitempty" firestore:"weekdays,omitempty"`

	// e.g., with [1,3]: repeats=monthly => every 1 & 3d week of every month.
	Weeks []int `json:"weeks,omitempty" firestore:"weeks,omitempty"`
}

func (v HappeningSlotTiming) IsEmpty() bool {
	return v.Start.Date == "" ||
		v.Start.Time == "" ||
		v.End.Time == "" ||
		len(v.Weeks) > 0 ||
		len(v.Weekdays) > 0 ||
		v.DurationInMinutes != 0
}

// Validate returns error if not valid
func (v HappeningSlotTiming) Validate() error {
	if err := v.Timing.Validate(); err != nil {
		return err
	}
	switch v.Repeats {
	case "":
		return validation.NewErrRecordIsMissingRequiredField("repeats")
	case RepeatPeriodWeekly:
		if len(v.Weekdays) == 0 {
			return validation.NewErrBadRecordFieldValue("weekdays", "for weekly recurring happenings weekdays also should be specified")
		}
	case RepeatPeriodOnce, RepeatPeriodDaily, RepeatPeriodMonthly, RepeatPeriodYearly:
		if len(v.Weekdays) > 0 {
			return validation.NewErrBadRecordFieldValue("weekdays", "can be specified only for weekly recurring happenings")
		}
	default:
		return validation.NewErrBadRecordFieldValue("slot.repeats",
			fmt.Sprintf("got '%s', expcted one of: %s",
				v.Repeats, strings.Join(KnownRepeatPeriods, ", ")))
	}
	if v.Repeats == RepeatPeriodOnce {
		if v.Start.Date == "" {
			return validation.NewErrRecordIsMissingRequiredField("slots[0].start.date")
		}
		if v.Start.Time == "" {
			return validation.NewErrRecordIsMissingRequiredField("slots[0].start.time")
		}
		if v.End.Time == "" {
			return validation.NewErrRecordIsMissingRequiredField("slots[0].end.time")
		}
	}
	for i, wd := range v.Weekdays {
		switch wd {
		case "":
			return validation.NewErrRecordIsMissingRequiredField(fmt.Sprintf("weekdays[%v]", i))
		case Monday2, Tuesday2, Wednesday2, Thursday2, Friday2, Saturday2, Sunday2: // OK
		}
	}
	for i, wd := range v.Weeks {
		if wd < 1 || wd > 5 {
			return validation.NewErrBadRecordFieldValue(fmt.Sprintf("weeks[%v]", i), "should be in range 1-5, got: "+strconv.Itoa(wd))
		}
		if i+1 < len(v.Weeks) && slices.Contains(v.Weeks[i+1:], wd) {
			return validation.NewErrBadRecordFieldValue(fmt.Sprintf("weeks[%v]", i), "duplicated value: "+strconv.Itoa(wd))
		}
	}
	return nil
}
