package httpapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/auth"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/httpapi/gen"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/notification"
)

func (s session) setLanguage(t *testing.T, l gen.Language) gen.Me {
	t.Helper()
	return decode[gen.Me](t, s.do(http.MethodPut, "/me/language", gen.SetMyLanguageJSONRequestBody{Language: l}), http.StatusOK)
}

// defaultLanguage changes the organization's default in Settings › General.
func (e *env) defaultLanguage(t *testing.T, l gen.Language) {
	t.Helper()
	admin := e.as(auth.RoleAdmin)
	org := decode[gen.Organization](t, admin.do(http.MethodGet, "/organization", nil), http.StatusOK)
	decode[gen.Organization](t, admin.do(http.MethodPut, "/organization", gen.OrganizationInput{
		Name: org.Name, TicketPrefix: org.TicketPrefix, Timezone: org.Timezone, DefaultLanguage: l,
	}), http.StatusOK)
}

// People follow the organization's default until they pick a language, then keep theirs.
func TestLanguage(t *testing.T) {
	e := newEnv(t)
	agent := e.as(auth.RoleAgent)
	if me := agent.me(t); me.Language != gen.LanguageEn {
		t.Fatalf("language = %q, want the test organization's English", me.Language)
	}
	e.defaultLanguage(t, gen.LanguageId)
	if me := agent.me(t); me.Language != gen.LanguageId {
		t.Errorf("after the default changed = %q", me.Language)
	}
	if got := e.install(t).DefaultLanguage; got != gen.LanguageId {
		t.Errorf("sign-in page language = %q", got)
	}
	if me := agent.setLanguage(t, gen.LanguageEn); me.Language != gen.LanguageEn {
		t.Errorf("after choosing English = %q", me.Language)
	}
	if me := e.as(auth.RoleRequester).me(t); me.Language != gen.LanguageId {
		t.Errorf("someone else's language = %q, want the default", me.Language)
	}
	expectProblem(t, agent.do(http.MethodPut, "/me/language", map[string]string{"language": "fr"}), http.StatusBadRequest, apperr.CodeInvalidRequest)
	if rec := e.do(request{method: http.MethodPut, path: apiBase + "/me/language", body: gen.SetMyLanguageJSONRequestBody{Language: gen.LanguageEn}}); rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out: %d", rec.Code)
	}
}

// Every email is in its reader's language: their own choice, else the organization's default.
func TestEmailsFollowTheReadersLanguage(t *testing.T) {
	te := newTicketEnv(t)
	te.defaultLanguage(t, gen.LanguageId)
	te.agent.setLanguage(t, gen.LanguageEn)
	tk := te.requester.report(t, incident(te.projectA, "Printer"))
	decode[gen.Ticket](t, te.supervisor.do(http.MethodPut, "/tickets/"+tk.Key+"/assignee", gen.TicketAssigneeInput{AssigneeId: &te.agentID}), http.StatusOK)
	te.fanout(t)
	te.age(t, notification.GroupWindow)
	te.sendEmails(t)
	decode[gen.TicketMessage](t, te.agent.message(tk.Key, gen.MessageVisibilityPublic, "Sudah kami perbaiki."), http.StatusCreated)
	te.fanout(t)
	te.age(t, notification.GroupWindow)
	te.sendEmails(t)

	msgs := te.mailer.Messages()
	toAgent, toRequester := mailsTo(msgs, te.users[auth.RoleAgent]), mailsTo(msgs, te.users[auth.RoleRequester])
	if len(toAgent) != 1 || toAgent[0].Subject != "["+tk.Key+"] Assigned to you: Printer" || !strings.Contains(toAgent[0].Text, "P2 Standard") {
		t.Errorf("the agent's email = %+v", toAgent)
	}
	if len(toRequester) == 0 {
		t.Fatal("no email to the requester")
	}
	reply := toRequester[len(toRequester)-1]
	if reply.Subject != "["+tk.Key+"] Balasan baru: Printer" || !strings.Contains(reply.Text, "P2 Standar") ||
		!strings.Contains(reply.Text, "Anda menerima email ini sebagai pelapor "+tk.Key) || !strings.Contains(reply.HTML, `<html lang="id">`) {
		t.Errorf("the requester's email = %q\n%s", reply.Subject, reply.Text)
	}
}

// Invitations go to people without an account yet, so they use the organization's default.
func TestInviteUsesTheDefaultLanguage(t *testing.T) {
	e := newEnv(t)
	admin := e.as(auth.RoleAdmin)
	admin.setLanguage(t, gen.LanguageEn)
	e.defaultLanguage(t, gen.LanguageId)
	const addr = "baru@vendor.test"
	if rec := admin.do(http.MethodPost, "/members", gen.MemberInvite{Email: addr, Name: "Baru", Role: gen.StaffRoleAgent}); rec.Code != http.StatusCreated {
		t.Fatalf("invite: %d %s", rec.Code, rec.Body)
	}
	e.inviteToken(t, addr)
	msgs := mailsTo(e.mailer.Messages(), addr)
	if len(msgs) != 1 || !strings.HasPrefix(msgs[0].Subject, "Undangan ke helpdesk") || !strings.Contains(msgs[0].Text, "berlaku selama 7 hari") {
		t.Fatalf("invite email = %+v", msgs)
	}
}
