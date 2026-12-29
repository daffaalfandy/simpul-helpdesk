package report

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/calendar"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/ticket"
)

var jakarta = mustZone("Asia/Jakarta")

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

func date(y int, m time.Month, d int) calendar.Date { return calendar.NewDate(y, m, d) }

func TestDayRangeValidate(t *testing.T) {
	today := date(2026, time.November, 18)
	tests := []struct {
		name     string
		from, to calendar.Date
		want     error
		toDate   bool
	}{
		{"this month, still running", date(2026, time.November, 1), date(2026, time.November, 30), nil, true},
		{"up to today", date(2026, time.November, 10), today, nil, true},
		{"up to yesterday", date(2026, time.November, 10), date(2026, time.November, 17), nil, false},
		{"one day", date(2026, time.October, 5), date(2026, time.October, 5), nil, false},
		{"across the year end", date(2025, time.December, 20), date(2026, time.January, 10), nil, false},
		{"the whole window", date(2025, time.November, 1), date(2026, time.November, 30), nil, true},
		{"a day before the window", date(2025, time.October, 31), today, ErrDayTooOld, true},
		{"past this month", date(2026, time.November, 1), date(2026, time.December, 1), ErrDayInFuture, true},
		{"starts tomorrow", date(2026, time.November, 19), date(2026, time.November, 30), ErrDayInFuture, true},
		{"reversed", today, date(2026, time.November, 17), ErrDaysReversed, false},
	}
	for _, tt := range tests {
		r := DayRange{From: tt.from, To: tt.to}
		if err := r.Validate(today); !errors.Is(err, tt.want) {
			t.Errorf("%s: Validate = %v, want %v", tt.name, err, tt.want)
		}
		if got := r.ToDate(today); got != tt.toDate {
			t.Errorf("%s: ToDate = %v, want %v", tt.name, got, tt.toDate)
		}
	}
}

func TestThisMonthAndOldest(t *testing.T) {
	tests := []struct{ today, from, to, oldest calendar.Date }{
		{date(2026, time.November, 18), date(2026, time.November, 1), date(2026, time.November, 30), date(2025, time.November, 1)},
		{date(2028, time.February, 29), date(2028, time.February, 1), date(2028, time.February, 29), date(2027, time.February, 1)},
		{date(2026, time.December, 31), date(2026, time.December, 1), date(2026, time.December, 31), date(2025, time.December, 1)},
	}
	for _, tt := range tests {
		if got := ThisMonth(tt.today); got != (DayRange{From: tt.from, To: tt.to}) {
			t.Errorf("ThisMonth(%s) = %s to %s", tt.today, got.From, got.To)
		}
		if got := Oldest(tt.today); got != tt.oldest {
			t.Errorf("Oldest(%s) = %s, want %s", tt.today, got, tt.oldest)
		}
	}
}

func TestDayRangeBounds(t *testing.T) {
	newYork := mustZone("America/New_York")
	tests := []struct {
		name       string
		r          DayRange
		loc        *time.Location
		start, end time.Time
	}{
		{"both days included", DayRange{date(2026, time.November, 3), date(2026, time.November, 9)}, jakarta,
			time.Date(2026, time.November, 3, 0, 0, 0, 0, jakarta), time.Date(2026, time.November, 10, 0, 0, 0, 0, jakarta)},
		{"the last day of the year", DayRange{date(2026, time.December, 31), date(2026, time.December, 31)}, jakarta,
			time.Date(2026, time.December, 31, 0, 0, 0, 0, jakarta), time.Date(2027, time.January, 1, 0, 0, 0, 0, jakarta)},
		// The clocks go back on 1 November in New York: that day is 25 hours long.
		{"DST zone", DayRange{date(2026, time.November, 1), date(2026, time.November, 1)}, newYork,
			time.Date(2026, time.November, 1, 0, 0, 0, 0, newYork), time.Date(2026, time.November, 2, 0, 0, 0, 0, newYork)},
	}
	for _, tt := range tests {
		if start, end := tt.r.Bounds(tt.loc); !start.Equal(tt.start) || !end.Equal(tt.end) {
			t.Errorf("%s: Bounds = %v .. %v, want %v .. %v", tt.name, start, end, tt.start, tt.end)
		}
	}
}

