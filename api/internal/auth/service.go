// Package auth handles passwords, sessions, password resets and role checks.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/audit"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/reqinfo"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
)

// Audit actions written by this package.
const (
	ActionLogin                  = "auth.login"
	ActionLogout                 = "auth.logout"
	ActionPasswordResetRequested = "auth.password_reset_requested"
	ActionPasswordReset          = "auth.password_reset"
	ActionUserCreated            = "user.created"
	ActionUserInvited            = "user.invited"
	ActionInviteSent             = "user.invite_sent"
	ActionInviteAccepted         = "user.invite_accepted"
	ActionRoleChanged            = "user.role_changed"
	ActionUserSuspended          = "user.suspended"
	ActionUserReactivated        = "user.reactivated"
	ActionMemberAdded            = "user.member_added"
	ActionMemberRemoved          = "user.member_removed"
	ActionProjectsChanged        = "user.projects_changed"

	TargetUser    = "user"
	auditDataRole = "role"
)

// Default session and rate-limit settings.
const (
	DefaultSessionIdle     = 7 * 24 * time.Hour
	DefaultSessionAbsolute = 30 * 24 * time.Hour
	DefaultTouchInterval   = 5 * time.Minute
	DefaultLoginWindow     = 15 * time.Minute
	// Wrong passwords for one email in a LoginWindow: from one address, from every address
	// together, and in a browser where its owner signed in before (see browser.go). The last one
	// is counted apart, so the first two never lock the owner out there.
	DefaultMaxFailuresPerEmail     = 5
	DefaultMaxFailuresPerEmailWide = 30
	DefaultMaxFailuresPerBrowser   = 10
	DefaultMaxFailuresPerIP        = 20
	DefaultResetWindow             = time.Hour
	DefaultMaxResetsPerEmail       = 3
	DefaultResetTokenTTL           = time.Hour

	// SignInFailureRetention is how long failed sign-ins are kept (owner, 28 Dec).
	SignInFailureRetention = 90 * 24 * time.Hour
	// loginAttemptRetention is how long attempt rows are kept before pruning.
	loginAttemptRetention = 24 * time.Hour
	// minRetryAfter is the smallest Retry-After sent with a 429.
	minRetryAfter = time.Second
	// emailAt is the character every email address must contain.
	emailAt = "@"
)

// Options tune sessions and rate limits.
type Options struct {
	SessionIdle     time.Duration // session ends after this long without activity
	SessionAbsolute time.Duration // session ends this long after sign-in, regardless of activity
	TouchInterval   time.Duration // how often last_seen_at is refreshed
	LoginWindow     time.Duration
	// MaxFailuresPerEmail is per email and address; MaxFailuresPerEmailWide per email.
	MaxFailuresPerEmail     int
	MaxFailuresPerEmailWide int
	MaxFailuresPerBrowser   int
	MaxFailuresPerIP        int
	// BrowserKey signs known-browser cookies (BrowserKey). Empty: a random one, so they stop
	// being recognised when the process ends.
	BrowserKey        []byte
	ResetWindow       time.Duration
	MaxResetsPerEmail int
	ResetTokenTTL     time.Duration
}

// DefaultOptions are the production defaults.
func DefaultOptions() Options {
	return Options{
		SessionIdle:             DefaultSessionIdle,
		SessionAbsolute:         DefaultSessionAbsolute,
		TouchInterval:           DefaultTouchInterval,
		LoginWindow:             DefaultLoginWindow,
		MaxFailuresPerEmail:     DefaultMaxFailuresPerEmail,
		MaxFailuresPerEmailWide: DefaultMaxFailuresPerEmailWide,
		MaxFailuresPerBrowser:   DefaultMaxFailuresPerBrowser,
		MaxFailuresPerIP:        DefaultMaxFailuresPerIP,
		ResetWindow:             DefaultResetWindow,
		MaxResetsPerEmail:       DefaultMaxResetsPerEmail,
		ResetTokenTTL:           DefaultResetTokenTTL,
	}
}

