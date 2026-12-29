package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/auth"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/httpapi/gen"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/notification"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testdb"
)

// The client can end a ticket at every step (owner, 29 Dec), whatever its Definition of Done asks.
func TestClientClosesAtEveryStep(t *testing.T) {
	te := newTicketEnv(t)
	testdb.SetProjectDoD(t, te.st, te.projectA, uatDoD())
	assign := func(key string) {
		decode[gen.Ticket](t, te.supervisor.do(http.MethodPut, "/tickets/"+key+"/assignee", gen.TicketAssigneeInput{AssigneeId: &te.agentID}), http.StatusOK)
	}
	steps := []struct {
		from  gen.TicketStatus
		reach func(key string)
	}{
		{gen.TicketStatusNew, func(string) {}},
		{gen.TicketStatusAssigned, assign},
		{gen.TicketStatusInProgress, func(key string) { te.move(t, key, gen.TicketStatusInProgress) }},
		{gen.TicketStatusWaitingOnClient, func(key string) { te.move(t, key, gen.TicketStatusWaitingOnClient) }},
		{gen.TicketStatusInUat, func(key string) { te.toUAT(t, key) }},
		{gen.TicketStatusResolved, func(key string) {
			decode[gen.Ticket](t, te.agent.setStatus(key, gen.TicketStatusResolved, skipReason), http.StatusOK)
		}},
	}
	for _, step := range steps {
		t.Run(string(step.from), func(t *testing.T) {
			tk := te.requester.report(t, incident(te.projectA, "Printer offline"))
			step.reach(tk.Key)
			before := te.requester.ticket(t, tk.Key)
			if before.Status != step.from || !before.CanClose {
				t.Fatalf("before = %s, can close %v", before.Status, before.CanClose)
			}
			if te.agent.ticket(t, tk.Key).CanClose {
				t.Error("staff are offered closing")
			}
			expectProblem(t, te.agent.close(tk.Key), http.StatusForbidden, apperr.CodeForbidden)

			closed := decode[gen.Ticket](t, te.requester.close(tk.Key), http.StatusOK)
			if closed.Status != gen.TicketStatusClosed || closed.ClosedAt == nil || closed.ResolvedAt == nil ||
				closed.CanClose || closed.Uat != nil || closed.Reopen != nil {
				t.Fatalf("closed = %+v", closed)
			}
			if before.ResolvedAt != nil && !before.ResolvedAt.Equal(*closed.ResolvedAt) {
				t.Errorf("closing moved the resolve time from %v to %v", before.ResolvedAt, closed.ResolvedAt)
			}
			if c := te.clocks(t, tk.Id); c.ResolutionMetAt == nil || !c.ResolutionMetAt.Equal(*closed.ResolvedAt) ||
				c.ResolutionRunningSince != nil || c.FirstResponseRunningSince != nil {
				t.Errorf("clocks: met %v, running %v and %v", c.ResolutionMetAt, c.ResolutionRunningSince, c.FirstResponseRunningSince)
			}
			if n := te.count(t, sqlDoDItems, tk.Key); n != 0 {
				t.Errorf("closing ticked %d Definition of Done items", n)
			}
			for name, log := range map[string][]gen.TicketActivity{"staff": te.agent.activity(t, tk.Key), "client": te.requester.activity(t, tk.Key)} {
				last := log[len(log)-1]
				if last.Cause == nil || *last.Cause != gen.TicketStatusCauseClosedByClient || last.From == nil || *last.From != string(step.from) {
					t.Errorf("%s log ends with %+v", name, last)
				}
			}
		})
	}
}

