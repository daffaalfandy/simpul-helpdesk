package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/httpapi/gen"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
)

var everyDay = []gen.Weekday{gen.WeekdaySun, gen.WeekdayMon, gen.WeekdayTue, gen.WeekdayWed, gen.WeekdayThu, gen.WeekdayFri, gen.WeekdaySat}

func hoursPath(client uuid.UUID) string { return "/clients/" + client.String() + "/business-hours" }

func ownHours(opens, closes string) gen.ClientBusinessHoursInput {
	return gen.ClientBusinessHoursInput{Hours: &gen.BusinessHoursInput{Weekdays: everyDay, Opens: opens, Closes: closes}}
}

// due is the resolution due time the ticket should have on its client's clock.
func (te *ticketEnv) due(t *testing.T, tk gen.Ticket, client uuid.UUID, budget time.Duration) time.Time {
	t.Helper()
	s, err := sla.LoadSchedules(context.Background(), te.st.Q(), te.org, client)
	if err != nil {
		t.Fatal(err)
	}
	return s.For(sla.CalendarBusinessHours).Add(tk.CreatedAt, budget)
}

// A client's hours move the due times of its own open tickets and nobody else's.
func TestClientHoursMoveItsOpenTickets(t *testing.T) {
	te := newTicketEnv(t)
	mine := te.requester.report(t, incident(te.projectA, "VPN slow"))
	theirs := te.otherRequester.report(t, incident(te.projectB, "Wi-Fi down"))
	beforeTheirs := te.clocks(t, theirs.Id)

	c := decode[gen.Client](t, te.admin.do(http.MethodPut, hoursPath(te.clientA), ownHours("00:00", "02:00")), http.StatusOK)
	if !c.OwnBusinessHours || c.BusinessHours.Opens != "00:00" || c.BusinessHours.WorkingDayMinutes != 120 || len(c.BusinessHours.Weekdays) != len(everyDay) {
		t.Fatalf("client = %+v", c)
	}
	if n := runJobs(t, te.env, te.recompute); n != 1 {
		t.Fatalf("recompute jobs = %d, want 1", n)
	}
	budget := 4 * time.Hour // P2 in the fixture
	if got, want := te.clocks(t, mine.Id).ResolutionDueAt, te.due(t, mine, te.clientA, budget); got == nil || !got.Equal(want.Truncate(time.Microsecond)) {
		t.Errorf("own hours: due %v, want %v", got, want)
	}
	if after := te.clocks(t, theirs.Id); !after.ComputedAt.Equal(beforeTheirs.ComputedAt) {
		t.Error("another client's ticket was recomputed")
	}

	// The report form shows the client's hours, and so does the client list.
	intake := decode[gen.Intake](t, te.requester.do(http.MethodGet, "/intake", nil), http.StatusOK)
	if intake.BusinessHours.Closes != "02:00" {
		t.Errorf("intake hours = %+v", intake.BusinessHours)
	}
	for _, c := range decode[[]gen.Client](t, te.supervisor.do(http.MethodGet, "/clients", nil), http.StatusOK) {
		if own := c.Id == te.clientA; c.OwnBusinessHours != own {
			t.Errorf("%s: own hours = %v, want %v", c.Name, c.OwnBusinessHours, own)
		}
	}

	c = decode[gen.Client](t, te.admin.do(http.MethodPut, hoursPath(te.clientA), gen.ClientBusinessHoursInput{}), http.StatusOK)
	if c.OwnBusinessHours || c.BusinessHours.Opens != "08:00" {
		t.Errorf("after giving the hours back = %+v", c.BusinessHours)
	}
}

// A project's working-day targets are compared using its client's working day.
func TestProjectTargetsUseTheClientsWorkingDay(t *testing.T) {
	te := newTicketEnv(t)
	path := "/projects/" + te.projectA.String()
	in := decode[gen.Project](t, te.supervisor.do(http.MethodGet, path, nil), http.StatusOK).Sla
	for i := range in.Targets {
		in.Targets[i].FirstResponse = gen.Duration{Value: 3, Unit: gen.DurationUnitH}
		in.Targets[i].Resolve = gen.Duration{Value: 1, Unit: gen.DurationUnitWd}
		in.Targets[i].Deliver = gen.Duration{Value: 1, Unit: gen.DurationUnitWd}
	}
	decode[gen.Project](t, te.supervisor.do(http.MethodPut, path+"/sla", in), http.StatusOK)
	decode[gen.Client](t, te.admin.do(http.MethodPut, hoursPath(te.clientA), ownHours("08:00", "10:00")), http.StatusOK)
	if p := decode[gen.Project](t, te.supervisor.do(http.MethodGet, path, nil), http.StatusOK); p.WorkingDayMinutes != 120 {
		t.Errorf("project's working day = %d min, want the client's 120", p.WorkingDayMinutes)
	}
	expectProblem(t, te.supervisor.do(http.MethodPut, path+"/sla", in), http.StatusBadRequest, apperr.CodeInvalidSlaTargets)
}

func TestClientHoursAccess(t *testing.T) {
	te := newTicketEnv(t)
	for _, s := range []session{te.supervisor, te.agent, te.requester} {
		expectProblem(t, s.do(http.MethodPut, hoursPath(te.clientA), ownHours("08:00", "12:00")), http.StatusForbidden, apperr.CodeForbidden)
	}
	b := te.secondOrganization(t, "Vendor B", "VB")
	expectProblem(t, te.admin.in(b).do(http.MethodPut, hoursPath(te.clientA), ownHours("08:00", "12:00")), http.StatusNotFound, apperr.CodeNotFound)
	expectProblem(t, te.admin.do(http.MethodPut, hoursPath(te.clientA), ownHours("12:00", "08:00")), http.StatusBadRequest, apperr.CodeInvalidBusinessHours)
}
