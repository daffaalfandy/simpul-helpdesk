package httpapi

import (
	"context"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/auth"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/httpapi/gen"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/slaengine"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/ticket"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/tickets"
)

// signedIn returns the principal for operations any role may call; the tickets service
// scopes what each role sees.
func signedIn(ctx context.Context) (*auth.Principal, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, apperr.Unauthenticated()
	}
	return p, nil
}

func (s *server) GetIntake(ctx context.Context, req gen.GetIntakeRequestObject) (gen.GetIntakeResponseObject, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	in, err := s.tickets.Intake(ctx, p, req.Params.ClientId)
	if err != nil {
		return nil, err
	}
	out := gen.GetIntake200JSONResponse{
		ClientId: in.ClientID, BusinessHours: apiHours(in.Hours), DefaultProjectId: in.DefaultProjectID,
		Projects: make([]gen.IntakeProject, len(in.Projects)), CatalogItems: make([]gen.IntakeCatalogItem, len(in.CatalogItems)),
	}
	for i, pr := range in.Projects {
		out.Projects[i] = gen.IntakeProject{
			Id: pr.ID, Name: pr.Name, Description: pr.Description, Targets: apiProjectTargets(pr.Targets),
		}
	}
	for i, it := range in.CatalogItems {
		out.CatalogItems[i] = gen.IntakeCatalogItem{Id: it.ID, Name: it.Name, Description: it.Description}
	}
	return out, nil
}

func (s *server) ListTickets(ctx context.Context, req gen.ListTicketsRequestObject) (gen.ListTicketsResponseObject, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	f := tickets.ListFilter{
		ClientID: req.Params.ClientId, Before: req.Params.Before,
		Reported: tickets.ReportedRange{From: domainDatePtr(req.Params.From), To: domainDatePtr(req.Params.To)},
	}
	if req.Params.Status != nil {
		for _, st := range *req.Params.Status {
			f.Statuses = append(f.Statuses, ticket.Status(st))
		}
	}
	if req.Params.Assignee != nil {
		f.Assignee = tickets.AssigneeFilter(*req.Params.Assignee)
	}
	if req.Params.Q != nil {
		f.Query = *req.Params.Q
	}
	if req.Params.Limit != nil {
		f.Limit = *req.Params.Limit
	}
	list, err := s.tickets.List(ctx, p, f)
	if err != nil {
		return nil, err
	}
	out := make(gen.ListTickets200JSONResponse, len(list))
	for i, t := range list {
		out[i] = apiSummary(t)
	}
	return out, nil
}