// JobInserter enqueues background jobs inside a transaction (a River client).
type JobInserter interface {
	InsertTx(ctx context.Context, tx pgx.Tx, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

// Service implements sign-in, sessions and password resets.
type Service struct {
	store  *store.Store
	hasher *Hasher
	jobs   JobInserter
	opts   Options
	log    *slog.Logger
	now    func() time.Time
}

func NewService(st *store.Store, hasher *Hasher, jobs JobInserter, opts Options, log *slog.Logger) *Service {
	if len(opts.BrowserKey) == 0 {
		opts.BrowserKey = make([]byte, sha256.Size)
		_, _ = rand.Read(opts.BrowserKey) // never fails (crypto/rand)
	}
	return &Service{store: st, hasher: hasher, jobs: jobs, opts: opts, log: log, now: time.Now}
}

// NewSession is a freshly issued session token.
type NewSession struct {
	Token string
	// CookieExpires is the absolute end of the session; the server also ends
	// it earlier after SessionIdle without activity.
	CookieExpires time.Time
	// Browser is the known-browser cookie's new value (see browser.go).
	Browser string
}

// Login checks credentials and starts a session.
func (s *Service) Login(ctx context.Context, email, password string) (*Principal, NewSession, error) {
	email = NormalizeEmail(email)
	info := reqinfo.From(ctx)

	// The attempt is recorded before the password is checked and dropped again only on success,
	// so parallel guesses are counted one by one instead of all passing an empty count.
	reserved, err := s.reserveAttempts(ctx, s.loginLimits(email, info))
	if err != nil {
		return nil, NewSession{}, err
	}

	user, err := s.store.Q().GetUserByEmail(ctx, email)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, NewSession{}, err
	}
	found := err == nil
	if !found || user.PasswordHash == nil || !IsActive(user.Status) {
		s.hasher.VerifyDummy(ctx, password)
		var known *uuid.UUID
		if found {
			known = &user.ID
		}
		return nil, NewSession{}, s.loginFailed(ctx, known)
	}
	ok, rehash, err := s.hasher.Verify(ctx, password, *user.PasswordHash)
	if err != nil && !errors.Is(err, ErrMalformedHash) {
		return nil, NewSession{}, err
	}
	if !ok {
		return nil, NewSession{}, s.loginFailed(ctx, &user.ID)
	}

	var newHash string
	if rehash {
		if newHash, err = s.hasher.Hash(ctx, password); err != nil {
			return nil, NewSession{}, err
		}
	}
	p := &Principal{
		UserID: user.ID, Email: user.Email, Name: user.Name,
		JobTitle: user.JobTitle, ClientID: user.ClientID, ClientName: user.ClientName,
	}
	if err := resolveOrganization(ctx, s.store.Q(), p, account{
		role: Role(user.Role), clientOrg: user.ClientOrganizationID, lastOrg: user.LastOrganizationID,
	}); err != nil {
		return nil, NewSession{}, err
	}
	var sess NewSession
	err = s.store.Tx(ctx, func(tx store.Tx) error {
		if newHash != "" {
			if err := tx.Q.UpdateUserPasswordHash(ctx, db.UpdateUserPasswordHashParams{ID: user.ID, PasswordHash: &newHash}); err != nil {
				return err
			}
		}
		// Only this address's failures are forgotten: the owner signing in must not hand
		// strangers elsewhere a fresh set of guesses.
		if err := tx.Q.ClearLoginAttempts(ctx, loginPairKey(email, info.IP)); err != nil {
			return err
		}
		for _, id := range reserved {
			if err := tx.Q.DeleteLoginAttempt(ctx, id); err != nil {
				return err
			}
		}
		sess, err = s.startSession(ctx, tx, p, info)
		return err
	})
	if err != nil {
		return nil, NewSession{}, err
	}
	return p, sess, nil
}

// loginLimits are the limits a sign-in for email counts against: a known browser's own, or the
// ones strangers share. A known browser skips the address limit too: people behind one address
// (an office, a mobile network) don't block each other there.
func (s *Service) loginLimits(email string, info reqinfo.Info) []rateLimit {
	if key := s.browserLimitKey(email, info.Browser); key != "" {
		return []rateLimit{{key, s.opts.MaxFailuresPerBrowser, s.opts.LoginWindow}}
	}
	limits := []rateLimit{
		{loginPairKey(email, info.IP), s.opts.MaxFailuresPerEmail, s.opts.LoginWindow},
		{hashedKey(keyPrefixLoginEmail, email), s.opts.MaxFailuresPerEmailWide, s.opts.LoginWindow},
	}
	if ipKey := ipLimitKey(keyPrefixLoginIP, info.IP); ipKey != "" {
		limits = append(limits, rateLimit{ipKey, s.opts.MaxFailuresPerIP, s.opts.LoginWindow})
	}
	return limits
}

// startSession signs p in inside tx: a new session row, the last sign-in time and the audit
// entry. Sign-in, an accepted invite and first-run setup all start sessions this way.
func (s *Service) startSession(ctx context.Context, tx store.Tx, p *Principal, info reqinfo.Info) (NewSession, error) {
	raw, tokenHash, err := NewToken()
	if err != nil {
		return NewSession{}, err
	}
	now := s.now()
	id, err := tx.Q.CreateSession(ctx, db.CreateSessionParams{
		TokenHash: tokenHash,
		UserID:    p.UserID,
		ExpiresAt: now.Add(min(s.opts.SessionIdle, s.opts.SessionAbsolute)),
		Ip:        ipPtr(info),
		UserAgent: strPtr(info.UserAgent),
	})
	if err != nil {
		return NewSession{}, err
	}
	p.SessionID = id
	if err := tx.Q.TouchUserLogin(ctx, p.UserID); err != nil {
		return NewSession{}, err
	}
	if err := audit.Write(ctx, tx.Q, audit.Entry{
		ActorUserID: &p.UserID, ActorName: p.Name, Action: ActionLogin, TargetType: TargetUser, TargetID: &p.UserID,
	}); err != nil {
		return NewSession{}, err
	}
	return NewSession{
		Token: raw, CookieExpires: now.Add(s.opts.SessionAbsolute), Browser: s.newBrowserToken(NormalizeEmail(p.Email)),
	}, nil
}

// loginFailed records a refused sign-in, for looking into an attack later. It isn't an audit
// entry: anyone can cause one, it holds their address, and the audit log is for good. The attempt
// itself was counted by reserveAttempts.
func (s *Service) loginFailed(ctx context.Context, userID *uuid.UUID) error {
	info := reqinfo.From(ctx)
	if err := s.store.Q().InsertSignInFailure(ctx, db.InsertSignInFailureParams{
		UserID: userID, Ip: ipPtr(info), RequestID: strPtr(info.RequestID),
	}); err != nil {
		return err
	}
	return apperr.InvalidCredentials()
}

// rateLimit allows max attempts per key within window.
type rateLimit struct {
	key    string
	max    int
	window time.Duration
}

// reserveAttempts records one attempt against every key, unless a key is already at its limit:
// then nothing is recorded and the answer is rate_limited. Each key is counted and recorded
// under its own lock, so parallel requests can't all pass the count before any is recorded.
// It returns the recorded attempts, for the caller to drop if the attempt succeeds.
func (s *Service) reserveAttempts(ctx context.Context, limits []rateLimit) ([]int64, error) {
	sorted := slices.SortedFunc(slices.Values(limits), func(a, b rateLimit) int { return strings.Compare(a.key, b.key) })
	var ids []int64
	err := s.store.Tx(ctx, func(tx store.Tx) error {
		ids = ids[:0]
		for _, l := range sorted {
			if err := store.LockKey(ctx, tx, store.LockClassRateLimit, l.key); err != nil {
				return err
			}
		}
		for _, l := range sorted {
			if err := s.limitReached(ctx, tx.Q, l); err != nil {
				return err
			}
		}
		for _, l := range sorted {
			id, err := tx.Q.ReserveLoginAttempt(ctx, l.key)
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	})
	return ids, err
}

func (s *Service) checkLimit(ctx context.Context, key string, limit int, window time.Duration) error {
	return s.limitReached(ctx, s.store.Q(), rateLimit{key, limit, window})
}

// limitReached answers rate_limited when l's key already has l.max attempts in its window.
func (s *Service) limitReached(ctx context.Context, q *db.Queries, l rateLimit) error {
	now := s.now()
	stats, err := q.LoginAttemptStats(ctx, db.LoginAttemptStatsParams{Key: l.key, Since: now.Add(-l.window)})
	if err != nil {
		return err
	}
	if int(stats.Attempts) < l.max {
		return nil
	}
	return apperr.RateLimited(max(stats.Oldest.Add(l.window).Sub(now), minRetryAfter))
}

// refuseToken counts a wrong or spent link against the caller's address (limitKey; "" when the
// address is unknown) and answers invalid_token.
func (s *Service) refuseToken(ctx context.Context, limitKey string) error {
	if limitKey != "" {
		if err := s.store.Q().RecordLoginAttempt(ctx, limitKey); err != nil {
			return err
		}
	}
	return apperr.InvalidToken()
}

// Authenticate resolves a session token to the signed-in user, working in the organization
// requested (nil: their last one).
func (s *Service) Authenticate(ctx context.Context, token string, requested *uuid.UUID) (*Principal, error) {
	if token == "" {
		return nil, apperr.Unauthenticated()
	}
	row, err := s.store.Q().GetSessionPrincipal(ctx, HashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.Unauthenticated()
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	if !now.Before(row.ExpiresAt) || !IsActive(row.Status) || row.SessionCreatedAt.Before(row.PasswordChangedAt) {
		if err := s.store.Q().DeleteSession(ctx, row.SessionID); err != nil {
			s.log.WarnContext(ctx, "delete stale session", "err", err)
		}
		return nil, apperr.Unauthenticated()
	}
	if now.Sub(row.LastSeenAt) >= s.opts.TouchInterval {
		expires := now.Add(s.opts.SessionIdle)
		if absolute := row.SessionCreatedAt.Add(s.opts.SessionAbsolute); absolute.Before(expires) {
			expires = absolute
		}
		if err := s.store.Q().TouchSession(ctx, db.TouchSessionParams{ID: row.SessionID, ExpiresAt: expires}); err != nil {
			s.log.WarnContext(ctx, "touch session", "err", err)
		}
	}
	p := &Principal{
		SessionID: row.SessionID, UserID: row.UserID, Email: row.Email, Name: row.Name,
		JobTitle: row.JobTitle, ClientID: row.ClientID, ClientName: row.ClientName,
	}
	if err := resolveOrganization(ctx, s.store.Q(), p, account{
		role: Role(row.Role), clientOrg: row.ClientOrganizationID, lastOrg: row.LastOrganizationID, requestedOrgs: requested,
	}); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Service) Logout(ctx context.Context, p *Principal) error {
	return s.store.Tx(ctx, func(tx store.Tx) error {
		if err := tx.Q.DeleteSession(ctx, p.SessionID); err != nil {
			return err
		}
		return audit.Write(ctx, tx.Q, audit.Entry{
			ActorUserID: &p.UserID, ActorName: p.Name, Action: ActionLogout,
			TargetType: TargetUser, TargetID: &p.UserID,
		})
	})
}

// RequestPasswordReset queues a reset email if the address belongs to an active
// user. It reports success either way so callers can't probe for accounts.
func (s *Service) RequestPasswordReset(ctx context.Context, email string) error {
	email = NormalizeEmail(email)
	limits := []rateLimit{{hashedKey(keyPrefixReset, email), s.opts.MaxResetsPerEmail, s.opts.ResetWindow}}
	if ipKey := ipLimitKey(keyPrefixResetRequestIP, reqinfo.From(ctx).IP); ipKey != "" {
		limits = append(limits, rateLimit{ipKey, s.opts.MaxFailuresPerIP, s.opts.ResetWindow})
	}
	if _, err := s.reserveAttempts(ctx, limits); apperr.IsCode(err, apperr.CodeRateLimited) {
		return nil // silently drop; the response is the same
	} else if err != nil {
		return err
	}
	user, err := s.store.Q().GetUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !IsActive(user.Status)) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.store.Tx(ctx, func(tx store.Tx) error {
		if _, err := s.jobs.InsertTx(ctx, tx.PG, SendPasswordResetArgs{UserID: user.ID}, nil); err != nil {
			return fmt.Errorf("enqueue reset email: %w", err)
		}
		return audit.Write(ctx, tx.Q, audit.Entry{
			ActorKind: audit.ActorSystem, Action: ActionPasswordResetRequested,
			TargetType: TargetUser, TargetID: &user.ID, ActorName: user.Name,
		})
	})
}

// ResetPassword sets a new password using a reset token and ends all the user's sessions. It
// returns the known-browser cookie's value: whoever holds the link owns the account, so strangers'
// guesses can't keep them from signing in here next.
func (s *Service) ResetPassword(ctx context.Context, token, newPassword string) (string, error) {
	if err := ValidatePassword(newPassword, ""); err != nil {
		return "", err
	}
	if token == "" {
		return "", apperr.InvalidToken()
	}
	info := reqinfo.From(ctx)
	limitKey := ipLimitKey(keyPrefixResetIP, info.IP)
	if limitKey != "" {
		if err := s.checkLimit(ctx, limitKey, s.opts.MaxFailuresPerIP, s.opts.LoginWindow); err != nil {
			return "", err
		}
	}
	// The link is checked before the password is hashed, so made-up links cost no hashing.
	tokenHash, active := HashToken(token), string(UserStatusActive)
	account, err := s.store.Q().GetPasswordResetTokenUser(ctx, db.GetPasswordResetTokenUserParams{TokenHash: tokenHash, Active: active})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", s.refuseToken(ctx, limitKey)
	}
	if err != nil {
		return "", err
	}
	if err := ValidatePassword(newPassword, account.Email); err != nil {
		return "", err
	}
	hash, err := s.hasher.Hash(ctx, newPassword)
	if err != nil {
		return "", err
	}
	var email string
	err = s.store.Tx(ctx, func(tx store.Tx) error {
		userID, err := tx.Q.ConsumePasswordResetToken(ctx, db.ConsumePasswordResetTokenParams{TokenHash: tokenHash, Active: active})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.InvalidToken()
		}
		if err != nil {
			return err
		}
		user, err := tx.Q.GetUserByID(ctx, userID)
		if err != nil {
			return err
		}
		if err := tx.Q.SetUserPassword(ctx, db.SetUserPasswordParams{ID: userID, PasswordHash: &hash}); err != nil {
			return err
		}
		if err := tx.Q.InvalidateUserResetTokens(ctx, userID); err != nil {
			return err
		}
		if err := tx.Q.DeleteUserSessions(ctx, userID); err != nil {
			return err
		}
		// Someone locked out by wrong guesses can sign in with the new password at once.
		email = NormalizeEmail(user.Email)
		for _, key := range []string{hashedKey(keyPrefixLoginEmail, email), loginPairKey(email, info.IP)} {
			if err := tx.Q.ClearLoginAttempts(ctx, key); err != nil {
				return err
			}
		}
		return audit.Write(ctx, tx.Q, audit.Entry{
			ActorUserID: &userID, Action: ActionPasswordReset, TargetType: TargetUser, TargetID: &userID,
		})
	})
	if apperr.IsCode(err, apperr.CodeInvalidToken) {
		return "", s.refuseToken(ctx, limitKey)
	}
	if err != nil {
		return "", err
	}
	return s.newBrowserToken(email), nil
}

