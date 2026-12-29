// Package clients manages the organisations the vendor supports and the agents who work them.
// It is the one place that decides which clients a user may see.
package clients

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/audit"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/auth"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/calendar"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
)

// Audit actions and target type written by this package.
const (
	ActionCreated       = "client.created"
	ActionUpdated       = "client.updated"
	ActionDeleted       = "client.deleted"
	ActionAgentsUpdated = "client.agents_updated"

	TargetClient = "client"
)

const (
	dataName          = "name"
	dataContractNo    = "contract_no"
	dataContractStart = "contract_start"
	dataContractEnd   = "contract_end"
	dataPicName       = "pic_name"
	dataPicEmail      = "pic_email"
	dataAdded         = "added"
	dataRemoved       = "removed"
)

// Field limits, matching the database CHECK constraints.
const (
	MaxNameLen       = 200
	MaxContractNoLen = 100
	emailAt          = "@"
)

const (
	constraintName     = "clients_name_key"
	constraintUserFK   = "users_client_id_fkey"
	constraintTicketFK = "tickets_client_id_fkey"
)

type Ref struct {
	ID   uuid.UUID
	Name string
}

type Client struct {
	ID             uuid.UUID
	Name           string
	ContractNo     *string
	ContractStart  *calendar.Date
	ContractEnd    *calendar.Date
	PicName        *string
	PicEmail       *string
	Projects       []Ref // by name
	RequesterCount int
	Agents         []Ref
	Hours          sla.Hours // the working hours its tickets run on
	OwnHours       bool      // Hours are the client's own, not the organization's
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type Input struct {
	Name          string
	ContractNo    *string
	ContractStart *calendar.Date
	ContractEnd   *calendar.Date
	PicName       *string
	PicEmail      *string
}

type Service struct {
	store   *store.Store
	inviter Inviter
}

// Inviter emails a new user the link to set their password, from inside the transaction that
// created them (auth.Service).
type Inviter interface {
	QueueInvite(ctx context.Context, tx store.Tx, orgID, userID uuid.UUID, by *uuid.UUID) error
}

func NewService(st *store.Store, inviter Inviter) *Service {
	return &Service{store: st, inviter: inviter}
}

// AgentScope returns the agent filter for p: nil when p sees every client. Anything scoped by
// client (projects, tickets) filters on it the same way.
func AgentScope(p *auth.Principal) *uuid.UUID {
	if auth.Can(p.Role, auth.CapClientsViewAll) {
		return nil
	}
	id := p.UserID
	return &id
}

// List returns the clients p may see, by name.
func (s *Service) List(ctx context.Context, p *auth.Principal) ([]Client, error) {
	q := s.store.Q()
	rows, err := q.ListClients(ctx, db.ListClientsParams{OrganizationID: p.OrganizationID, AgentID: AgentScope(p)})
	if err != nil {
		return nil, err
	}
	agents, err := agentsByClient(ctx, q, p.OrganizationID, nil)
	if err != nil {
		return nil, err
	}
	projects, err := projectsByClient(ctx, q, p.OrganizationID, nil)
	if err != nil {
		return nil, err
	}
	hours, err := sla.LoadOrgHours(ctx, q, p.OrganizationID)
	if err != nil {
		return nil, err
	}
	out := make([]Client, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(db.GetClientRow(r), agents[r.ID], projects[r.ID], hours))
	}
	return out, nil
}

// Get returns one client, or 404 if p may not see it.
func (s *Service) Get(ctx context.Context, p *auth.Principal, id uuid.UUID) (Client, error) {
	return get(ctx, s.store.Q(), p.OrganizationID, id, AgentScope(p))
}

func (s *Service) Create(ctx context.Context, actor audit.Actor, orgID uuid.UUID, in Input) (Client, error) {
	in, err := normalize(in)
	if err != nil {
		return Client{}, err
	}
	var id uuid.UUID
	err = s.store.Tx(ctx, func(tx store.Tx) error {
		if id, err = tx.Q.CreateClient(ctx, db.CreateClientParams{
			OrganizationID: orgID, Name: in.Name, ContractNo: in.ContractNo, ContractStart: in.ContractStart,
			ContractEnd: in.ContractEnd, PicName: in.PicName, PicEmail: in.PicEmail,
		}); err != nil {
			return err
		}
		return audit.Write(ctx, tx.Q, actor.Entry(ActionCreated, TargetClient, &id, map[string]any{dataName: in.Name}))
	})
	if err != nil {
		return Client{}, clientError(err)
	}
	return get(ctx, s.store.Q(), orgID, id, nil)
}