func (s *server) CreateTicket(ctx context.Context, req gen.CreateTicketRequestObject) (gen.CreateTicketResponseObject, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	in := tickets.CreateInput{
		Type: ticket.Type(b.Type), Priority: sla.Priority(b.Priority), Subject: b.Subject, Description: b.Description,
		ProjectID: b.ProjectId, CatalogItemID: b.CatalogItemId, ClientID: b.ClientId, RequesterID: b.RequesterId,
	}
	if b.AttachmentIds != nil {
		in.AttachmentIDs = *b.AttachmentIds
	}
	if b.Channel != nil {
		in.Channel = ticket.Channel(*b.Channel)
	}
	if b.AssignToMe != nil {
		in.AssignToMe = *b.AssignToMe
	}
	if b.SlaCalendar != nil {
		k := sla.CalendarKind(*b.SlaCalendar)
		in.SLACalendar = &k
	}
	t, err := s.tickets.Create(ctx, p, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateTicket201JSONResponse(apiTicket(t)), nil
}

func (s *server) GetTicket(ctx context.Context, req gen.GetTicketRequestObject) (gen.GetTicketResponseObject, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	t, err := s.tickets.Get(ctx, p, req.TicketKey)
	if err != nil {
		return nil, err
	}
	return gen.GetTicket200JSONResponse(apiTicket(t)), nil
}

func (s *server) ListTicketMessages(ctx context.Context, req gen.ListTicketMessagesRequestObject) (gen.ListTicketMessagesResponseObject, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.tickets.Messages(ctx, p, req.TicketKey)
	if err != nil {
		return nil, err
	}
	out := make(gen.ListTicketMessages200JSONResponse, len(list))
	for i, m := range list {
		out[i] = apiMessage(m)
	}
	return out, nil
}

func (s *server) CreateTicketMessage(ctx context.Context, req gen.CreateTicketMessageRequestObject) (gen.CreateTicketMessageResponseObject, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	in := tickets.MessageInput{Visibility: ticket.Visibility(req.Body.Visibility), Body: req.Body.Body}
	if req.Body.AttachmentIds != nil {
		in.AttachmentIDs = *req.Body.AttachmentIds
	}
	m, err := s.tickets.AddMessage(ctx, p, req.TicketKey, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateTicketMessage201JSONResponse(apiMessage(m)), nil
}

func (s *server) SetTicketStatus(ctx context.Context, req gen.SetTicketStatusRequestObject) (gen.SetTicketStatusResponseObject, error) {
	p, err := auth.Require(ctx, auth.CapAgentApp)
	if err != nil {
		return nil, err
	}
	reason := ""
	if req.Body.Reason != nil {
		reason = *req.Body.Reason
	}
	t, err := s.tickets.SetStatus(ctx, p, req.TicketKey, ticket.Status(req.Body.Status), (*ticket.Status)(req.Body.From), reason)
	if err != nil {
		return nil, err
	}
	return gen.SetTicketStatus200JSONResponse(apiTicket(t)), nil
}

func (s *server) SetTicketAssignee(ctx context.Context, req gen.SetTicketAssigneeRequestObject) (gen.SetTicketAssigneeResponseObject, error) {
	p, err := auth.Require(ctx, auth.CapAgentApp)
	if err != nil {
		return nil, err
	}
	t, err := s.tickets.SetAssignee(ctx, p, req.TicketKey, req.Body.AssigneeId)
	if err != nil {
		return nil, err
	}
	return gen.SetTicketAssignee200JSONResponse(apiTicket(t)), nil
}

func (s *server) SetTicketPriority(ctx context.Context, req gen.SetTicketPriorityRequestObject) (gen.SetTicketPriorityResponseObject, error) {
	p, err := auth.Require(ctx, auth.CapAgentApp)
	if err != nil {
		return nil, err
	}
	t, err := s.tickets.SetPriority(ctx, p, req.TicketKey, sla.Priority(req.Body.Priority), req.Body.Reason)
	if err != nil {
		return nil, err
	}
	return gen.SetTicketPriority200JSONResponse(apiTicket(t)), nil
}

// ListTicketActivity returns the ticket's log; requesters get the client's version.
func (s *server) ListTicketActivity(ctx context.Context, req gen.ListTicketActivityRequestObject) (gen.ListTicketActivityResponseObject, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.tickets.Activity(ctx, p, req.TicketKey)
	if err != nil {
		return nil, err
	}
	out := make(gen.ListTicketActivity200JSONResponse, len(list))
	for i, e := range list {
		a := gen.TicketActivity{
			Id: e.ID, At: e.At, ActorName: e.ActorName, Action: gen.TicketActivityAction(e.Action),
			From: e.From, To: e.To, Reason: e.Reason, FileCount: e.FileCount, Items: make([]gen.DodItem, len(e.Items)),
		}
		for j, it := range e.Items {
			a.Items[j] = gen.DodItem(it)
		}
		if e.Calendar != nil {
			c := gen.SlaCalendar(*e.Calendar)
			a.SlaCalendar = &c
		}
		if e.Cause != nil {
			c := gen.TicketStatusCause(*e.Cause)
			a.Cause = &c
		}
		if e.Channel != nil {
			c := gen.TicketChannel(*e.Channel)
			a.Channel = &c
		}
		if e.Code != nil {
			a.Code = &gen.TicketActivityCode{
				Provider: gen.GitProvider(e.Code.Provider), Kind: gen.CodeEventKind(e.Code.Kind), Ref: e.Code.Ref,
				Branch: e.Code.Branch, Target: e.Code.Target, Outcome: gen.CodeOutcome(e.Code.Outcome),
			}
		}
		out[i] = a
	}
	return out, nil
}

func apiRef(r tickets.Ref) gen.Ref { return gen.Ref{Id: r.ID, Name: r.Name} }

func apiRefPtr(r *tickets.Ref) *gen.Ref {
	if r == nil {
		return nil
	}
	v := apiRef(*r)
	return &v
}

func apiSummary(t tickets.Summary) gen.TicketSummary {
	return gen.TicketSummary{
		Id: t.ID, Key: t.Key, Type: gen.TicketType(t.Type), Status: gen.TicketStatus(t.Status),
		Priority: gen.Priority(t.Priority), Subject: t.Subject, Client: apiRef(t.Client),
		Requester: apiRef(t.Requester), Assignee: apiRefPtr(t.Assignee), CreatedAt: t.CreatedAt,
		UpdatedAt: t.UpdatedAt, ResolvedAt: t.ResolvedAt,
	}
}

func apiTicket(t tickets.Ticket) gen.Ticket {
	out := gen.Ticket{
		Id: t.ID, Key: t.Key, Type: gen.TicketType(t.Type), Status: gen.TicketStatus(t.Status),
		Priority: gen.Priority(t.Priority), Subject: t.Subject, Client: apiRef(t.Client),
		Requester: apiRef(t.Requester), Assignee: apiRefPtr(t.Assignee), CreatedAt: t.CreatedAt,
		UpdatedAt: t.UpdatedAt, ResolvedAt: t.ResolvedAt, Channel: gen.TicketChannel(t.Channel),
		Description: t.Description, RequesterJobTitle: t.RequesterJobTitle, Project: apiRef(t.Project),
		CatalogItem: apiRefPtr(t.CatalogItem), CreatedBy: apiRef(t.CreatedBy), LoggedByStaff: t.LoggedByStaff,
		Attachments: apiAttachments(t.Attachments), SlaTargets: apiProjectTargets(t.SLATargets),
		FirstResponseAt: t.FirstResponseAt, ClosedAt: t.ClosedAt, CanClose: t.CanClose,
		Sla: gen.TicketSla{
			Priority: gen.Priority(t.SLA.Priority), FirstResponse: apiDuration(t.SLA.FirstResponse),
			Resolution: apiDuration(t.SLA.Resolution), Calendar: gen.SlaCalendar(t.SLA.Calendar),
			CalendarChosen: t.SLA.CalendarChosen, BusinessHours: apiHours(t.Hours),
			PauseOnWaitingClient: t.SLA.PauseOnWaitingClient, PauseOnUat: t.SLA.PauseOnUAT,
		},
		Progress:        make([]gen.TicketProgress, len(t.Progress)),
		AllowedStatuses: make([]gen.TicketStatus, len(t.AllowedStatuses)),
	}
	if h := t.SLAHold; h != nil {
		out.Sla.Hold = &gen.SlaHold{Since: h.Since, By: h.By, Reason: h.Reason}
	}
	if c := t.SLAClocks; c != nil {
		fr, res := apiClock(c.FirstResponse), apiClock(c.Resolution)
		out.Sla.FirstResponseClock, out.Sla.ResolutionClock = &fr, &res
	}
	for i, st := range t.Progress {
		out.Progress[i] = gen.TicketProgress{
			Step: gen.TicketProgressStep(st.Step), State: gen.TicketProgressState(st.State), At: st.At,
		}
	}
	for i, st := range t.AllowedStatuses {
		out.AllowedStatuses[i] = gen.TicketStatus(st)
	}
	if t.DoD != nil {
		d := apiTicketDod(*t.DoD)
		out.Dod = &d
	}
	out.Uat, out.Reopen = apiTicketUat(t.UAT), apiTicketReopen(t.Reopen)
	return out
}

func apiMessage(m tickets.Message) gen.TicketMessage {
	return gen.TicketMessage{
		Id: m.ID, Author: apiRef(m.Author), AuthorJobTitle: m.AuthorJobTitle, FromSupport: m.FromSupport,
		Visibility: gen.MessageVisibility(m.Visibility), Body: m.Body, Attachments: apiAttachments(m.Attachments),
		CreatedAt: m.CreatedAt,
	}
}

func apiAttachments(list []tickets.Attachment) []gen.Attachment {
	out := make([]gen.Attachment, len(list))
	for i, a := range list {
		out[i] = apiAttachment(a)
	}
	return out
}

func apiAttachment(a tickets.Attachment) gen.Attachment {
	return gen.Attachment{
		Id: a.ID, Filename: a.Filename, ContentType: a.ContentType, SizeBytes: a.SizeBytes, CreatedAt: a.CreatedAt,
	}
}

func apiClock(v slaengine.View) gen.SlaClock {
	return gen.SlaClock{
		Phase: gen.SlaPhase(v.Phase), UsedMs: v.Used.Milliseconds(), BudgetMs: v.Budget.Milliseconds(),
		RemainingMs: v.Remaining.Milliseconds(), DayMs: v.Day.Milliseconds(), DueAt: v.DueAt, MetAt: v.MetAt,
	}
}

// HoldTicketSla stops the ticket's SLA clocks; both sides may, staff with a reason.
func (s *server) HoldTicketSla(ctx context.Context, req gen.HoldTicketSlaRequestObject) (gen.HoldTicketSlaResponseObject, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	reason := ""
	if req.Body.Reason != nil {
		reason = *req.Body.Reason
	}
	t, err := s.tickets.HoldSLA(ctx, p, req.TicketKey, reason)
	if err != nil {
		return nil, err
	}
	return gen.HoldTicketSla200JSONResponse(apiTicket(t)), nil
}

func (s *server) ResumeTicketSla(ctx context.Context, req gen.ResumeTicketSlaRequestObject) (gen.ResumeTicketSlaResponseObject, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	t, err := s.tickets.ResumeSLA(ctx, p, req.TicketKey)
	if err != nil {
		return nil, err
	}
	return gen.ResumeTicketSla200JSONResponse(apiTicket(t)), nil
}

func (s *server) GetTicketCode(ctx context.Context, req gen.GetTicketCodeRequestObject) (gen.GetTicketCodeResponseObject, error) {
	p, err := auth.Require(ctx, auth.CapAgentApp)
	if err != nil {
		return nil, err
	}
	c, err := s.tickets.Code(ctx, p, req.TicketKey)
	if err != nil {
		return nil, err
	}
	out := gen.GetTicketCode200JSONResponse{Commits: make([]gen.CodeCommit, len(c.Commits))}
	if r := c.Repository; r != nil {
		out.Repository = &gen.RepositoryRef{Id: r.ID, Provider: gen.GitProvider(r.Provider), FullName: r.FullName, WebUrl: r.WebURL}
	}
	for i, cm := range c.Commits {
		out.Commits[i] = gen.CodeCommit{
			Provider: gen.GitProvider(cm.Provider), Sha: cm.SHA, Title: cm.Title, Branches: cm.Branches, Author: cm.Author,
			Url: cm.URL, At: cm.At,
		}
	}
	return out, nil
}
