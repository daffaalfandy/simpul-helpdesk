package report

import (
	"time"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/ticket"
)

// State sums up where a ticket stands when the report is made (owner, 29 Dec): every ticket is in
// exactly one, so they add up to the total.
type State string

const (
	StateDone       State = "done"        // resolved: the team finished it
	StateClosed     State = "closed"      // the client ended it
	StateOnHold     State = "on_hold"     // open, with its SLA on hold
	StateInProgress State = "in_progress" // every other open ticket, waiting on the client included
)

// StateOf is the state of a ticket with this status, whose SLA is on hold or not.
func StateOf(s ticket.Status, onHold bool) State {
	switch {
	case s == ticket.StatusClosed:
		return StateClosed
	case !s.IsOpen():
		return StateDone
	case onHold:
		return StateOnHold
	default:
		return StateInProgress
	}
}

// Evaluation counts tickets against their SLA. An open ticket counts as within SLA until it
// misses a target.
type Evaluation struct {
	Tickets, Within, Breached int
}

func (e *Evaluation) add(t Ticket) {
	e.Tickets++
	if t.Breached() {
		e.Breached++
	} else {
		e.Within++
	}
}

// PriorityEvaluation is one priority's row.
type PriorityEvaluation struct {
	Priority sla.Priority
	Evaluation
}

// Overview is the end of a project's report: how many tickets there are, by priority and by
// state, and how many kept to their SLA.
type Overview struct {
	Total Evaluation
	// Priorities has a row for every priority, P0 first, with or without tickets.
	Priorities []PriorityEvaluation
	States     map[State]int
}

// OverviewOf counts rows.
func OverviewOf(rows []Ticket) Overview {
	o := Overview{Priorities: make([]PriorityEvaluation, len(sla.Priorities)), States: map[State]int{}}
	index := make(map[sla.Priority]int, len(sla.Priorities))
	for i, p := range sla.Priorities {
		o.Priorities[i].Priority = p
		index[p] = i
	}
	for _, r := range rows {
		o.Total.add(r)
		o.Priorities[index[r.Priority]].add(r)
		o.States[r.State]++
	}
	return o
}

// ClockMinutes is a finished SLA clock in whole minutes: the time it used, and what was left of
// the target (negative when it was missed).
type ClockMinutes struct {
	Used, Left int
}

// MinutesOf measures a finished clock. Time used is rounded down like everywhere in the report,
// but up once the target is missed, so a late ticket never shows 0 minutes left.
func MinutesOf(used, target time.Duration) ClockMinutes {
	used = max(used, 0)
	minutes := int(used / time.Minute)
	if used > target && used%time.Minute != 0 {
		minutes++
	}
	return ClockMinutes{Used: minutes, Left: int(target/time.Minute) - minutes}
}

// Hours and minutes in the units DaysHoursMinutes splits into.
const (
	hoursPerDay    = 24
	minutesPerHour = 60
)

// DaysHoursMinutes splits calendar time into whole days, hours and minutes, rounded down.
func DaysHoursMinutes(d time.Duration) (days, hours, minutes int) {
	total := int(max(d, 0) / time.Minute)
	return total / (hoursPerDay * minutesPerHour), total / minutesPerHour % hoursPerDay, total % minutesPerHour
}