func (s *Service) Update(ctx context.Context, actor audit.Actor, orgID, id uuid.UUID, in Input) (Client, error) {
	in, err := normalize(in)
	if err != nil {
		return Client{}, err
	}
	err = s.store.Tx(ctx, func(tx store.Tx) error {
		old, err := tx.Q.GetClientForUpdate(ctx, db.GetClientForUpdateParams{ID: id, OrganizationID: orgID})
		if err != nil {
			return notFound(err)
		}
		if err := tx.Q.UpdateClient(ctx, db.UpdateClientParams{
			ID: id, OrganizationID: orgID, Name: in.Name, ContractNo: in.ContractNo, ContractStart: in.ContractStart,
			ContractEnd: in.ContractEnd, PicName: in.PicName, PicEmail: in.PicEmail,
		}); err != nil {
			return err
		}
		changes := audit.Changes{}
		audit.Track(changes, dataName, old.Name, in.Name)
		audit.TrackPtr(changes, dataContractNo, old.ContractNo, in.ContractNo)
		audit.TrackPtr(changes, dataContractStart, old.ContractStart, in.ContractStart)
		audit.TrackPtr(changes, dataContractEnd, old.ContractEnd, in.ContractEnd)
		audit.TrackPtr(changes, dataPicName, old.PicName, in.PicName)
		audit.TrackPtr(changes, dataPicEmail, old.PicEmail, in.PicEmail)
		return audit.Write(ctx, tx.Q, actor.Entry(ActionUpdated, TargetClient, &id, changes))
	})
	if err != nil {
		return Client{}, clientError(err)
	}
	return get(ctx, s.store.Q(), orgID, id, nil)
}

// Delete removes a client that has no requesters and no tickets.
func (s *Service) Delete(ctx context.Context, actor audit.Actor, orgID, id uuid.UUID) error {
	err := s.store.Tx(ctx, func(tx store.Tx) error {
		old, err := tx.Q.GetClientForUpdate(ctx, db.GetClientForUpdateParams{ID: id, OrganizationID: orgID})
		if err != nil {
			return notFound(err)
		}
		if n, err := tx.Q.CountClientTickets(ctx, id); err != nil {
			return err
		} else if n > 0 {
			return errHasTickets()
		}
		if n, err := tx.Q.CountClientUsers(ctx, &id); err != nil {
			return err
		} else if n > 0 {
			return errHasRequesters()
		}
		if err := tx.Q.DeleteClient(ctx, db.DeleteClientParams{ID: id, OrganizationID: orgID}); err != nil {
			return err
		}
		return audit.Write(ctx, tx.Q, actor.Entry(ActionDeleted, TargetClient, &id, map[string]any{dataName: old.Name}))
	})
	return clientError(err)
}

// SetAgents replaces the agents assigned to a client. Every user must be an active agent of the
// client's organization.
func (s *Service) SetAgents(ctx context.Context, actor audit.Actor, orgID, id uuid.UUID, userIDs []uuid.UUID) (Client, error) {
	ids := slices.Clone(userIDs)
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	ids = slices.Compact(ids)
	err := s.store.Tx(ctx, func(tx store.Tx) error {
		if _, err := tx.Q.GetClientForUpdate(ctx, db.GetClientForUpdateParams{ID: id, OrganizationID: orgID}); err != nil {
			return notFound(err)
		}
		n, err := tx.Q.CountActiveAgentMembers(ctx, db.CountActiveAgentMembersParams{
			OrganizationID: orgID, Ids: ids, AgentRole: string(auth.RoleAgent), Status: string(auth.UserStatusActive),
		})
		if err != nil {
			return err
		}
		if int(n) != len(ids) {
			return apperr.Invalid(apperr.CodeInvalidAgent, "Only active agents can be assigned to a client", "")
		}
		old, err := tx.Q.ListClientAgentIDs(ctx, id)
		if err != nil {
			return err
		}
		if err := tx.Q.DeleteClientAgents(ctx, id); err != nil {
			return err
		}
		if err := tx.Q.InsertClientAgents(ctx, db.InsertClientAgentsParams{OrganizationID: orgID, ClientID: id, UserIds: ids}); err != nil {
			return err
		}
		added, removed := diff(old, ids)
		if len(added) == 0 && len(removed) == 0 {
			return nil
		}
		return audit.Write(ctx, tx.Q, actor.Entry(ActionAgentsUpdated, TargetClient, &id, map[string]any{
			dataAdded: added, dataRemoved: removed,
		}))
	})
	if err != nil {
		return Client{}, err
	}
	return get(ctx, s.store.Q(), orgID, id, nil)
}