func minutes(n int) *time.Duration {
	d := time.Duration(n) * time.Minute
	return &d
}

func pct(v float64) *float64 { return &v }

var (
	clientA  = Ref{uuid.MustParse("00000000-0000-0000-0000-00000000000a"), "Dinas Kominfo Jambi"}
	clientB  = Ref{uuid.MustParse("00000000-0000-0000-0000-00000000000b"), "bappeda Prov. Riau"}
	projectX = uuid.MustParse("00000000-0000-0000-0000-0000000000f1")
)

func portal(first *time.Duration) Ticket {
	return Ticket{ProjectID: projectX, Priority: sla.P2, Type: ticket.TypeIncident, Channel: ticket.ChannelPortal,
		FirstResponse: first, PausesWhileWaiting: true}
}

// held is an unanswered ticket that was on hold for n minutes.
func held(n int) Ticket {
	t := portal(nil)
	t.Held = minutes(n)
	return t
}

func TestSummarize(t *testing.T) {
	logged := portal(minutes(0))
	logged.Channel = ticket.ChannelPhone
	request := portal(minutes(30))
	request.Type = ticket.TypeRequest
	lateReply := portal(minutes(90))
	lateReply.FirstResponseBreached = true
	lateFix := portal(minutes(10))
	lateFix.ResolutionBreached = true
	bothLate := portal(minutes(50))
	bothLate.FirstResponseBreached, bothLate.ResolutionBreached = true, true

	inState := func(s State) Ticket {
		t := portal(nil)
		t.State = s
		return t
	}

	tests := []struct {
		name string
		rows []Ticket
		want Figures
	}{
		{name: "no tickets", rows: nil, want: Figures{}},
		{
			name: "split, average of answered portal reports",
			rows: []Ticket{portal(minutes(10)), request, portal(nil)},
			want: Figures{Tickets: 3, Incidents: 2, Requests: 1, WithinPercent: pct(100), AvgFirstResponse: minutes(20)},
		},
		{
			// Logged tickets are answered when logged; counting them would pull the average to 0.
			name: "tickets the team logs stay out of the average",
			rows: []Ticket{portal(minutes(40)), logged},
			want: Figures{Tickets: 2, Incidents: 2, WithinPercent: pct(100), AvgFirstResponse: minutes(40)},
		},
		{
			name: "only logged tickets: no average",
			rows: []Ticket{logged},
			want: Figures{Tickets: 1, Incidents: 1, WithinPercent: pct(100)},
		},
		{
			name: "a ticket that missed both targets is one breach",
			rows: []Ticket{lateReply, lateFix, bothLate, portal(minutes(10))},
			want: Figures{Tickets: 4, Incidents: 4, Breaches: 3, WithinPercent: pct(25), AvgFirstResponse: minutes(40)},
		},
		{
			// A hold over a night takes no working time, but the ticket was still on hold.
			name: "holds add up, and change nothing else",
			rows: []Ticket{held(240), held(80), held(0), portal(nil)},
			want: Figures{Tickets: 4, Incidents: 4, WithinPercent: pct(100), HeldTickets: 3, HeldTime: 320 * time.Minute},
		},
		{
			name: "finished by the team and ended by the client are counted apart, open ones in neither",
			rows: []Ticket{inState(StateDone), inState(StateDone), inState(StateClosed), inState(StateInProgress), inState(StateOnHold)},
			want: Figures{Tickets: 5, Incidents: 5, Done: 2, Closed: 1, WithinPercent: pct(100)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Summarize(tt.rows)
			if !sameFigures(got, tt.want) {
				t.Errorf("Summarize = %s, want %s", show(got), show(tt.want))
			}
		})
	}
}

