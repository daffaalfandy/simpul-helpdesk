package tickets

import (
	"context"
	"strings"
	"time"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/audit"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/auth"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/ticket"
)

// Audit actions of a hold. The SLA engine replays them like status changes.
const (
	ActionSLAHeld    = "ticket.sla_held"
	ActionSLAResumed = "ticket.sla_resumed"

	// causeResolved marks a hold that ended because the ticket was resolved or closed, not by a person.
	causeResolved = "resolved"
)

// SLAHold is a hold in progress: both SLA clocks are stopped until someone resumes them.
type SLAHold struct {
	Since  time.Time
	By     *string // who put it on hold
	Reason *string // why, when staff did; the client sees it
}

// HoldSLA stops both of an open ticket's SLA clocks until someone resumes them. The client's
// people and the vendor's staff both may (owner, 29 Dec). Staff say why, and the client sees it,
// so the vendor never stops its own clock quietly. Requesters give no reason: an audit entry can't
// be erased, so it never holds text a client wrote.
func (s *Service) HoldSLA(ctx context.Context, p *auth.Principal, key, reason string) (Ticket, error) {
	reason = strings.TrimSpace(reason)
	return s.holdAction(ctx, p, key, func(tx store.Tx, row db.GetTicketForUpdateRow, staff bool, cs *changeSet) error {
		switch {
		case staff && (reason == "" || len([]rune(reason)) > MaxReasonLen):
			return apperr.Invalid(apperr.CodeReasonRequired, "Give a reason", "The client sees it.")
		case !staff && reason != "":
			return apperr.InvalidRequest("reason")
		case !ticket.Status(row.Status).IsOpen():
			return apperr.Conflict(apperr.CodeSLAHoldNotAllowed, "This ticket's SLA can't be put on hold",
				"Only an open ticket's SLA clocks are running.")
		case row.SlaHeldSince != nil:
			return apperr.Conflict(apperr.CodeSLAAlreadyOnHold, "This ticket's SLA is already on hold", "")
		}
		if err := tx.Q.HoldTicketSLA(ctx, row.ID); err != nil {
			return err
		}
		e := p.AuditActor().Entry(ActionSLAHeld, TargetTicket, &row.ID, nil)
		e.Reason = reason
		return cs.write(ctx, tx.Q, e)
	})
}

// ResumeSLA ends a hold. The clocks run again unless the ticket's status pauses them.
func (s *Service) ResumeSLA(ctx context.Context, p *auth.Principal, key string) (Ticket, error) {
	return s.holdAction(ctx, p, key, func(tx store.Tx, _ db.GetTicketForUpdateRow, _ bool, cs *changeSet) error {
		n, err := tx.Q.EndTicketSLAHold(ctx, cs.ticketID)
		if err != nil {
			return err
		}
		if n == 0 {
			return apperr.Conflict(apperr.CodeSLANotOnHold, "This ticket's SLA isn't on hold", "Someone may have resumed it already.")
		}
		return cs.write(ctx, tx.Q, p.AuditActor().Entry(ActionSLAResumed, TargetTicket, &cs.ticketID, nil))
	})
}

// holdAction runs fn on a ticket the user may see, whichever side they are on.
func (s *Service) holdAction(ctx context.Context, p *auth.Principal, key string,
	fn func(tx store.Tx, row db.GetTicketForUpdateRow, staff bool, cs *changeSet) error) (Ticket, error) {
	a, err := accessFor(p)
	if err != nil {
		return Ticket{}, err
	}
	run := s.clientAction
	if a.staff {
		run = s.agentAction
	}
	if err := run(ctx, p, key, func(tx store.Tx, row db.GetTicketForUpdateRow, cs *changeSet) error {
		return fn(tx, row, a.staff, cs)
	}); err != nil {
		return Ticket{}, err
	}
	return s.Get(ctx, p, key)
}

// endHold ends a hold the ticket is resolved or closed with, and says so in its log: a reopened ticket's
// clocks start running again.
func endHold(ctx context.Context, q *db.Queries, cs *changeSet, actor audit.Actor) error {
	n, err := q.EndTicketSLAHold(ctx, cs.ticketID)
	if err != nil || n == 0 {
		return err
	}
	return cs.write(ctx, q, actor.Entry(ActionSLAResumed, TargetTicket, &cs.ticketID, map[string]any{dataCause: causeResolved}))
}

// currentHold is the hold the ticket is on, read from its audit entries, oldest first; nil
// without one.
func currentHold(since *time.Time, rows []db.ListAuditByTargetRow) *SLAHold {
	if since == nil {
		return nil
	}
	h := &SLAHold{Since: *since}
	for _, r := range rows {
		if r.Action == ActionSLAHeld {
			h.By, h.Reason = r.ActorName, r.Reason
		}
	}
	return h
}
