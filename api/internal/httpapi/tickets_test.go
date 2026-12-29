package httpapi_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/auth"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/httpapi/gen"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testdb"
)

const (
	otherClient         = "BPKAD Kota Batam"
	otherRequesterEmail = "requester2@example.test"
	otherAgentEmail     = "agent2@example.test"
)

// pngBytes starts like a PNG, which is all the content check looks at.
var pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01")

// ticketEnv has two clients: A (the requester's, worked by the agent) and B (another
// requester's, worked by nobody), plus an agent assigned to no client. A has two projects,
// e-Office (its default) and Email; B has one.
type ticketEnv struct {
	*env
	admin, supervisor, agent, requester session
	otherAgent, otherRequester          session
	clientA, clientB                    uuid.UUID
	projectA, projectA2, projectB       uuid.UUID
	agentID, requesterID, otherReqID    uuid.UUID
}

func newTicketEnv(t *testing.T) *ticketEnv {
	t.Helper()
	ctx := context.Background()
	e := newEnv(t)
	te := &ticketEnv{env: e}
	a, err := e.st.Q().GetClientByName(ctx, db.GetClientByNameParams{OrganizationID: e.org, Name: requesterClient})
	if err != nil {
		t.Fatal(err)
	}
	te.clientA = a.ID
	if te.clientB, err = e.st.Q().UpsertClient(ctx, db.UpsertClientParams{OrganizationID: e.org, Name: otherClient}); err != nil {
		t.Fatal(err)
	}
	te.projectA = testdb.Project(t, e.st, te.clientA, "e-Office", true)
	te.projectA2 = testdb.Project(t, e.st, te.clientA, "Email", false)
	te.projectB = testdb.Project(t, e.st, te.clientB, "Network & infra support", true)
	for _, u := range []auth.NewUser{
		{Email: otherAgentEmail, Name: "Unlinked Agent", Password: password, Role: auth.RoleAgent, OrganizationID: e.org},
		{Email: otherRequesterEmail, Name: "Sri Lestari", Password: password, Role: auth.RoleRequester, ClientName: otherClient, OrganizationID: e.org},
	} {
		if _, err := e.auth.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	te.admin, te.supervisor = e.as(auth.RoleAdmin), e.as(auth.RoleSupervisor)
	te.agent, te.requester = e.as(auth.RoleAgent), e.as(auth.RoleRequester)
	te.otherAgent = session{e: e, cookie: sessionCookie(t, e.login(otherAgentEmail, password))}
	te.otherRequester = session{e: e, cookie: sessionCookie(t, e.login(otherRequesterEmail, password))}
	te.agentID, te.requesterID = userID(t, e, auth.RoleAgent), userID(t, e, auth.RoleRequester)
	other, err := e.st.Q().GetUserByEmail(ctx, otherRequesterEmail)
	if err != nil {
		t.Fatal(err)
	}
	te.otherReqID = other.ID
	rec := te.admin.do(http.MethodPut, "/clients/"+te.clientA.String()+"/agents", gen.ClientAgentsInput{UserIds: []uuid.UUID{te.agentID}})
	decode[gen.Client](t, rec, http.StatusOK)
	return te
}

// incident is a P2 incident about one of the client's projects ("Which system?").
func incident(project uuid.UUID, subject string) gen.TicketInput {
	return gen.TicketInput{
		Type: gen.TicketTypeIncident, Priority: gen.PriorityP2, Subject: subject, Description: "It broke.", ProjectId: &project,
	}
}

// report opens a ticket from the portal.
func (s session) report(t *testing.T, in gen.TicketInput) gen.Ticket {
	t.Helper()
	return decode[gen.Ticket](t, s.do(http.MethodPost, "/tickets", in), http.StatusCreated)
}

// logFor opens a ticket as staff for a requester of the client.
func (s session) logFor(t *testing.T, client, requester uuid.UUID, in gen.TicketInput) gen.Ticket {
	t.Helper()
	phone := gen.TicketChannelPhone
	in.ClientId, in.RequesterId, in.Channel = &client, &requester, &phone
	return s.report(t, in)
}

func (s session) uploadFile(name string, content []byte) *httptest.ResponseRecorder {
	s.e.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", name)
	if err != nil {
		s.e.t.Fatal(err)
	}
	_, _ = fw.Write(content)
	_ = w.Close()
	req := httptest.NewRequest(http.MethodPost, apiBase+"/attachments", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.AddCookie(s.cookie)
	rec := httptest.NewRecorder()
	s.e.handler.ServeHTTP(rec, req)
	return rec
}

func (s session) attach(t *testing.T, name string) gen.Attachment {
	t.Helper()
	return decode[gen.Attachment](t, s.uploadFile(name, pngBytes), http.StatusCreated)
}

func (s session) message(key string, vis gen.MessageVisibility, body string, files ...uuid.UUID) *httptest.ResponseRecorder {
	in := gen.TicketMessageInput{Visibility: vis, Body: body}
	if len(files) > 0 {
		in.AttachmentIds = &files
	}
	return s.do(http.MethodPost, "/tickets/"+key+"/messages", in)
}

func (s session) messages(t *testing.T, key string) []gen.TicketMessage {
	t.Helper()
	return decode[[]gen.TicketMessage](t, s.do(http.MethodGet, "/tickets/"+key+"/messages", nil), http.StatusOK)
}

func (s session) ticket(t *testing.T, key string) gen.Ticket {
	t.Helper()
	return decode[gen.Ticket](t, s.do(http.MethodGet, "/tickets/"+key, nil), http.StatusOK)
}

func (s session) keys(t *testing.T, query string) []string {
	t.Helper()
	list := decode[[]gen.TicketSummary](t, s.do(http.MethodGet, "/tickets"+query, nil), http.StatusOK)
	out := make([]string, len(list))
	for i, tk := range list {
		out[i] = tk.Key
	}
	return out
}

// auditActions lists the actions recorded against a ticket, oldest first.
func (e *env) auditActions(t *testing.T, ticketID uuid.UUID) []string {
	t.Helper()
	rows, err := e.st.Pool().Query(context.Background(),
		`SELECT action FROM audit_log WHERE target_type = 'ticket' AND target_id = $1 ORDER BY at, id`, ticketID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		_ = rows.Scan(&a)
		out = append(out, a)
	}
	return out
}

// scopedOps are the operations that act on one ticket or file, with the status each outsider
// gets. 404 hides the ticket; 403 means the role may never do this.
var scopedOps = map[string]struct{ otherRequester, otherAgent int }{
	"getTicket":                   {http.StatusNotFound, http.StatusNotFound},
	"listTicketMessages":          {http.StatusNotFound, http.StatusNotFound},
	"createTicketMessage":         {http.StatusNotFound, http.StatusNotFound},
	"setTicketStatus":             {http.StatusForbidden, http.StatusNotFound},
	"setTicketAssignee":           {http.StatusForbidden, http.StatusNotFound},
	"setTicketPriority":           {http.StatusForbidden, http.StatusNotFound},
	"setTicketDod":                {http.StatusForbidden, http.StatusNotFound},
	"answerTicketUat":             {http.StatusNotFound, http.StatusForbidden},
	"reopenTicket":                {http.StatusNotFound, http.StatusForbidden},
	"closeTicket":                 {http.StatusNotFound, http.StatusForbidden},
	"holdTicketSla":               {http.StatusNotFound, http.StatusNotFound},
	"resumeTicketSla":             {http.StatusNotFound, http.StatusNotFound},
	"listTicketActivity":          {http.StatusNotFound, http.StatusNotFound},
	"getTicketCode":               {http.StatusForbidden, http.StatusNotFound},
	"downloadAttachment":          {http.StatusNotFound, http.StatusNotFound},
	"listTicketWatchers":          {http.StatusNotFound, http.StatusNotFound},
	"addTicketWatcher":            {http.StatusNotFound, http.StatusForbidden},
	"removeTicketWatcher":         {http.StatusNotFound, http.StatusForbidden},
	"listTicketWatcherCandidates": {http.StatusNotFound, http.StatusForbidden},
}

func TestTicketScope(t *testing.T) {
	te := newTicketEnv(t)
	file := te.requester.attach(t, "screen.png")
	in := incident(te.projectA, "Login fails")
	in.AttachmentIds = &[]uuid.UUID{file.Id}
	tk := te.requester.report(t, in)
	path := "/tickets/" + tk.Key

	calls := map[string]func(s session) *httptest.ResponseRecorder{
		"getTicket":          func(s session) *httptest.ResponseRecorder { return s.do(http.MethodGet, path, nil) },
		"listTicketMessages": func(s session) *httptest.ResponseRecorder { return s.do(http.MethodGet, path+"/messages", nil) },
		"createTicketMessage": func(s session) *httptest.ResponseRecorder {
			return s.message(tk.Key, gen.MessageVisibilityPublic, "hello")
		},
		"setTicketStatus": func(s session) *httptest.ResponseRecorder {
			return s.do(http.MethodPut, path+"/status", gen.TicketStatusInput{Status: gen.TicketStatusInProgress})
		},
		"setTicketAssignee": func(s session) *httptest.ResponseRecorder {
			return s.do(http.MethodPut, path+"/assignee", gen.TicketAssigneeInput{AssigneeId: nil})
		},
		"setTicketPriority": func(s session) *httptest.ResponseRecorder {
			return s.do(http.MethodPut, path+"/priority", gen.TicketPriorityInput{Priority: gen.PriorityP0, Reason: "x"})
		},
		"setTicketDod": func(s session) *httptest.ResponseRecorder {
			return s.do(http.MethodPut, path+"/dod", gen.TicketDodInput{})
		},
		"answerTicketUat": func(s session) *httptest.ResponseRecorder {
			return s.do(http.MethodPost, path+"/uat", gen.UatAnswerInput{Answer: gen.UatAnswerApprove})
		},
		"holdTicketSla":      func(s session) *httptest.ResponseRecorder { return s.hold(tk.Key, "") },
		"resumeTicketSla":    func(s session) *httptest.ResponseRecorder { return s.resume(tk.Key) },
		"reopenTicket":       func(s session) *httptest.ResponseRecorder { return s.do(http.MethodPost, path+"/reopen", nil) },
		"closeTicket":        func(s session) *httptest.ResponseRecorder { return s.close(tk.Key) },
		"listTicketActivity": func(s session) *httptest.ResponseRecorder { return s.do(http.MethodGet, path+"/activity", nil) },
		"getTicketCode":      func(s session) *httptest.ResponseRecorder { return s.do(http.MethodGet, path+"/code", nil) },
		"downloadAttachment": func(s session) *httptest.ResponseRecorder {
			return s.do(http.MethodGet, "/attachments/"+file.Id.String(), nil)
		},
		"listTicketWatchers": func(s session) *httptest.ResponseRecorder { return s.do(http.MethodGet, path+"/watchers", nil) },
		"addTicketWatcher": func(s session) *httptest.ResponseRecorder {
			return s.do(http.MethodPost, path+"/watchers", gen.WatcherInput{UserId: te.otherReqID})
		},
		"removeTicketWatcher": func(s session) *httptest.ResponseRecorder {
			return s.do(http.MethodDelete, path+"/watchers/"+te.otherReqID.String(), nil)
		},
		"listTicketWatcherCandidates": func(s session) *httptest.ResponseRecorder {
			return s.do(http.MethodGet, path+"/watcher-candidates", nil)
		},
	}

	// Every operation on one ticket or file must be in the matrix.
	spec, err := gen.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	for p, item := range spec.Paths.Map() {
		if !strings.Contains(p, "{ticketKey}") && !strings.Contains(p, "{attachmentId}") {
			continue
		}
		for _, op := range item.Operations() {
			id := strings.ToLower(op.OperationID[:1]) + op.OperationID[1:]
			if _, ok := scopedOps[id]; !ok {
				t.Errorf("%s is not in the scope matrix", id)
			}
		}
	}

	// Working in another organization, even an administrator reaches none of it: a ticket key is
	// answered with the organization to switch to, everything else is refused or not found.
	elsewhere := te.admin.in(te.secondOrganization(t, "PT Mitra Data", "MD"))
	for op, want := range scopedOps {
		if rec := calls[op](te.otherRequester); rec.Code != want.otherRequester {
			t.Errorf("%s as requester of another client: %d, want %d", op, rec.Code, want.otherRequester)
		}
		if rec := calls[op](te.otherAgent); rec.Code != want.otherAgent {
			t.Errorf("%s as unassigned agent: %d, want %d", op, rec.Code, want.otherAgent)
		}
		if rec := calls[op](elsewhere); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound && rec.Code != http.StatusConflict {
			t.Errorf("%s from another organization: %d %s", op, rec.Code, rec.Body)
		}
	}
	for name, s := range map[string]session{"other requester": te.otherRequester, "other agent": te.otherAgent} {
		if slices.Contains(s.keys(t, ""), tk.Key) {
			t.Errorf("%s sees %s in the list", name, tk.Key)
		}
	}
	for _, s := range []session{te.agent, te.supervisor, te.admin, te.requester} {
		if !slices.Contains(s.keys(t, ""), tk.Key) {
			t.Errorf("an allowed user doesn't see %s", tk.Key)
		}
	}

	clientA := "/clients/" + te.clientA.String()
	for _, p := range []string{"/intake?clientId=" + te.clientA.String(), clientA + "/requesters", clientA + "/assignees"} {
		if rec := te.otherAgent.do(http.MethodGet, p, nil); rec.Code != http.StatusNotFound {
			t.Errorf("unassigned agent GET %s: %d", p, rec.Code)
		}
	}
	for _, p := range []string{clientA + "/requesters", clientA + "/assignees"} {
		if rec := te.requester.do(http.MethodGet, p, nil); rec.Code != http.StatusForbidden {
			t.Errorf("requester GET %s: %d", p, rec.Code)
		}
	}
	rec := te.otherAgent.do(http.MethodPost, "/tickets", func() gen.TicketInput {
		in := incident(te.projectA, "Not mine")
		phone := gen.TicketChannelPhone
		in.ClientId, in.RequesterId, in.Channel = &te.clientA, &te.requesterID, &phone
		return in
	}())
	expectProblem(t, rec, http.StatusBadRequest, "client_not_found")

	// Unlinking the agent takes the client's other tickets away at once; a ticket assigned to them
	// stays theirs to work and release (owner, 17 Nov).
	mine := te.requester.report(t, incident(te.projectA, "Printer offline"))
	minePath := "/tickets/" + mine.Key
	decode[gen.Ticket](t, te.admin.do(http.MethodPut, minePath+"/assignee", gen.TicketAssigneeInput{AssigneeId: &te.agentID}), http.StatusOK)
	decode[gen.Client](t, te.admin.do(http.MethodPut, clientA+"/agents", gen.ClientAgentsInput{UserIds: []uuid.UUID{}}), http.StatusOK)
	if rec := te.agent.do(http.MethodGet, path, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unlinked agent, ticket not theirs: %d", rec.Code)
	}
	if keys := te.agent.keys(t, ""); !slices.Equal(keys, []string{mine.Key}) {
		t.Errorf("unlinked agent lists %v", keys)
	}
	decode[gen.TicketMessage](t, te.agent.message(mine.Key, gen.MessageVisibilityPublic, "Still on it"), http.StatusCreated)
	if rec := te.agent.do(http.MethodGet, clientA+"/assignees", nil); rec.Code != http.StatusOK {
		t.Errorf("unlinked assignee GET assignees: %d", rec.Code)
	}
	for _, p := range []string{"/intake?clientId=" + te.clientA.String(), clientA + "/requesters"} {
		if rec := te.agent.do(http.MethodGet, p, nil); rec.Code != http.StatusNotFound {
			t.Errorf("unlinked agent GET %s: %d", p, rec.Code)
		}
	}
	decode[gen.Ticket](t, te.agent.assign(mine.Key, nil), http.StatusOK)
	if rec := te.agent.do(http.MethodGet, minePath, nil); rec.Code != http.StatusNotFound {
		t.Errorf("after releasing it: %d", rec.Code)
	}
}

func TestInternalNotesNeverReachRequesters(t *testing.T) {
	te := newTicketEnv(t)
	tk := te.requester.report(t, incident(te.projectA, "Printer jam"))
	before := te.requester.ticket(t, tk.Key)
	listBefore := te.requester.keys(t, "")

	note := te.agent.attach(t, "plan.png")
	rec := te.agent.message(tk.Key, gen.MessageVisibilityInternal, "Rollback plan: restore yesterday's image.", note.Id)
	decode[gen.TicketMessage](t, rec, http.StatusCreated)

	for _, m := range te.requester.messages(t, tk.Key) {
		if m.Visibility == gen.MessageVisibilityInternal || strings.Contains(m.Body, "Rollback") {
			t.Fatalf("requester sees internal note %+v", m)
		}
	}
	if got := len(te.agent.messages(t, tk.Key)); got != 1 {
		t.Fatalf("agent sees %d messages", got)
	}
	if rec := te.requester.do(http.MethodGet, "/attachments/"+note.Id.String(), nil); rec.Code != http.StatusNotFound {
		t.Fatalf("requester downloads a note's file: %d", rec.Code)
	}
	if rec := te.agent.do(http.MethodGet, "/attachments/"+note.Id.String(), nil); rec.Code != http.StatusOK {
		t.Fatalf("agent download: %d", rec.Code)
	}
	after := te.requester.ticket(t, tk.Key)
	if !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("internal note moved updatedAt from %v to %v", before.UpdatedAt, after.UpdatedAt)
	}
	if !slices.Equal(listBefore, te.requester.keys(t, "")) {
		t.Fatal("the requester's list changed")
	}
	if rec := te.requester.message(tk.Key, gen.MessageVisibilityInternal, "sneaky"); rec.Code != http.StatusForbidden {
		t.Fatalf("requester posting internal: %d", rec.Code)
	}
}

func TestCreateTickets(t *testing.T) {
	ctx := context.Background()
	te := newTicketEnv(t)

	file := te.requester.attach(t, "error.png")
	in := incident(te.projectA, "e-Office login fails")
	in.AttachmentIds = &[]uuid.UUID{file.Id}
	// Staff-only fields are ignored for requesters.
	in.ClientId, in.RequesterId = &te.clientB, &te.otherReqID
	tk := te.requester.report(t, in)
	if !strings.HasPrefix(tk.Key, "HD-") || tk.Status != gen.TicketStatusNew || tk.Channel != gen.TicketChannelPortal ||
		tk.Client.Id != te.clientA || tk.Requester.Id != te.requesterID || tk.LoggedByStaff {
		t.Fatalf("portal ticket = %+v", tk)
	}
	if len(tk.Attachments) != 1 || tk.Attachments[0].Id != file.Id {
		t.Fatalf("attachments = %+v", tk.Attachments)
	}
	// testdb.Project targets: 1 h first response, 4 h resolve and deliver, on business hours.
	wantSla := gen.TicketSla{
		Priority: gen.PriorityP2, FirstResponse: gen.Duration{Value: 1, Unit: gen.DurationUnitH},
		Resolution: gen.Duration{Value: 4, Unit: gen.DurationUnitH}, Calendar: gen.SlaCalendarBusinessHours,
		PauseOnWaitingClient: true, PauseOnUat: true,
	}
	if tk.Project.Id != te.projectA || len(tk.SlaTargets) != len(sla.Priorities) || !reflect.DeepEqual(targetsOnly(tk.Sla), wantSla) {
		t.Fatalf("project %+v, sla %+v", tk.Project, tk.Sla)
	}
	if c := tk.Sla.ResolutionClock; c == nil || c.Phase != gen.SlaPhaseRunning || c.BudgetMs != (4*time.Hour).Milliseconds() {
		t.Fatalf("resolution clock = %+v", c)
	}
	if len(tk.AllowedStatuses) != 0 || tk.Progress[0].State != gen.TicketProgressStateCurrent {
		t.Fatalf("requester view: allowed %v progress %+v", tk.AllowedStatuses, tk.Progress)
	}
	if got := te.auditActions(t, tk.Id); !slices.Equal(got, []string{"ticket.created"}) {
		t.Fatalf("audit = %v", got)
	}

	// Incidents go to the system the requester picks.
	email := te.requester.report(t, incident(te.projectA2, "Mailbox full"))
	if email.Project.Id != te.projectA2 {
		t.Fatalf("incident project = %+v", email.Project)
	}

	// Service requests go to the client's default project and use its deliver target.
	item := decode[gen.CatalogItem](t, te.admin.do(http.MethodPost, "/catalog-items", gen.CatalogItemInput{
		Name: "VPN / remote access", SortOrder: 10, Active: true,
	}), http.StatusCreated)
	req := gen.TicketInput{Type: gen.TicketTypeRequest, Priority: gen.PriorityP2, Subject: "VPN", Description: "Please", CatalogItemId: &item.Id}
	rt := te.requester.report(t, req)
	if rt.Project.Id != te.projectA || rt.CatalogItem == nil || rt.Sla.Resolution != (gen.Duration{Value: 4, Unit: gen.DurationUnitH}) {
		t.Fatalf("request = project %+v, sla %+v", rt.Project, rt.Sla)
	}

	// The snapshot is frozen: editing the project's SLA later doesn't change the ticket.
	project := decode[gen.Project](t, te.supervisor.do(http.MethodGet, "/projects/"+te.projectA.String(), nil), http.StatusOK)
	project.Sla.Targets[2].Resolve = gen.Duration{Value: 2, Unit: gen.DurationUnitWd}
	project.Sla.PauseOnUat = false
	decode[gen.Project](t, te.supervisor.do(http.MethodPut, "/projects/"+te.projectA.String()+"/sla", project.Sla), http.StatusOK)
	if got := te.agent.ticket(t, tk.Key).Sla; !reflect.DeepEqual(targetsOnly(got), targetsOnly(tk.Sla)) {
		t.Fatalf("SLA after project edit = %+v, want %+v", got, tk.Sla)
	}
	if got := te.requester.report(t, incident(te.projectA, "After the edit")).Sla; got.Resolution.Unit != gen.DurationUnitWd || got.PauseOnUat {
		t.Fatalf("new ticket SLA = %+v", got)
	}

	// Agents log for a requester, and can take it straight away.
	logged := incident(te.projectA, "Called in")
	logged.AssignToMe = new(bool)
	*logged.AssignToMe = true
	lt := te.agent.logFor(t, te.clientA, te.requesterID, logged)
	if lt.Status != gen.TicketStatusAssigned || lt.Assignee == nil || lt.Assignee.Id != te.agentID ||
		lt.Channel != gen.TicketChannelPhone || !lt.LoggedByStaff || lt.CreatedBy.Id != te.agentID {
		t.Fatalf("logged ticket = %+v", lt)
	}
	// The agent already spoke with the requester: first response met when logged (owner, 15 Nov).
	if lt.FirstResponseAt == nil || lt.Sla.FirstResponseClock == nil || lt.Sla.FirstResponseClock.Phase != gen.SlaPhaseMet {
		t.Fatalf("logged ticket first response = %v, clock %+v", lt.FirstResponseAt, lt.Sla.FirstResponseClock)
	}

	cases := map[string]struct {
		s    session
		in   func() gen.TicketInput
		code string
	}{
		"blank subject": {te.requester, func() gen.TicketInput { return incident(te.projectA, "   ") }, "invalid_subject"},
		"project on a request": {te.requester, func() gen.TicketInput {
			in := req
			in.ProjectId = &te.projectA2
			return in
		}, "invalid_project"},
		"incident without a project": {te.requester, func() gen.TicketInput {
			in := incident(te.projectA, "x")
			in.ProjectId = nil
			return in
		}, "invalid_project"},
		"unknown project":          {te.requester, func() gen.TicketInput { return incident(uuid.New(), "x") }, "invalid_project"},
		"another client's project": {te.requester, func() gen.TicketInput { return incident(te.projectB, "x") }, "invalid_project"},
		"staff without client":     {te.agent, func() gen.TicketInput { return incident(te.projectA, "x") }, "client_required"},
		"portal channel by staff": {te.agent, func() gen.TicketInput {
			in := incident(te.projectA, "x")
			portal := gen.TicketChannelPortal
			in.ClientId, in.RequesterId, in.Channel = &te.clientA, &te.requesterID, &portal
			return in
		}, "invalid_channel"},
		"requester of another client": {te.admin, func() gen.TicketInput {
			in := incident(te.projectA, "x")
			phone := gen.TicketChannelPhone
			in.ClientId, in.RequesterId, in.Channel = &te.clientA, &te.otherReqID, &phone
			return in
		}, "invalid_requester"},
		"someone else's file": {te.requester, func() gen.TicketInput {
			in := incident(te.projectA, "x")
			other := te.agent.attach(t, "theirs.png")
			in.AttachmentIds = &[]uuid.UUID{other.Id}
			return in
		}, "invalid_attachment"},
		"file already used": {te.requester, func() gen.TicketInput {
			in := incident(te.projectA, "x")
			in.AttachmentIds = &[]uuid.UUID{file.Id}
			return in
		}, "invalid_attachment"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			expectProblem(t, c.s.do(http.MethodPost, "/tickets", c.in()), http.StatusBadRequest, c.code)
		})
	}

	expired := te.requester.attach(t, "old.png")
	if _, err := te.st.Pool().Exec(ctx, `UPDATE attachments SET created_at = now() - interval '2 days' WHERE id = $1`, expired.Id); err != nil {
		t.Fatal(err)
	}
	in = incident(te.projectA, "late")
	in.AttachmentIds = &[]uuid.UUID{expired.Id}
	expectProblem(t, te.requester.do(http.MethodPost, "/tickets", in), http.StatusBadRequest, "invalid_attachment")

	// A client without a project can't take tickets.
	if rec := te.supervisor.do(http.MethodDelete, "/projects/"+te.projectB.String(), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete B's project: %d %s", rec.Code, rec.Body)
	}
	expectProblem(t, te.otherRequester.do(http.MethodPost, "/tickets", req), http.StatusBadRequest, "client_has_no_project")
	// A project with tickets can't be deleted.
	expectProblem(t, te.supervisor.do(http.MethodDelete, "/projects/"+te.projectA2.String(), nil), http.StatusConflict, "project_in_use")
}

