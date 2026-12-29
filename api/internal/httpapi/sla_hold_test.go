package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/auth"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/httpapi/gen"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/notification"
)

const holdReason = "Waiting for server access"

func (s session) hold(key, reason string) *httptest.ResponseRecorder {
	in := gen.SlaHoldInput{}
	if reason != "" {
		in.Reason = &reason
	}
	return s.do(http.MethodPost, "/tickets/"+key+"/sla/hold", in)
}

func (s session) resume(key string) *httptest.ResponseRecorder {
	return s.do(http.MethodPost, "/tickets/"+key+"/sla/resume", nil)
}

// aroundTheClock makes P0 on the project run 24/7, so a test doesn't depend on today's hours:
// 15 minutes to respond, 1 hour to resolve.
func (te *ticketEnv) aroundTheClock(t *testing.T, project uuid.UUID) {
	t.Helper()
	if _, err := te.st.Pool().Exec(context.Background(), `UPDATE project_sla_targets SET first_response_value = 15,
		first_response_unit = 'min', resolve_value = 1, resolve_unit = 'h', calendar = 'always'
		WHERE project_id = $1 AND priority = 'P0'`, project); err != nil {
		t.Fatal(err)
	}
}

// Both sides hold and resume; while on hold nothing runs, nothing is due and no scan flags it.
func TestSLAHoldAndResume(t *testing.T) {
	te := newTicketEnv(t)
	te.aroundTheClock(t, te.projectA)
	in := incident(te.projectA, "Whole office offline")
	in.Priority = gen.PriorityP0
	tk := te.requester.report(t, in)

	got := decode[gen.Ticket](t, te.requester.hold(tk.Key, ""), http.StatusOK)
	if h := got.Sla.Hold; h == nil || h.By == nil || *h.By == "" || h.Reason != nil {
		t.Fatalf("hold = %+v", got.Sla.Hold)
	}
	if fr, res := got.Sla.FirstResponseClock, got.Sla.ResolutionClock; fr.Phase != gen.SlaPhasePaused || res.Phase != gen.SlaPhasePaused {
		t.Errorf("phases on hold = %s, %s", fr.Phase, res.Phase)
	}
	if c := te.clocks(t, tk.Id); c.FirstResponseDueAt != nil || c.ResolutionDueAt != nil {
		t.Errorf("due while on hold: %+v", c)
	}
	te.scanAt(t, tk.CreatedAt.Add(48*time.Hour))
	if flags := te.auditActionsLike(t, "ticket.sla_breached"); len(flags) != 0 {
		t.Errorf("a ticket on hold breached: %v", flags)
	}
	expectProblem(t, te.requester.hold(tk.Key, ""), http.StatusConflict, apperr.CodeSLAAlreadyOnHold)

	// The board says it's on hold.
	for _, col := range te.agent.board(t, "").Columns {
		for _, card := range col.Cards {
			if card.Key == tk.Key && (card.Sla == nil || !card.Sla.OnHold || card.Sla.Phase != gen.SlaPhasePaused) {
				t.Errorf("card = %+v", card.Sla)
			}
		}
	}

	// Moving the ticket and answering it don't lift the hold.
	decode[gen.TicketMessage](t, te.agent.message(tk.Key, gen.MessageVisibilityPublic, "We'll wait for you."), http.StatusCreated)
	if moved := decode[gen.Ticket](t, te.agent.setStatus(tk.Key, gen.TicketStatusInProgress, ""), http.StatusOK); moved.Sla.Hold == nil {
		t.Error("a status change ended the hold")
	}

	// Staff resume what the client held, and the other way round, with a reason the client sees.
	resumed := decode[gen.Ticket](t, te.agent.resume(tk.Key), http.StatusOK)
	if resumed.Sla.Hold != nil || resumed.Sla.ResolutionClock.Phase != gen.SlaPhaseRunning || resumed.Sla.ResolutionClock.DueAt == nil {
		t.Errorf("resumed = %+v, clock %+v", resumed.Sla.Hold, resumed.Sla.ResolutionClock)
	}
	expectProblem(t, te.agent.resume(tk.Key), http.StatusConflict, apperr.CodeSLANotOnHold)
	expectProblem(t, te.agent.hold(tk.Key, " "), http.StatusBadRequest, apperr.CodeReasonRequired)
	decode[gen.Ticket](t, te.agent.hold(tk.Key, holdReason), http.StatusOK)
	if h := te.requester.ticket(t, tk.Key).Sla.Hold; h == nil || h.Reason == nil || *h.Reason != holdReason {
		t.Errorf("the client reads %+v", h)
	}
	decode[gen.Ticket](t, te.requester.resume(tk.Key), http.StatusOK)

	// An audit entry can't be erased, so a requester's words never get into one.
	expectProblem(t, te.requester.hold(tk.Key, "My phone is 0812"), http.StatusBadRequest, apperr.CodeInvalidRequest)
}

