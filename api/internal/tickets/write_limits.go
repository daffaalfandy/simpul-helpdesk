package tickets

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
)

// Every ticket and message emails people and stays for good, so nobody writes without end: not a
// script with a requester's session, nor an AI client with a write token. The limits are well
// above what a person does by hand. They count per organization, except uploads.
const (
	WriteWindow = time.Hour

	MaxRequesterTickets  = 30
	MaxRequesterMessages = 120
	MaxStaffTickets      = 300
	MaxStaffMessages     = 600
	MaxUploads           = 200

	minWriteRetryAfter = time.Second
)

// ticketRoom refuses another ticket from userID when they opened too many in the last WriteWindow. Like
// messageRoom it holds a lock on the person until tx ends, so parallel requests are counted one
// by one.
func (s *Service) ticketRoom(ctx context.Context, tx store.Tx, a access, userID uuid.UUID) error {
	if err := store.LockKey(ctx, tx, store.LockClassWrites, userID.String()); err != nil {
		return err
	}
	r, err := tx.Q.RecentTickets(ctx, db.RecentTicketsParams{OrganizationID: a.org, UserID: userID, Since: s.now().Add(-WriteWindow)})
	if err != nil {
		return err
	}
	return s.writeRoom(int(r.Made), r.Oldest, a.limit(MaxRequesterTickets, MaxStaffTickets))
}

// messageRoom is ticketRoom for replies, notes and rejected tests. Callers lock the ticket first:
// one order everywhere, so two requests of one person can't wait for each other.
func (s *Service) messageRoom(ctx context.Context, tx store.Tx, a access, userID uuid.UUID) error {
	if err := store.LockKey(ctx, tx, store.LockClassWrites, userID.String()); err != nil {
		return err
	}
	r, err := tx.Q.RecentMessages(ctx, db.RecentMessagesParams{OrganizationID: a.org, UserID: userID, Since: s.now().Add(-WriteWindow)})
	if err != nil {
		return err
	}
	return s.writeRoom(int(r.Made), r.Oldest, a.limit(MaxRequesterMessages, MaxStaffMessages))
}

func (a access) limit(requester, staff int) int {
	if a.staff {
		return staff
	}
	return requester
}

// writeRoom answers rate_limited when made is at the limit; oldest leaving the window makes room.
func (s *Service) writeRoom(made int, oldest time.Time, limit int) error {
	if made < limit {
		return nil
	}
	return &apperr.Error{
		Status: http.StatusTooManyRequests, Code: apperr.CodeRateLimited, Title: "That's a lot in a short time",
		Detail: "Wait a while, then try again.", RetryAfter: max(oldest.Add(WriteWindow).Sub(s.now()), minWriteRetryAfter),
	}
}