// Closed is final for both sides.
func TestClosedTicketIsFinal(t *testing.T) {
	te := newTicketEnv(t)
	colleague, colleagueID := te.addColleague(t)
	tk := te.requester.report(t, incident(te.projectA, "Printer offline"))
	decode[gen.Ticket](t, te.requester.hold(tk.Key, ""), http.StatusOK)

	// A colleague who neither reported nor follows it may close it, as they may answer a test.
	closed := decode[gen.Ticket](t, colleague.close(tk.Key), http.StatusOK)
	if closed.Sla.Hold != nil {
		t.Errorf("closed but still on hold: %+v", closed.Sla.Hold)
	}
	if got := te.agent.ticket(t, tk.Key).AllowedStatuses; len(got) != 0 {
		t.Errorf("staff may still move it to %v", got)
	}
	path := "/tickets/" + tk.Key
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"close again":   te.requester.close(tk.Key),
		"reopen":        te.requester.reopen(tk.Key),
		"client reply":  te.requester.message(tk.Key, gen.MessageVisibilityPublic, "It's back"),
		"add colleague": te.requester.do(http.MethodPost, path+"/watchers", gen.WatcherInput{UserId: colleagueID}),
		"hold":          te.requester.hold(tk.Key, ""),
		"staff reply":   te.agent.message(tk.Key, gen.MessageVisibilityPublic, "Hello"),
		"staff note":    te.agent.message(tk.Key, gen.MessageVisibilityInternal, "Hm"),
		"staff move":    te.agent.setStatus(tk.Key, gen.TicketStatusInProgress, ""),
		"assign":        te.supervisor.do(http.MethodPut, path+"/assignee", gen.TicketAssigneeInput{AssigneeId: &te.agentID}),
		"priority":      te.supervisor.do(http.MethodPut, path+"/priority", gen.TicketPriorityInput{Priority: gen.PriorityP0, Reason: "x"}),
	} {
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), apperr.CodeTicketClosed) {
			t.Errorf("%s: %d %s, want %s", name, rec.Code, rec.Body, apperr.CodeTicketClosed)
		}
	}
}

// Closing tells the team and the client's other people who did it, and drops the open test.
func TestCloseNotifications(t *testing.T) {
	te := newTicketEnv(t)
	testdb.SetProjectDoD(t, te.st, te.projectA, uatDoD())
	colleague, colleagueID := te.addColleague(t)
	supervisorID := userID(t, te.env, auth.RoleSupervisor)
	tk := te.requester.report(t, incident(te.projectA, "Archive search is slow"))
	decode[gen.Ticket](t, te.supervisor.do(http.MethodPut, "/tickets/"+tk.Key+"/assignee", gen.TicketAssigneeInput{AssigneeId: &te.agentID}), http.StatusOK)
	te.toUAT(t, tk.Key)
	te.fanout(t)
	te.age(t, notification.GroupWindow)
	te.sendEmails(t)
	sent := len(te.mailer.Messages())

	decode[gen.Ticket](t, colleague.close(tk.Key), http.StatusOK)
	if tests := te.requester.uatRequests(t); len(tests) != 0 {
		t.Errorf("tests waiting after the close = %+v", tests)
	}
	te.fanout(t)
	for user, event := range map[string]notification.Event{"agent": notification.EventStatus, "requester": notification.EventResolved} {
		id := te.agentID
		if user == "requester" {
			id = te.requesterID
		}
		if n := te.notificationFor(t, id, tk.Id, string(event)); n.kind == nil || *n.kind != string(notification.KindClosed) || n.reopenUntil != nil {
			t.Errorf("%s = %+v", user, n)
		}
	}
	for _, n := range te.notices(t, tk.Id) {
		if n.user == colleagueID || (n.user == supervisorID && n.event == notification.EventDoD) {
			t.Errorf("unexpected notification %+v", n)
		}
	}

	te.age(t, notification.GroupWindow)
	te.sendEmails(t)
	mails := te.mailer.Messages()[sent:]
	for address, want := range map[string]string{
		te.users[auth.RoleAgent]:     "[" + tk.Key + "] Closed by the client: ",
		te.users[auth.RoleRequester]: "[" + tk.Key + "] Closed: ",
	} {
		got := mailsTo(mails, address)
		if len(got) != 1 || !strings.HasPrefix(got[0].Subject, want) || !strings.Contains(got[0].Text, "Dian Pratama closed this ticket. It can't be reopened.") {
			t.Errorf("%s got %v, want %q", address, subjects(got), want)
		}
	}

	// Nobody is on this one: the supervisors hear it.
	open := te.requester.report(t, incident(te.projectA, "Letterhead"))
	decode[gen.Ticket](t, te.requester.close(open.Key), http.StatusOK)
	te.fanout(t)
	if !slices.ContainsFunc(te.notices(t, open.Id), func(n notice) bool {
		return n.user == supervisorID && n.event == notification.EventStatus
	}) {
		t.Error("no supervisor heard that an unassigned ticket was closed")
	}
}