// Resolving ends the hold and says so; done tickets can't be held.
func TestResolvingEndsTheHold(t *testing.T) {
	te := newTicketEnv(t)
	tk := te.requester.report(t, incident(te.projectA, "Printer offline"))
	decode[gen.Ticket](t, te.requester.hold(tk.Key, ""), http.StatusOK)
	if done := decode[gen.Ticket](t, te.agent.setStatus(tk.Key, gen.TicketStatusResolved, ""), http.StatusOK); done.Sla.Hold != nil {
		t.Fatalf("resolved but still on hold: %+v", done.Sla.Hold)
	}
	if got := te.auditActionsLike(t, "ticket.sla_%"); strings.Join(got, " ") != "ticket.sla_held ticket.sla_resumed" {
		t.Errorf("log = %v", got)
	}
	expectProblem(t, te.agent.hold(tk.Key, holdReason), http.StatusConflict, apperr.CodeSLAHoldNotAllowed)
	reopened := decode[gen.Ticket](t, te.requester.reopen(tk.Key), http.StatusOK)
	if reopened.Sla.Hold != nil || te.clocks(t, tk.Id).ResolutionRunningSince == nil {
		t.Errorf("reopened: hold %+v", reopened.Sla.Hold)
	}

	decode[gen.Ticket](t, te.agent.setStatus(tk.Key, gen.TicketStatusResolved, ""), http.StatusOK)
	if _, err := te.st.Pool().Exec(context.Background(), sqlCloseTicket, tk.Key); err != nil {
		t.Fatal(err)
	}
	expectProblem(t, te.requester.hold(tk.Key, ""), http.StatusConflict, apperr.CodeTicketClosed)
}

func TestSLAHoldScope(t *testing.T) {
	te := newTicketEnv(t)
	tk := te.requester.report(t, incident(te.projectA, "Printer offline"))
	expectProblem(t, te.otherRequester.hold(tk.Key, ""), http.StatusNotFound, apperr.CodeNotFound)
	expectProblem(t, te.otherAgent.hold(tk.Key, holdReason), http.StatusNotFound, apperr.CodeNotFound)
	decode[gen.Ticket](t, te.requester.hold(tk.Key, ""), http.StatusOK)
	expectProblem(t, te.otherRequester.resume(tk.Key), http.StatusNotFound, apperr.CodeNotFound)
}

// The other side hears about a hold, by email too, and the client reads the reason.
func TestSLAHoldNotifications(t *testing.T) {
	te := newTicketEnv(t)
	tk := te.requester.report(t, incident(te.projectA, "Printer offline"))
	decode[gen.Ticket](t, te.supervisor.do(http.MethodPut, "/tickets/"+tk.Key+"/assignee", gen.TicketAssigneeInput{AssigneeId: &te.agentID}), http.StatusOK)
	te.fanout(t)

	decode[gen.Ticket](t, te.agent.hold(tk.Key, holdReason), http.StatusOK)
	te.fanout(t)
	n := te.notificationFor(t, te.requesterID, tk.Id, string(notification.EventStatus))
	if n.kind == nil || *n.kind != string(notification.KindOnHold) || n.reason == nil || *n.reason != holdReason {
		t.Fatalf("requester hears %+v", n)
	}
	te.age(t, notification.GroupWindow)
	te.sendEmails(t)
	mails := mailsTo(te.mailer.Messages(), te.users[auth.RoleRequester])
	if len(mails) != 1 || !strings.Contains(mails[0].Subject, "SLA on hold") || strings.Contains(mails[0].Text, "Status:") ||
		!strings.Contains(mails[0].Text, "put the ticket's SLA on hold: no SLA time is counted until someone resumes it. Reason: "+holdReason) {
		t.Fatalf("email = %+v", mails)
	}

	decode[gen.Ticket](t, te.requester.resume(tk.Key), http.StatusOK)
	te.fanout(t)
	if n := te.notificationFor(t, te.agentID, tk.Id, string(notification.EventStatus)); n.kind == nil || *n.kind != string(notification.KindResumed) {
		t.Errorf("assignee hears %+v", n)
	}

	// A hold that ends because the ticket is resolved is told by the status change alone.
	decode[gen.Ticket](t, te.requester.hold(tk.Key, ""), http.StatusOK)
	te.fanout(t)
	before := len(te.notices(t, tk.Id))
	decode[gen.Ticket](t, te.agent.setStatus(tk.Key, gen.TicketStatusResolved, ""), http.StatusOK)
	te.fanout(t)
	if after := te.notices(t, tk.Id); len(after) != before+1 || after[len(after)-1].event != notification.EventResolved {
		t.Errorf("after resolving: %v", after[before:])
	}
}
