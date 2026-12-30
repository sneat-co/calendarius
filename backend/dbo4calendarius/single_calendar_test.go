package dbo4calendarius

import (
	"testing"
	"time"

	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func calendarTiming(startDate, startTime, endDate, endTime string) Timing {
	return Timing{Start: DateTime{Date: startDate, Time: startTime}, End: DateTime{Date: endDate, Time: endTime}}
}

func testSingleCalendarHappening(timing Timing) *HappeningDbo {
	return &HappeningDbo{HappeningBase: HappeningBase{
		Type: HappeningTypeSingle, Kind: HappeningKindEvent, Status: HappeningStatusActive, Title: "Family time",
		Slots: map[string]*HappeningSlot{"slot": {HappeningSlotTiming: HappeningSlotTiming{Timing: timing, Repeats: RepeatPeriodOnce}}},
	}}
}

func TestProjectSingleCalendar(t *testing.T) {
	const day = "2027-03-27"
	for name, tt := range map[string]struct {
		timing Timing
		days   []string
		ref    *SingleCalendarRef
	}{
		"all-day inclusive":                 {calendarTiming(day, "", "2027-03-29", ""), []string{day, "2027-03-28", "2027-03-29"}, nil},
		"seven dates":                       {calendarTiming(day, "", "2027-04-02", ""), []string{day, "2027-03-28", "2027-03-29", "2027-03-30", "2027-03-31", "2027-04-01", "2027-04-02"}, nil},
		"eight dates":                       {calendarTiming(day, "", "2027-04-03", ""), nil, &SingleCalendarRef{DateMin: new(day), DateMax: new("2027-04-03")}},
		"first and terminal date":           {calendarTiming(day, "22:30", "2027-03-29", "01:30"), []string{day, "2027-03-28", "2027-03-29"}, nil},
		"implicit overnight":                {calendarTiming(day, "23:30", "", "01:30"), []string{day, "2027-03-28"}, nil},
		"midnight end is exclusive":         {calendarTiming(day, "23:30", "", "24:00"), []string{day}, nil},
		"zero length at midnight":           {calendarTiming(day, "24:00", "", "24:00"), []string{"2027-03-28"}, nil},
		"DST cross midnight":                {Timing{Start: DateTime{Date: day, Time: "23:45"}, TimeZone: "Europe/Dublin", DurationInMinutes: 150}, []string{day, "2027-03-28"}, nil},
		"offset alone and elapsed duration": {Timing{Start: DateTime{Date: day, Time: "23:45"}, UTCOffset: "+14:00", DurationInMinutes: 150}, []string{day, "2027-03-28"}, nil},
		"elapsed end above year 9999":       {Timing{Start: DateTime{Date: "9999-12-31", Time: "23:00"}, DurationInMinutes: 120}, []string{"9999-12-31"}, nil},
		"legacy offsets outside the agenda envelope index in UTC": {Timing{Start: DateTime{Date: day, Time: "00:15"}, UTCOffset: "+15:00", DurationInMinutes: 30}, []string{"2027-03-26"}, nil},
		"invalid wall date beyond year 9999":                      {calendarTiming("9999-12-31", "24:00", "", "25:00"), []string{"9999-12-31"}, nil},
		"unreadable start is kept by its date":                    {calendarTiming(day, "soon", "", ""), []string{day}, nil},
		"unreadable end is kept by start date":                    {calendarTiming(day, "12:00", "", "late"), []string{day}, nil},
		"unreadable zone is kept by start date":                   {Timing{Start: DateTime{Date: day, Time: "23:45"}, TimeZone: "Mars/Base"}, []string{day}, nil},
		"undated":                                                 {calendarTiming("", "", "", ""), nil, &SingleCalendarRef{}},
	} {
		t.Run(name, func(t *testing.T) {
			h := testSingleCalendarHappening(tt.timing)
			projection := ProjectSingleCalendar("home", h)
			assert.Equal(t, tt.ref, projection.Ref)
			assert.ElementsMatch(t, tt.days, SingleCalendarDates(SingleCalendarProjection{}, projection))
			for _, brief := range projection.Days {
				view := brief.HappeningBase()
				assert.Equal(t, h.Title, view.Title)
				assert.Equal(t, tt.timing, view.Slots["slot"].Timing)
				assert.Equal(t, RepeatPeriodOnce, view.Slots["slot"].Repeats)
			}
		})
	}
}

func TestSingleCalendarProjectsNoPrivateSlotFields(t *testing.T) {
	const day = "2027-03-27"
	h := testSingleCalendarHappening(calendarTiming(day, "10:00", "", "11:00"))
	h.Description = "private note"
	h.Slots["slot"].Locations = []Location{{Type: "physical", Title: "private address"}}
	h.Summary = "private summary"
	h.Status = HappeningStatusCanceled
	projection := ProjectSingleCalendar("home", h)
	h.Title = "changed afterwards"
	h.Slots["slot"].Start.Time = "17:00"
	base := projection.Days[day].HappeningBase()
	assert.Equal(t, "Family time", base.Title)
	assert.Equal(t, HappeningStatusCanceled, base.Status)
	assert.Equal(t, "10:00", base.Slots["slot"].Start.Time)
	assert.Empty(t, base.Summary)
	assert.Empty(t, base.Slots["slot"].Locations)
}

func TestSingleCalendarHandlesLegacyMissingAndMultipleSlots(t *testing.T) {
	const first, last = "2027-03-27", "2027-03-30"
	h := testSingleCalendarHappening(calendarTiming(first, "", "", ""))
	h.Slots["missing"] = nil
	h.Slots["later"] = &HappeningSlot{HappeningSlotTiming: HappeningSlotTiming{Timing: calendarTiming(last, "", "", "")}}
	projection := ProjectSingleCalendar("home", h)
	delete(h.Slots, "missing")
	assert.Nil(t, projection.Days[first].HappeningBase().Slots["missing"])
	assert.NotContains(t, projection.Days[first].Slots, "later")
	assert.NotContains(t, projection.Days[last].Slots, "slot")
	assert.Equal(t, []string{first, last}, SingleCalendarDates(projection, ProjectSingleCalendar("home", h)))
	assert.NotContains(t, ProjectSingleCalendar("home", h).Days, "2027-03-28")

	h.Dates = []string{"invalid", first}
	h.Slots = nil
	require.Contains(t, ProjectSingleCalendar("home", h).Days, first)
	h.Kind = HappeningKindTask
	h.Dates = nil
	assert.Empty(t, ProjectSingleCalendar("home", h))
	h.Status = HappeningStatusArchived
	assert.Empty(t, ProjectSingleCalendar("home", h))
	assert.Empty(t, ProjectSingleCalendar("home", nil))
	h.Type = HappeningTypeRecurring
	assert.Empty(t, ProjectSingleCalendar("home", h))
}

func TestSingleCalendarRefOverlap(t *testing.T) {
	const first, last = "2027-03-27", "2027-03-30"
	assert.True(t, (SingleCalendarRef{new(first), new(last)}).Overlaps(last, last))
	assert.True(t, (SingleCalendarRef{new(first), new(last)}).Overlaps(first, first))
	assert.False(t, (SingleCalendarRef{new(first), new(last)}).Overlaps("2027-04-01", "2027-04-04"))
	assert.False(t, (SingleCalendarRef{new(first), new(last)}).Overlaps("2027-03-01", "2027-03-04"))
	assert.False(t, (SingleCalendarRef{new(last), new(first)}).Overlaps(first, last))
	assert.False(t, (SingleCalendarRef{DateMin: new(first)}).Overlaps(first, last))
	assert.False(t, (SingleCalendarRef{DateMax: new(last)}).Overlaps(first, last))
	assert.False(t, (SingleCalendarRef{}).Overlaps(first, last))
	assert.True(t, (SingleCalendarRef{}).Undated())
	assert.False(t, (SingleCalendarRef{DateMax: new("")}).Undated())
}

func TestTimedSlotClockSemantics(t *testing.T) {
	const day = "2027-03-28"
	zone, err := time.LoadLocation("Europe/Dublin")
	require.NoError(t, err)
	for _, invalid := range []DateTime{{Date: "bad", Time: "10:00"}, {Date: day, Time: "noon"}, {Date: "0000-01-01", Time: "10:00"}} {
		_, ok := SlotInstant(invalid.Date, invalid.Time, "", zone)
		assert.False(t, ok)
	}
	for name, tt := range map[string]struct {
		timing Timing
		why    string
		length time.Duration
	}{
		"clock jumps over the requested end": {calendarTiming(day, "01:45", day, "02:00"), "", 15 * time.Minute},
		"overnight":                          {calendarTiming(day, "23:30", "", "01:00"), "", 90 * time.Minute},
		"ends before start":                  {calendarTiming(day, "12:00", day, "10:00"), "it ends before it starts", 0},
		"missing clock for a dated end":      {calendarTiming(day, "12:00", "2027-03-29", ""), "its end is not a valid date and time", 0},
		"negative length":                    {Timing{Start: DateTime{Date: day, Time: "10:00"}, DurationInMinutes: -1}, "its duration is not valid", 0},
		"overflow length":                    {Timing{Start: DateTime{Date: day, Time: "10:00"}, DurationInMinutes: maxSlotMinutes + 1}, "its duration is not valid", 0},
		"bad clock end":                      {calendarTiming(day, "12:00", day, "soon"), "its end is not a valid date and time", 0},
		"bad end date":                       {calendarTiming(day, "12:00", "invalid", "15:00"), "its end is not a valid date and time", 0},
	} {
		t.Run(name, func(t *testing.T) {
			at, ok := SlotInstant(tt.timing.Start.Date, tt.timing.Start.Time, "", zone)
			require.True(t, ok)
			end, why := TimedSlotEnd(at, tt.timing, zone)
			assert.Equal(t, tt.why, why)
			if why == "" {
				assert.Equal(t, tt.length, end.Sub(at))
			}
		})
	}
}

func TestCalendarDayWithSingles(t *testing.T) {
	projection := ProjectSingleCalendar("home", testSingleCalendarHappening(calendarTiming("2027-03-27", "12:00", "", "13:00")))
	day := CalendarDayDbo{Singles: map[string]*SingleCalendarBrief{"e": projection.Days["2027-03-27"]}}
	assert.False(t, day.IsEmpty())
	require.NoError(t, day.Validate())
	assert.True(t, (CalendarDayDbo{}).IsEmpty())
}

func TestSingleCalendarProjectsOnlyWholeEventSameSpaceContacts(t *testing.T) {
	const home = "home"
	const day = "2027-03-27"
	h := testSingleCalendarHappening(calendarTiming(day, "10:00", "", "11:00"))
	require.Equal(t, []string{}, *ProjectSingleCalendar(home, h).Days[day].ContactIDs)
	member := &dbo4linkage.RelatedItem{RolesOfItem: dbo4linkage.RelationshipRoles{"participant": {}}}
	h.Related = dbo4linkage.RelatedModules{
		ParticipantRolesModuleID: {
			ParticipantRolesCollectionID: {
				"member@home":       member,
				"member":            member,
				"associated@home":   {Associated: true},
				"inverse":           {RolesToItem: dbo4linkage.RelationshipRoles{"participant": {}}},
				"@home":             member,
				"foreign@elsewhere": member,
				"empty":             nil,
				"note-only":         {Note: "not a document relationship"},
				"subpath-only":      {SubPaths: map[string]*dbo4linkage.RelatedItem{"slots/a": member}},
			},
			"other-collection": {"someone": member},
		},
		"other-extension": {ParticipantRolesCollectionID: {"someone": member}},
	}
	h.Slots["slot"].Related = dbo4linkage.RelatedModules{ParticipantRolesModuleID: {ParticipantRolesCollectionID: {"slot-member": member}}}
	require.Equal(t, []string{"associated", "inverse", "member"}, *ProjectSingleCalendar(home, h).Days[day].ContactIDs)
}