func TestBelowTarget(t *testing.T) {
	tests := []struct {
		within *float64
		want   bool
	}{
		{nil, false}, // no tickets is never below target
		{pct(89.9), true},
		{pct(TargetPercent), false},
		{pct(100), false},
	}
	for _, tt := range tests {
		if got := (Figures{WithinPercent: tt.within}).BelowTarget(); got != tt.want {
			t.Errorf("BelowTarget(%v) = %v, want %v", deref(tt.within), got, tt.want)
		}
	}
}

// on returns n copies of a ticket on project p; breached of them missed a target.
func on(p uuid.UUID, n, breached int) []Ticket {
	out := make([]Ticket, n)
	for i := range out {
		out[i] = portal(minutes(10))
		out[i].ProjectID = p
		out[i].ResolutionBreached = i < breached
	}
	return out
}

func TestBuild(t *testing.T) {
	eOffice := Project{ID: uuid.New(), Name: "e-Office", Client: clientA, Active: true}
	email := Project{ID: uuid.New(), Name: "Email", Client: clientA, Active: true}
	website := Project{ID: uuid.New(), Name: "website", Client: clientB, Active: true}
	sipd := Project{ID: uuid.New(), Name: "SIPD", Client: clientB, Active: true}
	legacy := Project{ID: uuid.New(), Name: "Legacy portal", Client: clientA, Active: false}
	archive := Project{ID: uuid.New(), Name: "Archive", Client: clientB, Active: false}
	all := []Project{eOffice, email, website, sipd, legacy, archive}

	tests := []struct {
		name                    string
		projects                []Project
		rows                    []Ticket
		order                   []string
		tickets, breaches       int
		withTickets, belowCount int
	}{
		{
			name:     "no tickets: active projects by client, then name; hidden ones left out",
			projects: all,
			order:    []string{"bappeda Prov. Riau/SIPD", "bappeda Prov. Riau/website", "Dinas Kominfo Jambi/e-Office", "Dinas Kominfo Jambi/Email"},
		},
		{
			// e-Office: 1 of 10 breached (90%, on target). website: 1 of 2 (50%). Legacy is hidden
			// but has a ticket this month, so it is listed and counted.
			name:     "busiest first; a hidden project with tickets is listed",
			projects: all,
			rows:     slices.Concat(on(eOffice.ID, 10, 1), on(website.ID, 2, 1), on(legacy.ID, 1, 0)),
			order: []string{"Dinas Kominfo Jambi/e-Office", "bappeda Prov. Riau/website", "Dinas Kominfo Jambi/Legacy portal",
				"bappeda Prov. Riau/SIPD", "Dinas Kominfo Jambi/Email"},
			tickets: 13, breaches: 2, withTickets: 3, belowCount: 1,
		},
		{
			name:     "tickets of projects not listed are left out",
			projects: []Project{eOffice},
			rows:     slices.Concat(on(eOffice.ID, 2, 0), on(uuid.New(), 3, 3)),
			order:    []string{"Dinas Kominfo Jambi/e-Office"},
			tickets:  2, withTickets: 1,
		},
		{
			name:     "ties on tickets sort by client, then project, ignoring case",
			projects: all,
			rows:     slices.Concat(on(email.ID, 1, 0), on(sipd.ID, 1, 0), on(eOffice.ID, 1, 0), on(website.ID, 1, 0)),
			order: []string{"bappeda Prov. Riau/SIPD", "bappeda Prov. Riau/website", "Dinas Kominfo Jambi/e-Office",
				"Dinas Kominfo Jambi/Email"},
			tickets: 4, withTickets: 4,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rep := Build(tt.projects, tt.rows)
			var order []string
			for _, g := range rep.Projects {
				order = append(order, g.Client.Name+"/"+g.Name)
			}
			if !slices.Equal(order, tt.order) {
				t.Errorf("order = %v, want %v", order, tt.order)
			}
			if rep.Totals.Tickets != tt.tickets || rep.Totals.Breaches != tt.breaches {
				t.Errorf("totals = %s, want %d tickets and %d breaches", show(rep.Totals), tt.tickets, tt.breaches)
			}
			if rep.ProjectsWithTickets != tt.withTickets || rep.ProjectsBelowTarget != tt.belowCount {
				t.Errorf("with tickets = %d, below target = %d; want %d and %d",
					rep.ProjectsWithTickets, rep.ProjectsBelowTarget, tt.withTickets, tt.belowCount)
			}
			for _, g := range rep.Projects {
				if g.Tickets == 0 && (g.WithinPercent != nil || g.BelowTarget()) {
					t.Errorf("%s without tickets = %s, want empty and not below target", g.Name, show(g.Figures))
				}
			}
		})
	}
}