func TestTicketActions(t *testing.T) {
	te := newTicketEnv(t)
	tk := te.requester.report(t, incident(te.projectA, "Network down"))
	path := "/tickets/" + tk.Key
	status := func(s gen.TicketStatus) *httptest.ResponseRecorder {
		return te.agent.do(http.MethodPut, path+"/status", gen.TicketStatusInput{Status: s})
	}
	assign := func(id *uuid.UUID) *httptest.ResponseRecorder {
		return te.agent.do(http.MethodPut, path+"/assignee", gen.TicketAssigneeInput{AssigneeId: id})
	}

	got := decode[gen.Ticket](t, assign(&te.agentID), http.StatusOK)
	if got.Status != gen.TicketStatusAssigned || got.Assignee.Id != te.agentID {
		t.Fatalf("after assign: %+v", got)
	}
	got = decode[gen.Ticket](t, assign(nil), http.StatusOK)
	if got.Status != gen.TicketStatusNew || got.Assignee != nil {
		t.Fatalf("after unassign: %+v", got)
	}
	expectProblem(t, te.supervisor.assign(tk.Key, &te.requesterID), http.StatusBadRequest, "invalid_assignee")
	otherAgent := func() uuid.UUID {
		u, _ := te.st.Q().GetUserByEmail(context.Background(), otherAgentEmail)
		return u.ID
	}()
	expectProblem(t, te.supervisor.assign(tk.Key, &otherAgent), http.StatusBadRequest, "invalid_assignee")
	supervisor := userID(t, te.env, auth.RoleSupervisor)
	decode[gen.Ticket](t, te.supervisor.assign(tk.Key, &supervisor), http.StatusOK)

	got = decode[gen.Ticket](t, status(gen.TicketStatusInProgress), http.StatusOK)
	if !slices.Contains(got.AllowedStatuses, gen.TicketStatusWaitingOnClient) || slices.Contains(got.AllowedStatuses, gen.TicketStatusClosed) {
		t.Fatalf("allowed = %v", got.AllowedStatuses)
	}
	expectProblem(t, status(gen.TicketStatusClosed), http.StatusConflict, "invalid_status_change")
	expectProblem(t, status(gen.TicketStatusNew), http.StatusConflict, "invalid_status_change")
	got = decode[gen.Ticket](t, status(gen.TicketStatusResolved), http.StatusOK)
	if got.ResolvedAt == nil {
		t.Fatal("resolvedAt not set")
	}
	got = decode[gen.Ticket](t, status(gen.TicketStatusInProgress), http.StatusOK)
	if got.ResolvedAt != nil {
		t.Fatal("resolvedAt kept after reopen")
	}
	decode[gen.Ticket](t, status(gen.TicketStatusInProgress), http.StatusOK) // no-op

	pri := func(p gen.Priority, reason string) *httptest.ResponseRecorder {
		return te.agent.do(http.MethodPut, path+"/priority", gen.TicketPriorityInput{Priority: p, Reason: reason})
	}
	expectProblem(t, pri(gen.PriorityP0, "   "), http.StatusBadRequest, "reason_required")
	got = decode[gen.Ticket](t, pri(gen.PriorityP0, "Whole office is down"), http.StatusOK)
	if got.Priority != gen.PriorityP0 || got.Sla.Priority != gen.PriorityP0 || got.Sla.FirstResponse != got.SlaTargets[0].FirstResponse {
		t.Fatalf("after priority change: %+v", got.Sla)
	}
	var reason string
	if err := te.st.Pool().QueryRow(context.Background(),
		`SELECT reason FROM audit_log WHERE action = 'ticket.priority_changed' AND target_id = $1`, tk.Id).Scan(&reason); err != nil || reason != "Whole office is down" {
		t.Fatalf("reason = %q, %v", reason, err)
	}

	want := []string{
		"ticket.created",
		"ticket.assignee_changed", "ticket.status_changed", // assign: new -> assigned
		"ticket.assignee_changed", "ticket.status_changed", // unassign: assigned -> new
		"ticket.assignee_changed", "ticket.status_changed", // supervisor: new -> assigned
		"ticket.status_changed", "ticket.status_changed", "ticket.status_changed", // in progress, resolved, reopened
		"ticket.priority_changed",
	}
	if got := te.auditActions(t, tk.Id); !slices.Equal(got, want) {
		t.Fatalf("audit =\n%v\nwant\n%v", got, want)
	}
	activity := decode[[]gen.TicketActivity](t, te.agent.do(http.MethodGet, path+"/activity", nil), http.StatusOK)
	if len(activity) != len(want) || activity[0].Action != gen.TicketActivityActionCreated ||
		*activity[0].Channel != gen.TicketChannelPortal {
		t.Fatalf("activity = %+v", activity)
	}
	first := activity[1]
	if first.Action != gen.TicketActivityActionAssigneeChanged || first.From != nil || *first.To != "User agent" {
		t.Fatalf("assignee entry = %+v", first)
	}
	if c := activity[2]; *c.From != "new" || *c.To != "assigned" || *c.Cause != gen.TicketStatusCauseAssignment {
		t.Fatalf("status entry = %+v", c)
	}
	if last := activity[len(activity)-1]; *last.Reason != "Whole office is down" || *last.From != "P2" || *last.To != "P0" {
		t.Fatalf("priority entry = %+v", last)
	}

	// Closed tickets take nothing.
	if _, err := te.st.Pool().Exec(context.Background(),
		`UPDATE tickets SET status = 'closed', resolved_at = now(), closed_at = now() WHERE id = $1`, tk.Id); err != nil {
		t.Fatal(err)
	}
	expectProblem(t, status(gen.TicketStatusInProgress), http.StatusConflict, "ticket_closed")
	expectProblem(t, te.requester.message(tk.Key, gen.MessageVisibilityPublic, "hello?"), http.StatusConflict, "ticket_closed")
}

