// Package report computes the SLA report (HANDOFF §10) over a range of days from ticket rows.
// It has no database access, so the report page, the Excel file and the PDF share one set of rules.
package report

import (
	"errors"
	"time"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/calendar"
)

// MonthsBack is how far the report reaches: the current month and this many before it (owner,
// 18 Nov). Older days are refused.
const MonthsBack = 12

// Errors DayRange.Validate returns.
var (
	ErrDayInFuture  = errors.New("report: day hasn't come yet")
	ErrDayTooOld    = errors.New("report: day before the oldest one the report shows")
	ErrDaysReversed = errors.New("report: end day before start day")
)

// DayRange is the days a report covers, From to To, both included, read in the organisation's
// time zone (owner, 29 Dec).
type DayRange struct {
	From, To calendar.Date
}

// ThisMonth runs from the 1st to the last day of the month today falls in.
func ThisMonth(today calendar.Date) DayRange {
	// Day 0 is the day before the 1st.
	return DayRange{From: calendar.NewDate(today.Year, today.Month, 1), To: calendar.NewDate(today.Year, today.Month+1, 0)}
}

// Oldest is the earliest day the report shows: the 1st of the month MonthsBack before today's.
func Oldest(today calendar.Date) calendar.Date {
	return calendar.NewDate(today.Year, today.Month-MonthsBack, 1)
}

// Validate keeps r inside the report's window: it starts between Oldest and today, and ends no
// later than the current month, which may still be running.
func (r DayRange) Validate(today calendar.Date) error {
	switch {
	case r.To.Before(r.From):
		return ErrDaysReversed
	case r.From.Before(Oldest(today)):
		return ErrDayTooOld
	case r.From.After(today) || r.To.After(ThisMonth(today).To):
		return ErrDayInFuture
	}
	return nil
}

// Single reports whether r is one day.
func (r DayRange) Single() bool { return r.From == r.To }

// ToDate reports whether r reaches today, so its last day hasn't ended yet.
func (r DayRange) ToDate(today calendar.Date) bool { return !r.To.Before(today) }

// Bounds returns local midnight at the start of From and local midnight after To, in loc. Counting
// calendar days keeps a day 23 or 25 hours long where the clocks change.
func (r DayRange) Bounds(loc *time.Location) (start, end time.Time) {
	return r.From.In(loc), r.To.AddDays(1).In(loc)
}
