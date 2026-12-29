package httpapi

import (
	"context"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/auth"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/clients"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/httpapi/gen"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
)

// ListClients lists the clients the user may see.
func (s *server) ListClients(ctx context.Context, _ gen.ListClientsRequestObject) (gen.ListClientsResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapAgentApp)
	if err != nil {
		return nil, err
	}
	list, err := s.clients.List(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make(gen.ListClients200JSONResponse, len(list))
	for i, c := range list {
		out[i] = apiClient(c)
	}
	return out, nil
}

func (s *server) CreateClient(ctx context.Context, req gen.CreateClientRequestObject) (gen.CreateClientResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapSettingsManage)
	if err != nil {
		return nil, err
	}
	c, err := s.clients.Create(ctx, p.AuditActor(), p.OrganizationID, clientInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.CreateClient201JSONResponse(apiClient(c)), nil
}

func (s *server) GetClient(ctx context.Context, req gen.GetClientRequestObject) (gen.GetClientResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapAgentApp)
	if err != nil {
		return nil, err
	}
	c, err := s.clients.Get(ctx, p, req.ClientId)
	if err != nil {
		return nil, err
	}
	return gen.GetClient200JSONResponse(apiClient(c)), nil
}

func (s *server) UpdateClient(ctx context.Context, req gen.UpdateClientRequestObject) (gen.UpdateClientResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapSettingsManage)
	if err != nil {
		return nil, err
	}
	c, err := s.clients.Update(ctx, p.AuditActor(), p.OrganizationID, req.ClientId, clientInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateClient200JSONResponse(apiClient(c)), nil
}

func (s *server) DeleteClient(ctx context.Context, req gen.DeleteClientRequestObject) (gen.DeleteClientResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapSettingsManage)
	if err != nil {
		return nil, err
	}
	if err := s.clients.Delete(ctx, p.AuditActor(), p.OrganizationID, req.ClientId); err != nil {
		return nil, err
	}
	return gen.DeleteClient204Response{}, nil
}

func (s *server) SetClientAgents(ctx context.Context, req gen.SetClientAgentsRequestObject) (gen.SetClientAgentsResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapSettingsManage)
	if err != nil {
		return nil, err
	}
	c, err := s.clients.SetAgents(ctx, p.AuditActor(), p.OrganizationID, req.ClientId, req.Body.UserIds)
	if err != nil {
		return nil, err
	}
	return gen.SetClientAgents200JSONResponse(apiClient(c)), nil
}

// SetClientBusinessHours gives a client its own working hours, or the organization's again.
func (s *server) SetClientBusinessHours(ctx context.Context, req gen.SetClientBusinessHoursRequestObject) (gen.SetClientBusinessHoursResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapSettingsManage)
	if err != nil {
		return nil, err
	}
	var in *sla.HoursInput
	if req.Body.Hours != nil {
		h, err := hoursInput(*req.Body.Hours)
		if err != nil {
			return nil, err
		}
		in = &h
	}
	if err := s.sla.SetClientHours(ctx, p.AuditActor(), p.OrganizationID, req.ClientId, in); err != nil {
		return nil, err
	}
	c, err := s.clients.Get(ctx, p, req.ClientId)
	if err != nil {
		return nil, err
	}
	return gen.SetClientBusinessHours200JSONResponse(apiClient(c)), nil
}

func clientInput(b gen.ClientInput) clients.Input {
	return clients.Input{
		Name: b.Name, ContractNo: b.ContractNo, ContractStart: domainDatePtr(b.ContractStart),
		ContractEnd: domainDatePtr(b.ContractEnd), PicName: b.PicName, PicEmail: b.PicEmail,
	}
}

func apiClient(c clients.Client) gen.Client {
	refs := func(rs []clients.Ref) []gen.Ref {
		out := make([]gen.Ref, len(rs))
		for i, r := range rs {
			out[i] = gen.Ref{Id: r.ID, Name: r.Name}
		}
		return out
	}
	return gen.Client{
		Id: c.ID, Name: c.Name, ContractNo: c.ContractNo, ContractStart: apiDatePtr(c.ContractStart),
		ContractEnd: apiDatePtr(c.ContractEnd), PicName: c.PicName, PicEmail: c.PicEmail,
		Projects: refs(c.Projects), RequesterCount: c.RequesterCount,
		Agents: refs(c.Agents), BusinessHours: apiHours(c.Hours), OwnBusinessHours: c.OwnHours, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func (s *server) ListClientRequesters(ctx context.Context, req gen.ListClientRequestersRequestObject) (gen.ListClientRequestersResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapAgentApp)
	if err != nil {
		return nil, err
	}
	list, err := s.clients.Requesters(ctx, p, req.ClientId, req.Params.IncludeSuspended != nil && *req.Params.IncludeSuspended)
	if err != nil {
		return nil, err
	}
	out := make(gen.ListClientRequesters200JSONResponse, len(list))
	for i, r := range list {
		out[i] = apiRequester(r)
	}
	return out, nil
}

// CreateClientRequester invites a requester to a client (administrators).
func (s *server) CreateClientRequester(ctx context.Context, req gen.CreateClientRequesterRequestObject) (gen.CreateClientRequesterResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapUsersManage)
	if err != nil {
		return nil, err
	}
	in := clients.RequesterInput{Name: req.Body.Name, Email: req.Body.Email, JobTitle: req.Body.JobTitle}
	if req.Body.ProjectIds != nil {
		in.ProjectIDs = *req.Body.ProjectIds
	}
	r, err := s.clients.InviteRequester(ctx, p, req.ClientId, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateClientRequester201JSONResponse(apiRequester(r)), nil
}

// SetRequesterProjects replaces which of the client's projects a requester reports on
// (administrators).
func (s *server) SetRequesterProjects(ctx context.Context, req gen.SetRequesterProjectsRequestObject) (gen.SetRequesterProjectsResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapUsersManage)
	if err != nil {
		return nil, err
	}
	r, err := s.clients.SetRequesterProjects(ctx, p, req.ClientId, req.UserId, req.Body.ProjectIds)
	if err != nil {
		return nil, err
	}
	return gen.SetRequesterProjects200JSONResponse(apiRequester(r)), nil
}

func (s *server) ListClientAssignees(ctx context.Context, req gen.ListClientAssigneesRequestObject) (gen.ListClientAssigneesResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapAgentApp)
	if err != nil {
		return nil, err
	}
	list, err := s.clients.Assignees(ctx, p, req.ClientId)
	if err != nil {
		return nil, err
	}
	out := make(gen.ListClientAssignees200JSONResponse, len(list))
	for i, a := range list {
		out[i] = gen.Assignee{Id: a.ID, Name: a.Name, Role: gen.Role(a.Role), JobTitle: a.JobTitle, OpenTicketCount: a.OpenTickets}
	}
	return out, nil
}

func apiRequester(r clients.Requester) gen.Requester {
	return gen.Requester{
		Id: r.ID, Name: r.Name, Email: r.Email, JobTitle: r.JobTitle, Status: gen.UserStatus(r.Status), ProjectIds: r.ProjectIDs,
	}
}