// A board card moved from a status the ticket no longer has is refused, so a stale card can't
// undo someone else's move.
func TestStaleMoveIsRefused(t *testing.T) {
	ctx := context.Background()
	te := newTicketEnv(t)
	tk := te.requester.report(t, incident(te.projectA, "Stale card"))
	move := func(to, from gen.TicketStatus) *httptest.ResponseRecorder {
		return te.agent.do(http.MethodPut, "/tickets/"+tk.Key+"/status", gen.TicketStatusInput{Status: to, From: &from})
	}
	changedAt := func() time.Time {
		t.Helper()
		var at time.Time
		if err := te.st.Pool().QueryRow(ctx, `SELECT status_changed_at FROM tickets WHERE id = $1`, tk.Id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	created := changedAt()

	decode[gen.Ticket](t, move(gen.TicketStatusInProgress, gen.TicketStatusNew), http.StatusOK)
	moved := changedAt()
	if !moved.After(created) {
		t.Fatalf("status_changed_at stayed at %s", moved)
	}
	expectProblem(t, move(gen.TicketStatusWaitingOnClient, gen.TicketStatusNew), http.StatusConflict, "status_changed")
	if got := te.agent.ticket(t, tk.Key).Status; got != gen.TicketStatusInProgress {
		t.Fatalf("status after stale move = %s", got)
	}
	// Moving to the status it already has changes nothing, not even the time.
	decode[gen.Ticket](t, move(gen.TicketStatusInProgress, gen.TicketStatusInProgress), http.StatusOK)
	if again := changedAt(); !again.Equal(moved) {
		t.Fatalf("no-op move changed status_changed_at to %s", again)
	}
	want := []string{"ticket.created", "ticket.status_changed"}
	if got := te.auditActions(t, tk.Id); !slices.Equal(got, want) {
		t.Fatalf("audit = %v, want %v", got, want)
	}
}

func TestMessagesAndFirstResponse(t *testing.T) {
	te := newTicketEnv(t)
	tk := te.requester.report(t, incident(te.projectA, "Slow VPN"))
	decode[gen.TicketMessage](t, te.agent.message(tk.Key, gen.MessageVisibilityInternal, "Check the tunnel"), http.StatusCreated)
	if te.agent.ticket(t, tk.Key).FirstResponseAt != nil {
		t.Fatal("an internal note counted as the first response")
	}
	file := te.agent.attach(t, "steps.png")
	reply := decode[gen.TicketMessage](t, te.agent.message(tk.Key, gen.MessageVisibilityPublic, "Please restart the client", file.Id), http.StatusCreated)
	if !reply.FromSupport || len(reply.Attachments) != 1 {
		t.Fatalf("reply = %+v", reply)
	}
	first := te.agent.ticket(t, tk.Key).FirstResponseAt
	if first == nil {
		t.Fatal("first response not recorded")
	}
	decode[gen.TicketMessage](t, te.agent.message(tk.Key, gen.MessageVisibilityPublic, "Any luck?"), http.StatusCreated)
	if again := te.agent.ticket(t, tk.Key).FirstResponseAt; !again.Equal(*first) {
		t.Fatal("first response moved")
	}

	// The reply hands the ticket back to its assignee (TestRequesterReplyResumesTheTicket covers
	// a ticket nobody is on).
	decode[gen.Ticket](t, te.agent.assign(tk.Key, &te.agentID), http.StatusOK)
	decode[gen.Ticket](t, te.agent.do(http.MethodPut, "/tickets/"+tk.Key+"/status",
		gen.TicketStatusInput{Status: gen.TicketStatusWaitingOnClient}), http.StatusOK)
	decode[gen.TicketMessage](t, te.requester.message(tk.Key, gen.MessageVisibilityPublic, "Restarted, still slow"), http.StatusCreated)
	got := te.agent.ticket(t, tk.Key)
	if got.Status != gen.TicketStatusInProgress {
		t.Fatalf("status after requester reply = %s", got.Status)
	}
	msgs := te.requester.messages(t, tk.Key)
	if len(msgs) != 3 || msgs[0].Body != "Please restart the client" || msgs[2].FromSupport {
		t.Fatalf("requester messages = %+v", msgs)
	}
	expectProblem(t, te.requester.message(tk.Key, gen.MessageVisibilityPublic, "   "), http.StatusBadRequest, "invalid_message")
}

func TestListTickets(t *testing.T) {
	te := newTicketEnv(t)
	a := te.requester.report(t, incident(te.projectA, "Printer offline"))
	b := te.requester.report(t, incident(te.projectA, "Email bounce 50% of the time"))
	c := te.otherRequester.report(t, incident(te.projectB, "Other client"))
	decode[gen.Ticket](t, te.admin.do(http.MethodPut, "/tickets/"+a.Key+"/assignee", gen.TicketAssigneeInput{AssigneeId: &te.agentID}), http.StatusOK)
	decode[gen.Ticket](t, te.admin.do(http.MethodPut, "/tickets/"+b.Key+"/status", gen.TicketStatusInput{Status: gen.TicketStatusResolved}), http.StatusOK)

	checks := map[string]struct {
		s     session
		query string
		want  []string
	}{
		"admin, all":          {te.admin, "", []string{c.Key, b.Key, a.Key}},
		"agent, own clients":  {te.agent, "", []string{b.Key, a.Key}},
		"open":                {te.admin, "?status=new&status=assigned", []string{c.Key, a.Key}},
		"resolved":            {te.requester, "?status=resolved&status=closed", []string{b.Key}},
		"mine":                {te.agent, "?assignee=me", []string{a.Key}},
		"unassigned":          {te.admin, "?assignee=unassigned", []string{c.Key, b.Key}},
		"client":              {te.admin, "?clientId=" + te.clientB.String(), []string{c.Key}},
		"key search":          {te.admin, "?q=" + strings.ToLower(a.Key), []string{a.Key}},
		"subject search":      {te.admin, "?q=printer", []string{a.Key}},
		"client search":       {te.admin, "?q=batam", []string{c.Key}},
		"literal percent":     {te.admin, "?q=50%25", []string{b.Key}},
		"first page":          {te.admin, "?limit=2", []string{c.Key, b.Key}},
		"next page":           {te.admin, "?limit=2&before=" + b.Id.String(), []string{a.Key}},
		"requester, own only": {te.otherRequester, "", []string{c.Key}},
	}
	for name, ch := range checks {
		if got := ch.s.keys(t, ch.query); !slices.Equal(got, ch.want) {
			t.Errorf("%s: %v, want %v", name, got, ch.want)
		}
	}
}

// from and to keep the tickets reported on those days, read in the organisation's time zone
// (Asia/Jakarta, UTC+7); the viewer's scope still applies.
func TestListTicketsReportedRange(t *testing.T) {
	te := newTicketEnv(t)
	lateOctober := te.requester.report(t, incident(te.projectA, "Late October"))
	firstNovember := te.requester.report(t, incident(te.projectA, "First of November"))
	ownOnEmail := te.requester.report(t, incident(te.projectA2, "Own ticket on Email"))
	otherClient := te.otherRequester.report(t, incident(te.projectB, "Other client"))
	colleague, _ := te.addColleague(t)
	colleagues := colleague.report(t, incident(te.projectA2, "Colleague's ticket on Email"))
	for key, at := range map[string]string{
		lateOctober.Key:   "2026-10-31T16:30:00Z", // 23:30 on 31 Oct in Jakarta
		firstNovember.Key: "2026-10-31T17:30:00Z", // 00:30 on 1 Nov in Jakarta
		ownOnEmail.Key:    "2026-11-18T03:00:00Z",
		otherClient.Key:   "2026-11-18T03:00:00Z",
		colleagues.Key:    "2026-11-30T16:59:00Z", // 23:59 on 30 Nov in Jakarta
	} {
		te.exec(t, `UPDATE tickets SET created_at = $2 WHERE key = $1`, key, at)
	}
	// Narrowed to e-Office, the requester keeps the tickets they reported and loses the colleague's.
	te.link(t, te.requesterID, te.projectA)

	november := "?from=2026-11-01&to=2026-11-30"
	checks := map[string]struct {
		s     session
		query string
		want  []string
	}{
		"no limit":          {te.admin, "", []string{colleagues.Key, otherClient.Key, ownOnEmail.Key, firstNovember.Key, lateOctober.Key}},
		"november":          {te.admin, november, []string{colleagues.Key, otherClient.Key, ownOnEmail.Key, firstNovember.Key}},
		"october":           {te.admin, "?from=2026-10-01&to=2026-10-31", []string{lateOctober.Key}},
		"one day":           {te.admin, "?from=2026-11-01&to=2026-11-01", []string{firstNovember.Key}},
		"from only":         {te.admin, "?from=2026-11-18", []string{colleagues.Key, otherClient.Key, ownOnEmail.Key}},
		"to only":           {te.admin, "?to=2026-10-31", []string{lateOctober.Key}},
		"with a search":     {te.admin, november + "&q=email", []string{colleagues.Key, ownOnEmail.Key}},
		"agent scope":       {te.agent, november, []string{colleagues.Key, ownOnEmail.Key, firstNovember.Key}},
		"requester scope":   {te.requester, november, []string{ownOnEmail.Key, firstNovember.Key}},
		"colleague":         {colleague, november, []string{colleagues.Key, ownOnEmail.Key, firstNovember.Key}},
		"other client":      {te.otherRequester, november, []string{otherClient.Key}},
		"other client, oct": {te.otherRequester, "?from=2026-10-01&to=2026-10-31", []string{}},
	}
	for name, ch := range checks {
		if got := ch.s.keys(t, ch.query); !slices.Equal(got, ch.want) {
			t.Errorf("%s: %v, want %v", name, got, ch.want)
		}
	}
	expectProblem(t, te.admin.do(http.MethodGet, "/tickets?from=2026-11-30&to=2026-11-01", nil), http.StatusBadRequest,
		apperr.CodeInvalidDateRange)
	expectProblem(t, te.admin.do(http.MethodGet, "/tickets?from=30-11-2026", nil), http.StatusBadRequest, apperr.CodeInvalidRequest)
}

func TestAttachments(t *testing.T) {
	ctx := context.Background()
	te := newTicketEnv(t)
	up := te.requester.attach(t, "C:\\Users\\hendra\\Desktop\\layar galat.png")
	if up.Filename != "layar galat.png" || up.ContentType != "image/png" || up.SizeBytes != int64(len(pngBytes)) {
		t.Fatalf("upload = %+v", up)
	}
	if rec := te.requester.do(http.MethodGet, "/attachments/"+up.Id.String(), nil); rec.Code != http.StatusNotFound {
		t.Fatalf("pending file downloadable: %d", rec.Code)
	}
	in := incident(te.projectA, "With file")
	in.AttachmentIds = &[]uuid.UUID{up.Id}
	te.requester.report(t, in)

	rec := te.requester.do(http.MethodGet, "/attachments/"+up.Id.String(), nil)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), pngBytes) {
		t.Fatalf("download: %d %q", rec.Code, rec.Body.Bytes())
	}
	h := rec.Header()
	if h.Get("Content-Type") != "application/octet-stream" || h.Get("Cache-Control") != "no-store" ||
		h.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") ||
		h.Get("Content-Disposition") != `attachment; filename="layar galat.png"` {
		t.Fatalf("download headers = %v", h)
	}

	expectProblem(t, te.requester.uploadFile("drawing.svg", []byte("<svg/>")), http.StatusBadRequest, "attachment_type_not_allowed")
	expectProblem(t, te.requester.uploadFile("fake.png", []byte("MZ\x90\x00")), http.StatusBadRequest, "attachment_type_not_allowed")
	expectProblem(t, te.requester.uploadFile("empty.png", nil), http.StatusBadRequest, "attachment_empty")

	big := append(slices.Clone(pngBytes), make([]byte, 10<<20)...)
	expectProblem(t, te.requester.uploadFile("big.png", big), http.StatusRequestEntityTooLarge, "attachment_too_large")
	var rows int
	if err := te.st.Pool().QueryRow(ctx, `SELECT count(*) FROM attachments WHERE filename = 'big.png'`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("rows for rejected file = %d, %v", rows, err)
	}
	if n, err := te.files.PurgeTemp(ctx, 0); err != nil || n != 0 {
		t.Fatalf("temp files left = %d, %v", n, err)
	}

	// The pending cap stops one user filling the disk.
	for i := 0; ; i++ {
		rec := te.otherRequester.uploadFile("f.png", pngBytes)
		if rec.Code == http.StatusConflict {
			expectProblem(t, rec, http.StatusConflict, "too_many_pending_attachments")
			if i != 20 {
				t.Fatalf("cap hit after %d uploads", i)
			}
			break
		}
		decode[gen.Attachment](t, rec, http.StatusCreated)
	}

	huge := strings.Repeat("a", 1<<20)
	rec = te.requester.do(http.MethodPost, "/tickets", incident(te.projectA, huge))
	expectProblem(t, rec, http.StatusRequestEntityTooLarge, "request_too_large")

	policy := decode[gen.AttachmentPolicy](t, te.requester.do(http.MethodGet, "/attachment-policy", nil), http.StatusOK)
	if policy.MaxBytes != 10<<20 || policy.MaxPerMessage != 5 || !slices.Contains(policy.Extensions, ".png") {
		t.Fatalf("policy = %+v", policy)
	}
}