func TestStateOf(t *testing.T) {
	for _, s := range ticket.Statuses {
		want := StateInProgress
		switch s {
		case ticket.StatusResolved:
			want = StateDone
		case ticket.StatusClosed:
			want = StateClosed
		}
		if got := StateOf(s, false); got != want {
			t.Errorf("StateOf(%s) = %s, want %s", s, got, want)
		}
		if want == StateInProgress {
			want = StateOnHold
		}
		if got := StateOf(s, true); got != want {
			t.Errorf("StateOf(%s, on hold) = %s, want %s", s, got, want)
		}
	}
}

func TestOverviewOf(t *testing.T) {
	at := func(p sla.Priority, st State, n, breached int) []Ticket {
		out := on(projectX, n, breached)
		for i := range out {
			out[i].Priority, out[i].State = p, st
		}
		return out
	}
	tests := []struct {
		name     string
		rows     []Ticket
		total    Evaluation
		rowsWant []string
		states   map[State]int
	}{
		{name: "no tickets: every priority, all zero", rowsWant: []string{"P0 0/0/0", "P1 0/0/0", "P2 0/0/0", "P3 0/0/0", "P4 0/0/0"}},
		{
			name: "P0 first whatever the row order",
			rows: slices.Concat(at(sla.P4, StateOnHold, 1, 0), at(sla.P0, StateDone, 2, 1), at(sla.P2, StateInProgress, 3, 0),
				at(sla.P2, StateDone, 2, 2), at(sla.P1, StateClosed, 2, 1)),
			total:    Evaluation{Tickets: 10, Within: 6, Breached: 4},
			rowsWant: []string{"P0 2/1/1", "P1 2/1/1", "P2 5/3/2", "P3 0/0/0", "P4 1/1/0"},
			states:   map[State]int{StateDone: 4, StateClosed: 2, StateInProgress: 3, StateOnHold: 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := OverviewOf(tt.rows)
			if o.Total != tt.total {
				t.Errorf("total = %+v, want %+v", o.Total, tt.total)
			}
			var got []string
			for _, p := range o.Priorities {
				got = append(got, fmt.Sprintf("%s %d/%d/%d", p.Priority, p.Tickets, p.Within, p.Breached))
			}
			if !slices.Equal(got, tt.rowsWant) {
				t.Errorf("rows = %v, want %v", got, tt.rowsWant)
			}
			if !maps.Equal(o.States, tt.states) {
				t.Errorf("states = %v, want %v", o.States, tt.states)
			}
			sum := 0
			for _, n := range o.States {
				sum += n
			}
			if sum != o.Total.Tickets {
				t.Errorf("states add up to %d of %d tickets", sum, o.Total.Tickets)
			}
		})
	}
}

func TestMinutesOf(t *testing.T) {
	const target = 4 * time.Hour
	tests := []struct {
		name string
		used time.Duration
		want ClockMinutes
	}{
		{"answered at once", 0, ClockMinutes{0, 240}},
		{"seconds are dropped while there is time", 16*time.Minute + 59*time.Second, ClockMinutes{16, 224}},
		{"exactly on target is on time", target, ClockMinutes{240, 0}},
		{"a second late is a minute late", target + time.Second, ClockMinutes{241, -1}},
		{"late by whole minutes", target + 90*time.Minute, ClockMinutes{330, -90}},
		{"never negative", -time.Minute, ClockMinutes{0, 240}},
	}
	for _, tt := range tests {
		if got := MinutesOf(tt.used, target); got != tt.want {
			t.Errorf("%s: MinutesOf(%v) = %+v, want %+v", tt.name, tt.used, got, tt.want)
		}
	}
}