type NewUser struct {
	Email      string
	Name       string
	Password   string
	Role       Role
	ClientName string // required for requesters
	JobTitle   string
	// OrganizationID is where a supervisor or agent works, and where a requester's client is.
	// Administrators work in every organization.
	OrganizationID uuid.UUID
}

// CreateUser adds a user (used by the CLI; invites come later).
func (s *Service) CreateUser(ctx context.Context, in NewUser) (uuid.UUID, error) {
	in.Email = NormalizeEmail(in.Email)
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case !strings.Contains(in.Email, emailAt):
		return uuid.Nil, apperr.Invalid(apperr.CodeInvalidEmail, "Enter a valid email address", "")
	case in.Name == "":
		return uuid.Nil, apperr.Invalid(apperr.CodeInvalidName, "Enter a name", "")
	case !in.Role.Valid():
		return uuid.Nil, apperr.Invalid(apperr.CodeInvalidRole, "Unknown role", string(in.Role))
	case in.Role == RoleRequester && in.ClientName == "":
		return uuid.Nil, apperr.Invalid(apperr.CodeClientRequired, "Requesters must belong to a client", "")
	case in.Role != RoleRequester && in.ClientName != "":
		return uuid.Nil, apperr.Invalid(apperr.CodeClientNotAllowed, "Only requesters belong to a client", "")
	}
	if err := ValidatePassword(in.Password, in.Email); err != nil {
		return uuid.Nil, err
	}
	hash, err := s.hasher.Hash(ctx, in.Password)
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	err = s.store.Tx(ctx, func(tx store.Tx) error {
		if in.Role != RoleAdmin && in.OrganizationID == uuid.Nil {
			return apperr.OrganizationRequired()
		}
		var clientID *uuid.UUID
		if in.ClientName != "" {
			c, err := tx.Q.GetClientByName(ctx, db.GetClientByNameParams{OrganizationID: in.OrganizationID, Name: in.ClientName})
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.Invalid(apperr.CodeClientNotFound, "No client with that name", in.ClientName)
			}
			if err != nil {
				return err
			}
			clientID = &c.ID
		}
		account := in.Role
		if slices.Contains(MemberRoles, in.Role) {
			account = RoleStaff
		}
		id, err = tx.Q.CreateUser(ctx, db.CreateUserParams{
			Email: in.Email, Name: in.Name, PasswordHash: &hash, Role: string(account),
			ClientID: clientID, JobTitle: strPtr(in.JobTitle),
		})
		if err != nil {
			return err
		}
		if account == RoleStaff {
			if err := tx.Q.UpsertMembership(ctx, db.UpsertMembershipParams{UserID: id, OrganizationID: in.OrganizationID, Role: string(in.Role)}); err != nil {
				return err
			}
		}
		// A requester from the command line reports on every project of their client.
		if clientID != nil {
			if err := tx.Q.LinkRequesterToClientProjects(ctx, db.LinkRequesterToClientProjectsParams{
				UserID: id, ClientID: *clientID, OrganizationID: in.OrganizationID,
			}); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx.Q, audit.Entry{
			ActorKind: audit.ActorSystem, ActorName: audit.ActorNameCLI, Action: ActionUserCreated,
			TargetType: TargetUser, TargetID: &id, Data: map[string]any{auditDataRole: in.Role},
		}); err != nil {
			return err
		}
		// The first administrator, from the CLI, closes first-run setup as the form would.
		if in.Role == RoleAdmin {
			return tx.Q.CompleteSetup(ctx)
		}
		return nil
	})
	return id, err
}

func ipPtr(info reqinfo.Info) *netip.Addr {
	if !info.IP.IsValid() {
		return nil
	}
	ip := info.IP
	return &ip
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