func TestInlineImages(t *testing.T) {
	te := newTicketEnv(t)
	inline := func(a gen.Attachment) string { return "![" + a.Filename + "](attachment:" + a.Id.String() + ")" }
	shot := te.requester.attach(t, "shot.png")
	notes := decode[gen.Attachment](t, te.requester.uploadFile("notes.txt", []byte("steps to reproduce")), http.StatusCreated)

	withImages := func(body string, files ...uuid.UUID) gen.TicketInput {
		in := incident(te.projectA, "Inline")
		in.Description = body
		if len(files) > 0 {
			in.AttachmentIds = &files
		}
		return in
	}
	// Not attached, not an image, not an id: nothing is created and the uploads stay pending.
	expectProblem(t, te.requester.do(http.MethodPost, "/tickets", withImages("See "+inline(shot))), http.StatusBadRequest, "invalid_inline_image")
	expectProblem(t, te.requester.do(http.MethodPost, "/tickets", withImages(inline(notes), notes.Id)), http.StatusBadRequest, "invalid_inline_image")
	expectProblem(t, te.requester.do(http.MethodPost, "/tickets", withImages("![x](attachment:nope)")), http.StatusBadRequest, "invalid_inline_image")

	created := te.requester.report(t, withImages("The error:\n\n"+inline(shot), shot.Id, notes.Id))
	if len(created.Attachments) != 2 || !strings.Contains(created.Description, "attachment:"+shot.Id.String()) {
		t.Fatalf("ticket = %+v", created)
	}

	reply := te.agent.attach(t, "fixed.png")
	expectProblem(t, te.agent.message(created.Key, gen.MessageVisibilityPublic, "Same as "+inline(shot), reply.Id), http.StatusBadRequest, "invalid_inline_image")
	decode[gen.TicketMessage](t, te.agent.message(created.Key, gen.MessageVisibilityPublic, "Fixed now: "+inline(reply), reply.Id), http.StatusCreated)
}