func TestDaysHoursMinutes(t *testing.T) {
	tests := []struct {
		d              time.Duration
		days, hours, m int
	}{
		{0, 0, 0, 0},
		{59 * time.Second, 0, 0, 0},
		{25*time.Hour + 5*time.Minute, 1, 1, 5},
		{48 * time.Hour, 2, 0, 0},
		{-time.Hour, 0, 0, 0},
	}
	for _, tt := range tests {
		if d, h, m := DaysHoursMinutes(tt.d); d != tt.days || h != tt.hours || m != tt.m {
			t.Errorf("DaysHoursMinutes(%v) = %d, %d, %d", tt.d, d, h, m)
		}
	}
}

func TestWaitingPauseOf(t *testing.T) {
	pausing := portal(nil)
	running := portal(nil)
	running.PausesWhileWaiting = false
	tests := []struct {
		rows   []Ticket
		want   WaitingPause
		wantOK bool
	}{
		{nil, "", false},
		{[]Ticket{pausing, pausing}, WaitingPauseAll, true},
		{[]Ticket{pausing, running}, WaitingPauseSome, true},
		{[]Ticket{running}, WaitingPauseNone, true},
	}
	for _, tt := range tests {
		got, ok := WaitingPauseOf(tt.rows)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("WaitingPauseOf(%d rows) = %q, %v; want %q, %v", len(tt.rows), got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestHoursMinutes(t *testing.T) {
	tests := []struct {
		d    time.Duration
		h, m int
	}{
		{0, 0, 0},
		{59 * time.Second, 0, 0},
		{16*time.Minute + 40*time.Second, 0, 16},
		{26*time.Hour + 5*time.Minute, 26, 5},
		{-time.Minute, 0, 0},
	}
	for _, tt := range tests {
		if h, m := HoursMinutes(tt.d); h != tt.h || m != tt.m {
			t.Errorf("HoursMinutes(%v) = %d, %d; want %d, %d", tt.d, h, m, tt.h, tt.m)
		}
	}
}

func sameFigures(a, b Figures) bool {
	return a.Tickets == b.Tickets && a.Incidents == b.Incidents && a.Requests == b.Requests &&
		a.Done == b.Done && a.Closed == b.Closed &&
		a.Breaches == b.Breaches && deref(a.WithinPercent) == deref(b.WithinPercent) &&
		(a.WithinPercent == nil) == (b.WithinPercent == nil) &&
		(a.AvgFirstResponse == nil) == (b.AvgFirstResponse == nil) &&
		(a.AvgFirstResponse == nil || *a.AvgFirstResponse == *b.AvgFirstResponse) &&
		a.HeldTickets == b.HeldTickets && a.HeldTime == b.HeldTime
}

func deref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

func show(f Figures) string {
	return fmt.Sprintf("{tickets %d, incidents %d, requests %d, done %d, closed %d, breaches %d, within %v, avg %v, held %d for %s}",
		f.Tickets, f.Incidents, f.Requests, f.Done, f.Closed, f.Breaches, deref(f.WithinPercent), deref(f.AvgFirstResponse), f.HeldTickets, f.HeldTime)
}

func TestClockOutcome(t *testing.T) {
	tests := []struct {
		met, breached, done bool
		want                Outcome
	}{
		{met: true, want: OutcomeMet},
		{met: true, breached: true, want: OutcomeBreached}, // met late
		{breached: true, want: OutcomeBreached},
		{done: true, want: OutcomeMet}, // resolved before any reply, in time
		{want: OutcomeRunning},
	}
	for _, tt := range tests {
		if got := ClockOutcome(tt.met, tt.breached, tt.done); got != tt.want {
			t.Errorf("ClockOutcome(met %v, breached %v, done %v) = %s, want %s", tt.met, tt.breached, tt.done, got, tt.want)
		}
	}
}
