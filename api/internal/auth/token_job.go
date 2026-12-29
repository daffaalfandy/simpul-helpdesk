package auth

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/mail"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/organization"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
)

const (
	JobKindTokenCreated        = "send_token_created"
	tokenCreatedJobMaxAttempts = 5

	// TokensPath is the web app page that lists and revokes a user's tokens.
	TokensPath = "account/mcp"
)

// SendTokenCreatedArgs queues the email that tells a user a token was made in their name. It
// holds what the email says, not the token's id, so it still goes out if the token is revoked
// first. The secret is never in it.
type SendTokenCreatedArgs struct {
	UserID         uuid.UUID   `json:"user_id"`
	OrganizationID uuid.UUID   `json:"organization_id"`
	Name           string      `json:"name"`
	Access         TokenAccess `json:"access"`
	ExpiresAt      time.Time   `json:"expires_at"`
}

func (SendTokenCreatedArgs) Kind() string { return JobKindTokenCreated }

func (SendTokenCreatedArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: tokenCreatedJobMaxAttempts}
}

// TokenCreatedEmailWorker sends it.
type TokenCreatedEmailWorker struct {
	river.WorkerDefaults[SendTokenCreatedArgs]
	store  *store.Store
	mailer mail.Sender
	appURL *url.URL
}

func NewTokenCreatedEmailWorker(st *store.Store, mailer mail.Sender, appURL *url.URL) *TokenCreatedEmailWorker {
	return &TokenCreatedEmailWorker{store: st, mailer: mailer, appURL: appURL}
}

func (w *TokenCreatedEmailWorker) Work(ctx context.Context, job *river.Job[SendTokenCreatedArgs]) error {
	q := w.store.Q()
	user, err := q.GetUserByID(ctx, job.Args.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	org, err := q.GetOrganization(ctx, job.Args.OrganizationID)
	if err != nil {
		return err
	}
	loc, err := sla.ParseLocation(org.Timezone)
	if err != nil {
		return err
	}
	l, err := organization.LanguageOf(ctx, q, user.ID, org.ID)
	if err != nil {
		return err
	}
	msg, err := mail.Render(l, mail.TemplateTokenCreated, user.Email, user.Name, mail.TokenCreatedData{
		Name: user.Name, OrgName: org.Name, LogoURL: organization.LogoURL(w.appURL, org),
		TokenName: job.Args.Name, CanWrite: job.Args.Access == TokenWrite,
		ExpiresOn: l.LongDate(job.Args.ExpiresAt.In(loc)), Link: w.appURL.JoinPath(TokensPath).String(),
	})
	if err != nil {
		return err
	}
	msg.Headers = mail.AutoReplyHeaders()
	if err := w.mailer.Send(ctx, msg); err != nil {
		return fmt.Errorf("send token email: %w", err)
	}
	return nil
}