func TestCatalogAndIntake(t *testing.T) {
	te := newTicketEnv(t)
	intake := decode[gen.Intake](t, te.requester.do(http.MethodGet, "/intake", nil), http.StatusOK)
	if intake.ClientId != te.clientA || len(intake.Projects) != 2 || intake.Projects[0].Name != "e-Office" ||
		intake.Projects[1].Id != te.projectA2 || len(intake.Projects[0].Targets) != len(sla.Priorities) ||
		intake.DefaultProjectId == nil || *intake.DefaultProjectId != te.projectA || intake.BusinessHours.WorkingDayMinutes == 0 {
		t.Fatalf("intake = %+v", intake)
	}
	expectProblem(t, te.agent.do(http.MethodGet, "/intake", nil), http.StatusBadRequest, "client_required")

	// A hidden project leaves the report form, and new incidents can't name it.
	decode[gen.Project](t, te.supervisor.do(http.MethodPut, "/projects/"+te.projectA2.String(),
		gen.ProjectUpdate{Name: "Email", Active: false}), http.StatusOK)
	intake = decode[gen.Intake](t, te.requester.do(http.MethodGet, "/intake", nil), http.StatusOK)
	if len(intake.Projects) != 1 || intake.Projects[0].Id != te.projectA {
		t.Fatalf("intake after hiding = %+v", intake.Projects)
	}
	expectProblem(t, te.requester.do(http.MethodPost, "/tickets", incident(te.projectA2, "Hidden")), http.StatusBadRequest, "invalid_project")

	item := decode[gen.CatalogItem](t, te.admin.do(http.MethodPost, "/catalog-items", gen.CatalogItemInput{
		Name: "New email account", SortOrder: 10, Active: true}), http.StatusCreated)
	expectProblem(t, te.admin.do(http.MethodPost, "/catalog-items", gen.CatalogItemInput{
		Name: "NEW EMAIL ACCOUNT", SortOrder: 20, Active: true}), http.StatusConflict, "catalog_item_name_taken")
	if rec := te.agent.do(http.MethodPost, "/catalog-items", gen.CatalogItemInput{Name: "x", SortOrder: 1, Active: true}); rec.Code != http.StatusForbidden {
		t.Fatalf("agent create: %d", rec.Code)
	}
	intake = decode[gen.Intake](t, te.requester.do(http.MethodGet, "/intake", nil), http.StatusOK)
	if len(intake.CatalogItems) != 1 || intake.CatalogItems[0].Id != item.Id {
		t.Fatalf("intake items = %+v", intake.CatalogItems)
	}
	if got := te.auditActionsLike(t, "catalog_item.%"); !slices.Equal(got, []string{"catalog_item.created"}) {
		t.Fatalf("audit = %v", got)
	}
}