func get(ctx context.Context, q *db.Queries, orgID, id uuid.UUID, agentID *uuid.UUID) (Client, error) {
	r, err := q.GetClient(ctx, db.GetClientParams{ID: id, OrganizationID: orgID, AgentID: agentID})
	if err != nil {
		return Client{}, notFound(err)
	}
	agents, err := agentsByClient(ctx, q, orgID, &id)
	if err != nil {
		return Client{}, err
	}
	projects, err := projectsByClient(ctx, q, orgID, &id)
	if err != nil {
		return Client{}, err
	}
	hours, err := sla.LoadOrgHours(ctx, q, orgID)
	if err != nil {
		return Client{}, err
	}
	return fromRow(r, agents[id], projects[id], hours), nil
}

func agentsByClient(ctx context.Context, q *db.Queries, orgID uuid.UUID, clientID *uuid.UUID) (map[uuid.UUID][]Ref, error) {
	rows, err := q.ListClientAgents(ctx, db.ListClientAgentsParams{OrganizationID: orgID, ClientID: clientID})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]Ref)
	for _, r := range rows {
		out[r.ClientID] = append(out[r.ClientID], Ref{ID: r.ID, Name: r.Name})
	}
	return out, nil
}

func projectsByClient(ctx context.Context, q *db.Queries, orgID uuid.UUID, clientID *uuid.UUID) (map[uuid.UUID][]Ref, error) {
	rows, err := q.ListClientProjects(ctx, db.ListClientProjectsParams{OrganizationID: orgID, ClientID: clientID})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]Ref)
	for _, r := range rows {
		out[r.ClientID] = append(out[r.ClientID], Ref{ID: r.ID, Name: r.Name})
	}
	return out, nil
}

func fromRow(r db.GetClientRow, agents, projects []Ref, orgHours sla.OrgHours) Client {
	if agents == nil {
		agents = []Ref{}
	}
	if projects == nil {
		projects = []Ref{}
	}
	hours, own := orgHours.For(r.ID)
	return Client{
		ID: r.ID, Name: r.Name, ContractNo: r.ContractNo, ContractStart: r.ContractStart,
		ContractEnd: r.ContractEnd, PicName: r.PicName, PicEmail: r.PicEmail, Projects: projects,
		RequesterCount: int(r.RequesterCount), Agents: agents, Hours: hours, OwnHours: own, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// normalize trims text, turns blanks into "not set" and checks the fields.
func normalize(in Input) (Input, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.ContractNo = trimmed(in.ContractNo)
	in.PicName = trimmed(in.PicName)
	if e := trimmed(in.PicEmail); e != nil {
		lower := strings.ToLower(*e)
		in.PicEmail = &lower
	} else {
		in.PicEmail = nil
	}
	switch {
	case in.Name == "" || len([]rune(in.Name)) > MaxNameLen:
		return in, apperr.Invalid(apperr.CodeInvalidName, "Enter the client's name", "")
	case in.ContractNo != nil && len([]rune(*in.ContractNo)) > MaxContractNoLen:
		return in, apperr.Invalid(apperr.CodeInvalidRequest, "The contract number is too long", "")
	case in.PicName != nil && len([]rune(*in.PicName)) > MaxNameLen:
		return in, apperr.Invalid(apperr.CodeInvalidName, "The PIC name is too long", "")
	case in.PicEmail != nil && strings.Index(*in.PicEmail, emailAt) < 1:
		return in, apperr.Invalid(apperr.CodeInvalidEmail, "Enter a valid PIC email address", "")
	case in.ContractStart != nil && in.ContractEnd != nil && in.ContractEnd.Before(*in.ContractStart):
		return in, apperr.Invalid(apperr.CodeInvalidContractPeriod, "The contract can't end before it starts", "")
	}
	return in, nil
}

func trimmed(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

// diff returns the IDs only in next (added) and only in prev (removed).
func diff(prev, next []uuid.UUID) (added, removed []uuid.UUID) {
	added, removed = []uuid.UUID{}, []uuid.UUID{}
	for _, id := range next {
		if !slices.Contains(prev, id) {
			added = append(added, id)
		}
	}
	for _, id := range prev {
		if !slices.Contains(next, id) {
			removed = append(removed, id)
		}
	}
	return added, removed
}

func clientError(err error) error {
	switch {
	case err == nil:
		return nil
	case store.IsViolation(err, store.SQLStateUniqueViolation, constraintName):
		return apperr.Conflict(apperr.CodeClientNameTaken, "A client with this name already exists", "")
	case store.IsViolation(err, store.SQLStateRestrictViolation, constraintTicketFK):
		return errHasTickets()
	case store.IsViolation(err, store.SQLStateRestrictViolation, constraintUserFK):
		return errHasRequesters()
	}
	return err
}

func errHasRequesters() error {
	return apperr.Conflict(apperr.CodeClientInUse, "This client still has requesters", "Remove or move them first.")
}

func errHasTickets() error {
	return apperr.Conflict(apperr.CodeClientInUse, "This client has tickets", "Clients with tickets are kept for the record.")
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound()
	}
	return err
}
