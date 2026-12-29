package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/httpapi/gen"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testdb"
)

const (
	secretNote     = "Their admin password was weak."
	priorityReason = "Client is behind on payment"
)

func activityActions(list []gen.TicketActivity) []string {
	out := make([]string, len(list))
	for i, a := range list {
		out[i] = string(a.Action)
	}
	return out
}

// Every action on a ticket is in its log (owner, 29 Dec): one line per audit entry for staff, so
// none can be left out unnoticed, and the client's own version for requesters.
func TestActivityLogHoldsEveryAction(t *testing.T) {
	ce := newCodeEnv(t)
	te := ce.ticketEnv
	te.aroundTheClock(t, te.projectA)
	testdb.SetProjectDoD(t, te.st, te.projectA, uatDoD())
	_, colleague := te.addColleague(t)

	in := incident(te.projectA, "Whole office offline")
	always, file := gen.SlaCalendarAlways, te.requester.attach(t, "screen.png")
	in.SlaCalendar, in.AttachmentIds = &always, &[]uuid.UUID{file.Id}
	tk := te.requester.report(t, in)
	path := "/tickets/" + tk.Key
	ok := func(rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code >= http.StatusBadRequest {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}

	ok(te.supervisor.do(http.MethodPut, path+"/assignee", gen.TicketAssigneeInput{AssigneeId: &te.agentID}))
	ok(te.agent.do(http.MethodPut, path+"/priority", gen.TicketPriorityInput{Priority: gen.PriorityP0, Reason: priorityReason}))
	te.scanAt(t, tk.CreatedAt.Add(50*time.Minute)) // first response breached, resolution at risk
	ok(te.agent.message(tk.Key, gen.MessageVisibilityInternal, secretNote))
	ok(te.agent.message(tk.Key, gen.MessageVisibilityPublic, "Looking now"))
	ok(te.requester.do(http.MethodPost, path+"/watchers", gen.WatcherInput{UserId: colleague}))
	ok(te.requester.do(http.MethodDelete, path+"/watchers/"+colleague.String(), nil))
	ok(te.requester.hold(tk.Key, ""))
	ok(te.agent.resume(tk.Key))
	ok(te.agent.hold(tk.Key, holdReason))
	own := uatDoD()
	own.RequesterConfirms = true
	ok(te.supervisor.setDod(tk.Key, &own, "Contract asks for it"))
	ce.send(t, "push", pushJSON("main", commitJSON(sha(1), "refs "+tk.Key, agentEmail, "2026-11-16T08:40:00+07:00")))
	ok(te.agent.setStatus(tk.Key, gen.TicketStatusInProgress, ""))
	ok(te.agent.setStatus(tk.Key, gen.TicketStatusInUat, ""))
	ok(te.requester.answer(tk.Key, gen.UatAnswerApprove, "")) // ticks the items, ends the hold, resolves
	ok(te.requester.reopen(tk.Key))                           // clears the items
	ok(te.agent.setStatus(tk.Key, gen.TicketStatusResolved, "Agreed by phone"))

	log := te.agent.activity(t, tk.Key)
	if audit := te.auditActions(t, tk.Id); len(audit) != len(log) {
		t.Errorf("%d audit entries but %d lines in the log:\n%v\n%v", len(audit), len(log), audit, activityActions(log))
	}
	for _, want := range []gen.TicketActivityAction{
		gen.TicketActivityActionCreated, gen.TicketActivityActionStatusChanged, gen.TicketActivityActionAssigneeChanged,
		gen.TicketActivityActionPriorityChanged, gen.TicketActivityActionReplyAdded, gen.TicketActivityActionNoteAdded,
		gen.TicketActivityActionFirstResponded, gen.TicketActivityActionSlaAtRisk, gen.TicketActivityActionSlaBreached,
		gen.TicketActivityActionDodChanged, gen.TicketActivityActionCodeLinked, gen.TicketActivityActionFollowerAdded,
		gen.TicketActivityActionFollowerRemoved, gen.TicketActivityActionDodItemsDone, gen.TicketActivityActionDodItemsCleared,
		gen.TicketActivityActionSlaHeld, gen.TicketActivityActionSlaResumed, gen.TicketActivityActionSlaHoldEnded,
	} {
		if !slices.Contains(activityActions(log), string(want)) {
			t.Errorf("the staff log has no %s", want)
		}
	}
	if c := log[0]; c.SlaCalendar == nil || *c.SlaCalendar != gen.SlaCalendarAlways || c.FileCount != 1 {
		t.Errorf("created = %+v", c)
	}

	client := te.requester.activity(t, tk.Key)
	for _, a := range client {
		switch a.Action {
		case gen.TicketActivityActionNoteAdded, gen.TicketActivityActionSlaAtRisk, gen.TicketActivityActionSlaBreached,
			gen.TicketActivityActionDodChanged, gen.TicketActivityActionDodItemsDone, gen.TicketActivityActionDodItemsCleared,
			gen.TicketActivityActionCodeLinked:
			t.Errorf("the client reads %s", a.Action)
		case gen.TicketActivityActionFollowerAdded:
			if a.To == nil || *a.To != "Dian Pratama" {
				t.Errorf("follower added = %+v", a)
			}
		case gen.TicketActivityActionFollowerRemoved:
			if a.From == nil || *a.From != "Dian Pratama" {
				t.Errorf("follower removed = %+v", a)
			}
		}
		if (a.Reason != nil && *a.Reason != "") && (a.Action != gen.TicketActivityActionSlaHeld || *a.Reason != holdReason) {
			t.Errorf("the client reads a staff reason on %s: %q", a.Action, *a.Reason)
		}
		if a.Cause != nil && *a.Cause == gen.TicketStatusCauseDodSkipped {
			t.Error("the client reads that the Definition of Done was skipped")
		}
	}
	raw, err := json.Marshal(client)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{secretNote, priorityReason, "Agreed by phone", "Contract asks for it", sha(1)[:7]} {
		if strings.Contains(string(raw), private) {
			t.Errorf("the client's log holds %q", private)
		}
	}
	if got := activityActions(client); !slices.Contains(got, "sla_held") || !slices.Contains(got, "sla_hold_ended") || got[0] != "created" {
		t.Errorf("client log = %v", got)
	}

	// The names of followers aren't in the audit log itself.
	if n := te.count(t, `SELECT count(*) FROM audit_log WHERE target_id = $1 AND data::text LIKE '%Dian%'`, tk.Id); n != 0 {
		t.Errorf("%d audit entries hold a client's name", n)
	}
}
