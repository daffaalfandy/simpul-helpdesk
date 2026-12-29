package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/httpapi/gen"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
)

// Whoever opens a ticket picks its clock; day targets follow it, and it stays through a priority
// change. Keeping the project's clock stores no choice.
func TestSLAHoursChosenAtCreation(t *testing.T) {
	te := newTicketEnv(t)
	if _, err := te.st.Pool().Exec(context.Background(), `UPDATE project_sla_targets
		SET resolve_value = 2, resolve_unit = 'wd' WHERE project_id = $1`, te.projectA); err != nil {
		t.Fatal(err)
	}
	pick := func(k gen.SlaCalendar) gen.TicketInput {
		in := incident(te.projectA, "VPN slow")
		in.SlaCalendar = &k
		return in
	}
	const day = 24 * time.Hour

	around := te.requester.report(t, pick(gen.SlaCalendarAlways))
	if s := around.Sla; s.Calendar != gen.SlaCalendarAlways || !s.CalendarChosen || s.Resolution != (gen.Duration{Value: 2, Unit: gen.DurationUnitD}) {
		t.Fatalf("24 hours = %+v", s)
	}
	c := te.clocks(t, around.Id)
	if c.ResolutionBudgetMs != (2*day).Milliseconds() || c.ResolutionCalendar != string(sla.CalendarAlways) ||
		c.FirstResponseCalendar != string(sla.CalendarAlways) || !c.ResolutionDueAt.Equal(around.CreatedAt.Add(2*day)) {
		t.Errorf("24-hour clocks = %+v", c)
	}
	raised := decode[gen.Ticket](t, te.supervisor.do(http.MethodPut, "/tickets/"+around.Key+"/priority",
		gen.TicketPriorityInput{Priority: gen.PriorityP1, Reason: "Whole team"}), http.StatusOK)
	if raised.Sla.Calendar != gen.SlaCalendarAlways || !raised.Sla.CalendarChosen {
		t.Errorf("after a priority change = %+v", raised.Sla)
	}

	usual := te.requester.report(t, pick(gen.SlaCalendarBusinessHours))
	if s := usual.Sla; s.CalendarChosen || s.Resolution.Unit != gen.DurationUnitWd || s.BusinessHours.Opens != "08:00" {
		t.Errorf("the project's own clock = %+v", s)
	}
	if left := te.requester.report(t, incident(te.projectA, "No choice")).Sla; left.CalendarChosen || left.Calendar != gen.SlaCalendarBusinessHours {
		t.Errorf("no choice = %+v", left)
	}

	logged := te.agent.logFor(t, te.clientA, te.requesterID, pick(gen.SlaCalendarAlways))
	if !logged.Sla.CalendarChosen {
		t.Errorf("logged by staff = %+v", logged.Sla)
	}
	expectProblem(t, te.requester.do(http.MethodPost, "/tickets", pick("weekends")), http.StatusBadRequest, apperr.CodeInvalidRequest)
}