func TestRequestersAndAssignees(t *testing.T) {
	te := newTicketEnv(t)
	base := "/clients/" + te.clientA.String()
	const siti = "siti@kominfo-jambi.test"
	in := gen.RequesterInput{Name: "Siti Rahma", Email: " Siti@Kominfo-Jambi.test "}
	// Only administrators invite requesters (owner, 17 Nov).
	for _, s := range []session{te.agent, te.supervisor} {
		expectProblem(t, s.do(http.MethodPost, base+"/requesters", in), http.StatusForbidden, apperr.CodeForbidden)
	}
	// They report on at least one of the client's projects (owner, 18 Nov).
	for _, ids := range []*[]uuid.UUID{nil, {}, {te.projectB}, {te.projectA, uuid.New()}} {
		in.ProjectIds = ids
		expectProblem(t, te.admin.do(http.MethodPost, base+"/requesters", in), http.StatusBadRequest, apperr.CodeInvalidProject)
	}
	in.ProjectIds = &[]uuid.UUID{te.projectA, te.projectA}
	r := decode[gen.Requester](t, te.admin.do(http.MethodPost, base+"/requesters", in), http.StatusCreated)
	if r.Status != gen.UserStatusInvited || r.Email != siti || !slices.Equal(r.ProjectIds, []uuid.UUID{te.projectA}) {
		t.Fatalf("requester = %+v", r)
	}
	if rec := te.login(siti, password); rec.Code != http.StatusUnauthorized {
		t.Fatalf("invited user signs in: %d", rec.Code)
	}
	expectProblem(t, te.admin.do(http.MethodPost, base+"/requesters", gen.RequesterInput{Name: "Again", Email: siti, ProjectIds: in.ProjectIds}),
		http.StatusConflict, "email_taken")
	expectProblem(t, te.admin.do(http.MethodPost, base+"/requesters", gen.RequesterInput{Name: "No email", Email: "nope"}),
		http.StatusBadRequest, "invalid_email")
	list := decode[[]gen.Requester](t, te.agent.do(http.MethodGet, base+"/requesters", nil), http.StatusOK)
	if i := slices.IndexFunc(list, func(x gen.Requester) bool { return x.Id == te.requesterID }); len(list) != 2 || i < 0 ||
		!sameIDs(list[i].ProjectIds, te.projectA, te.projectA2) {
		t.Fatalf("requesters = %+v", list)
	}
	// A new requester can be named on a ticket straight away.
	te.agent.logFor(t, te.clientA, r.Id, incident(te.projectA, "Phoned in"))

	// The invite email sets their password and lands them on the portal as the client's staff.
	accepted := te.acceptInvite(te.inviteToken(t, siti), invitePassword)
	if accepted.code != http.StatusOK || !strings.Contains(accepted.body, `"role":"requester"`) {
		t.Fatalf("accept: %d %s", accepted.code, accepted.body)
	}

	// Suspended requesters drop out of the picker; the administrator still sees them.
	if rec := te.admin.do(http.MethodPost, "/members/"+r.Id.String()+"/suspend", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("suspend: %d %s", rec.Code, rec.Body)
	}
	if got := decode[[]gen.Requester](t, te.agent.do(http.MethodGet, base+"/requesters", nil), http.StatusOK); len(got) != 1 {
		t.Fatalf("picker after suspending = %+v", got)
	}
	expectProblem(t, te.agent.do(http.MethodGet, base+"/requesters?includeSuspended=true", nil), http.StatusForbidden, apperr.CodeForbidden)
	all := decode[[]gen.Requester](t, te.admin.do(http.MethodGet, base+"/requesters?includeSuspended=true", nil), http.StatusOK)
	if i := slices.IndexFunc(all, func(x gen.Requester) bool { return x.Id == r.Id }); len(all) != 2 || i < 0 || all[i].Status != gen.UserStatusSuspended {
		t.Fatalf("admin list = %+v", all)
	}

	names := []string{}
	for _, a := range decode[[]gen.Assignee](t, te.agent.do(http.MethodGet, base+"/assignees", nil), http.StatusOK) {
		names = append(names, a.Name)
	}
	if !slices.Equal(names, []string{"User admin", "User agent", "User supervisor"}) {
		t.Fatalf("assignees = %v", names)
	}
}

func TestClientWithTicketsCantBeDeleted(t *testing.T) {
	te := newTicketEnv(t)
	te.otherRequester.report(t, incident(te.projectB, "x"))
	if _, err := te.st.Pool().Exec(context.Background(), `DELETE FROM users WHERE email = $1`, otherRequesterEmail); err == nil {
		t.Fatal("deleted a requester with tickets")
	}
	expectProblem(t, te.admin.do(http.MethodDelete, "/clients/"+te.clientB.String(), nil), http.StatusConflict, "client_in_use")
}

func TestDownloadStreamsWholeFile(t *testing.T) {
	te := newTicketEnv(t)
	content := append(slices.Clone(pngBytes), bytes.Repeat([]byte{7}, 3<<20)...)
	up := decode[gen.Attachment](t, te.requester.uploadFile("large.png", content), http.StatusCreated)
	in := incident(te.projectA, "Big screenshot")
	in.AttachmentIds = &[]uuid.UUID{up.Id}
	te.requester.report(t, in)
	rec := te.agent.do(http.MethodGet, "/attachments/"+up.Id.String(), nil)
	body, _ := io.ReadAll(rec.Body)
	if rec.Code != http.StatusOK || !bytes.Equal(body, content) {
		t.Fatalf("download: %d, %d bytes", rec.Code, len(body))
	}
}

// targetsOnly drops the live clocks, which change with time, from a ticket's SLA.
func targetsOnly(s gen.TicketSla) gen.TicketSla {
	s.FirstResponseClock, s.ResolutionClock, s.BusinessHours = nil, nil, gen.BusinessHours{}
	return s
}
