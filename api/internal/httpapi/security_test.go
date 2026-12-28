package httpapi_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/auth"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/httpapi/gen"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/notification"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/richtext"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testdb"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/tickets"
)

// Tests from the M10 security review.

// resetToken asks for a reset link for email and returns the token from the email.
func (e *env) resetToken(t *testing.T, email string) string {
	t.Helper()
	ctx := context.Background()
	before := len(e.mailer.Messages())
	if rec := e.do(request{method: http.MethodPost, path: apiBase + "/auth/password/forgot", body: gen.ForgotPasswordRequest{Email: email}}); rec.Code != http.StatusAccepted {
		t.Fatalf("forgot: %d %s", rec.Code, rec.Body)
	}
	var encoded []byte
	if err := e.st.Pool().QueryRow(ctx, `SELECT args FROM river_job WHERE kind = $1 ORDER BY id DESC LIMIT 1`,
		auth.JobKindPasswordReset).Scan(&encoded); err != nil {
		t.Fatal(err)
	}
	var args auth.SendPasswordResetArgs
	if err := json.Unmarshal(encoded, &args); err != nil {
		t.Fatal(err)
	}
	if err := e.worker.Work(ctx, &river.Job[auth.SendPasswordResetArgs]{Args: args}); err != nil {
		t.Fatal(err)
	}
	msgs := e.mailer.Messages()
	if len(msgs) != before+1 {
		t.Fatalf("no reset email for %s", email)
	}
	_, token, found := strings.Cut(msgs[len(msgs)-1].Text, auth.ResetTokenFragment)
	if !found {
		t.Fatal("no reset link in the email")
	}
	return strings.Fields(token)[0]
}

func (e *env) resetPassword(token, pw string) *httptest.ResponseRecorder {
	return e.do(request{method: http.MethodPost, path: apiBase + "/auth/password/reset", body: gen.ResetPasswordRequest{Token: token, Password: pw}})
}

// A burst of parallel guesses is counted one by one: only the limit's worth get an answer.
func TestParallelGuessesAreCountedOneByOne(t *testing.T) {
	e := newEnv(t)
	const guesses = 4 * auth.DefaultMaxFailuresPerEmail
	codes := make(chan int, guesses)
	var wg sync.WaitGroup
	for i := range guesses {
		wg.Go(func() { codes <- e.login(e.users[auth.RoleAgent], fmt.Sprintf("wrong-password-%d", i)).Code })
	}
	wg.Wait()
	close(codes)
	answered := 0
	for code := range codes {
		switch code {
		case http.StatusUnauthorized:
			answered++
		case http.StatusTooManyRequests:
		default:
			t.Fatalf("unexpected status %d", code)
		}
	}
	if answered != auth.DefaultMaxFailuresPerEmail {
		t.Fatalf("%d guesses were checked, want %d", answered, auth.DefaultMaxFailuresPerEmail)
	}
}

// A successful sign-in doesn't count against the address: a shared office address isn't locked
// out by its own colleagues signing in.
func TestSuccessfulSignInsDontCount(t *testing.T) {
	e := newEnv(t)
	for range auth.DefaultMaxFailuresPerIP + 1 {
		e.sessionFor(auth.RoleAgent)
	}
}

// Someone locked out by wrong guesses can sign in as soon as they reset their password.
func TestResetEndsLockout(t *testing.T) {
	e := newEnv(t)
	email := e.users[auth.RoleAgent]
	for range auth.DefaultMaxFailuresPerEmail {
		e.login(email, "wrong-password")
	}
	if rec := e.login(email, password); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("locked out: %d", rec.Code)
	}
	const newPassword = "brand-new-password"
	if rec := e.resetPassword(e.resetToken(t, email), newPassword); rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	if rec := e.login(email, newPassword); rec.Code != http.StatusOK {
		t.Fatalf("sign in after reset: %d %s", rec.Code, rec.Body)
	}
}

// Made-up reset links count against the caller's address (and are refused before any password
// is hashed).
func TestWrongResetLinksAreRateLimited(t *testing.T) {
	e := newEnv(t)
	madeUp := func() string {
		raw, _, _ := auth.NewToken()
		return raw
	}
	for range auth.DefaultMaxFailuresPerIP {
		expectProblem(t, e.resetPassword(madeUp(), "brand-new-password"), http.StatusBadRequest, apperr.CodeInvalidToken)
	}
	expectProblem(t, e.resetPassword(madeUp(), "brand-new-password"), http.StatusTooManyRequests, apperr.CodeRateLimited)
}

// Suspending someone voids their reset links, and a link never reactivates a suspended account.
func TestSuspensionVoidsResetLinks(t *testing.T) {
	te := newTicketEnv(t)
	email := te.users[auth.RoleAgent]
	token := te.resetToken(t, email)
	if rec := te.admin.do(http.MethodPost, "/members/"+te.agentID.String()+"/suspend", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("suspend: %d %s", rec.Code, rec.Body)
	}
	expectProblem(t, te.resetPassword(token, "brand-new-password"), http.StatusBadRequest, apperr.CodeInvalidToken)

	// A link that somehow outlives the suspension still doesn't work.
	supervisor := te.users[auth.RoleSupervisor]
	token = te.resetToken(t, supervisor)
	if _, err := te.st.Pool().Exec(context.Background(), `UPDATE users SET status = 'suspended' WHERE email = $1`, supervisor); err != nil {
		t.Fatal(err)
	}
	expectProblem(t, te.resetPassword(token, "brand-new-password"), http.StatusBadRequest, apperr.CodeInvalidToken)
}

// An administrator moved to a role in one organization keeps only that organization's tokens:
// tokens made elsewhere must not come back if they join that organization later.
func TestDemotedAdministratorKeepsOnlyTheirOrganizationsTokens(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	other := e.secondOrganization(t, "PT Mitra Data", "MD")
	admin := e.as(auth.RoleAdmin)
	admin.tokenFor(t, gen.TokenAccessWrite)
	admin.in(other).tokenFor(t, gen.TokenAccessWrite)

	second := auth.NewUser{Email: "admin2@example.test", Name: "Second Admin", Password: password, Role: auth.RoleAdmin}
	if _, err := e.auth.CreateUser(ctx, second); err != nil {
		t.Fatal(err)
	}
	rec := e.login(second.Email, password)
	secondAdmin := session{e: e, cookie: sessionCookie(t, rec)}.in(e.org)
	adminID := userID(t, e, auth.RoleAdmin)
	if rec := secondAdmin.do(http.MethodPut, "/members/"+adminID.String()+"/role", gen.MemberRoleInput{Role: gen.StaffRoleAgent}); rec.Code != http.StatusNoContent {
		t.Fatalf("demote: %d %s", rec.Code, rec.Body)
	}
	var here, elsewhere int
	if err := e.st.Pool().QueryRow(ctx, `SELECT count(*) FILTER (WHERE organization_id = $2), count(*) FILTER (WHERE organization_id <> $2)
		FROM personal_access_tokens WHERE user_id = $1`, adminID, e.org).Scan(&here, &elsewhere); err != nil {
		t.Fatal(err)
	}
	if here != 1 || elsewhere != 0 {
		t.Fatalf("tokens here %d, elsewhere %d; want 1 and 0", here, elsewhere)
	}
}

// Bodies past the rich-text limits are refused when written, whoever writes them.
func TestTooComplexTextIsRefused(t *testing.T) {
	te := newTicketEnv(t)
	tk := te.requester.report(t, incident(te.projectA, "Printer offline"))
	deep := strings.Repeat("> ", richtext.MaxNestingDepth+1) + "deep"
	wide := strings.Repeat("|a", 500) + "|\n" + strings.Repeat("|-", 500) + "|\n" + strings.Repeat("|\n", richtext.MaxTableCells/500)
	for _, body := range []string{deep, wide} {
		expectProblem(t, te.requester.do(http.MethodPost, "/tickets/"+tk.Key+"/messages",
			gen.TicketMessageInput{Body: body, Visibility: gen.MessageVisibilityPublic}), http.StatusBadRequest, apperr.CodeTextTooComplex)
	}
	in := incident(te.projectA, "Printer offline")
	in.Description = deep
	expectProblem(t, te.requester.do(http.MethodPost, "/tickets", in), http.StatusBadRequest, apperr.CodeTextTooComplex)
}

// The hourly purge deletes expired sessions, spent reset links and old sign-in attempts, and
// keeps live ones.
func TestAuthPurge(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	agentID := userID(t, e, auth.RoleAgent)
	now := time.Now()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.st.Pool().Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, expires := range []time.Time{now.Add(-time.Minute), now.Add(time.Hour)} {
		_, hash, _ := auth.NewToken()
		exec(`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`, hash, agentID, expires)
		_, hash, _ = auth.NewToken()
		exec(`INSERT INTO password_reset_tokens (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`, hash, agentID, expires)
	}
	for i, at := range []time.Time{now.Add(-25 * time.Hour), now.Add(-time.Hour)} {
		exec(`INSERT INTO login_attempts (key, at) VALUES ($1, $2)`, fmt.Sprintf("test:%d", i), at)
	}
	for _, at := range []time.Time{now.Add(-auth.SignInFailureRetention - time.Minute), now.Add(-auth.SignInFailureRetention + time.Hour)} {
		exec(`INSERT INTO sign_in_failures (user_id, at) VALUES ($1, $2)`, agentID, at)
	}
	_, hash, _ := auth.NewToken()
	exec(`INSERT INTO password_reset_tokens (token_hash, user_id, expires_at, used_at) VALUES ($1, $2, $3, $4)`,
		hash, agentID, now.Add(time.Hour), now.Add(-time.Minute))

	if err := auth.NewPurgeWorker(e.st).Work(ctx, &river.Job[auth.PurgeArgs]{}); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[string]int{"sessions": 1, "password_reset_tokens": 1, "login_attempts": 1, "sign_in_failures": 1} {
		var n int
		if err := e.st.Pool().QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Errorf("%s: %d rows left, want %d", table, n, want)
		}
	}
}

// visitor is one browser: the address it comes from and the cookies it keeps.
type visitor struct {
	e       *env
	address string
	cookies map[string]*http.Cookie
}

func (e *env) visitor(address string) *visitor {
	return &visitor{e: e, address: address, cookies: map[string]*http.Cookie{}}
}

func (v *visitor) post(t *testing.T, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, apiBase+path, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = v.address + ":40000"
	for _, c := range v.cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	v.e.handler.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		v.cookies[c.Name] = c
	}
	return rec
}

func (v *visitor) login(t *testing.T, email, pw string) int {
	t.Helper()
	return v.post(t, "/auth/login", gen.LoginRequest{Email: email, Password: pw}).Code
}

const (
	browserCookie   = "sd_browser"
	ownerAddress    = "198.51.100.7"
	strangerAddress = "203.0.113.9"
	wrongPassword   = "wrong-password"
)

func (v *visitor) guess(t *testing.T, email string, times int) (last int) {
	t.Helper()
	for range times {
		last = v.login(t, email, wrongPassword)
	}
	return last
}

// Strangers guessing at an account, from one address or many, don't lock its owner out of a
// browser they signed in on before.
func TestStrangersCannotLockTheOwnerOut(t *testing.T) {
	e := newEnv(t)
	email := e.users[auth.RoleAdmin]
	owner := e.visitor(ownerAddress)
	if code := owner.login(t, email, password); code != http.StatusOK {
		t.Fatalf("first sign-in: %d", code)
	}
	for i := range 2 * auth.DefaultMaxFailuresPerEmailWide / auth.DefaultMaxFailuresPerEmail {
		e.visitor(fmt.Sprintf("203.0.113.%d", i+1)).guess(t, email, auth.DefaultMaxFailuresPerEmail)
	}
	if code := e.visitor("192.0.2.200").login(t, email, password); code != http.StatusTooManyRequests {
		t.Fatalf("an unknown browser during the attack: %d, want 429", code)
	}
	if code := owner.login(t, email, password); code != http.StatusOK {
		t.Fatalf("the owner's browser during the attack: %d, want 200", code)
	}
	// Someone guessing from the owner's own address (an office, a mobile network) doesn't either.
	e.visitor(ownerAddress).guess(t, email, 2*auth.DefaultMaxFailuresPerIP)
	if code := owner.login(t, email, password); code != http.StatusOK {
		t.Fatalf("the owner's browser, guesses from its address: %d, want 200", code)
	}
}

// One stranger's guesses only block their own address: the owner signs in from a new browser.
func TestOneStrangerBlocksOnlyThemselves(t *testing.T) {
	e := newEnv(t)
	email := e.users[auth.RoleAdmin]
	stranger := e.visitor(strangerAddress)
	stranger.guess(t, email, auth.DefaultMaxFailuresPerEmail)
	if code := stranger.login(t, email, password); code != http.StatusTooManyRequests {
		t.Fatalf("the stranger: %d, want 429", code)
	}
	if code := e.visitor(ownerAddress).login(t, email, password); code != http.StatusOK {
		t.Fatalf("the owner elsewhere: %d, want 200", code)
	}
}

// A reset gets the owner back in for good: more guesses don't lock that browser again.
func TestResetMakesTheBrowserKnown(t *testing.T) {
	e := newEnv(t)
	email := e.users[auth.RoleAgent]
	attack := func() {
		for i := range auth.DefaultMaxFailuresPerEmailWide / auth.DefaultMaxFailuresPerEmail {
			e.visitor(fmt.Sprintf("203.0.113.%d", i+1)).guess(t, email, auth.DefaultMaxFailuresPerEmail)
		}
	}
	attack()
	owner := e.visitor(ownerAddress)
	if code := owner.login(t, email, password); code != http.StatusTooManyRequests {
		t.Fatalf("a new browser during the attack: %d, want 429", code)
	}
	const newPassword = "brand-new-password"
	if rec := owner.post(t, "/auth/password/reset", gen.ResetPasswordRequest{Token: e.resetToken(t, email), Password: newPassword}); rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	attack()
	if code := owner.login(t, email, newPassword); code != http.StatusOK {
		t.Fatalf("after the reset, under attack again: %d, want 200", code)
	}
}

// A known browser has a limit of its own, and its cookie helps with no other account.
func TestKnownBrowserIsLimitedToo(t *testing.T) {
	e := newEnv(t)
	email, other := e.users[auth.RoleAgent], e.users[auth.RoleAdmin]
	b := e.visitor(ownerAddress)
	if code := b.login(t, email, password); code != http.StatusOK {
		t.Fatalf("sign-in: %d", code)
	}
	if code := b.guess(t, email, auth.DefaultMaxFailuresPerBrowser); code != http.StatusUnauthorized {
		t.Fatalf("guess %d: %d, want 401", auth.DefaultMaxFailuresPerBrowser, code)
	}
	if code := b.login(t, email, password); code != http.StatusTooManyRequests {
		t.Fatalf("one past the limit: %d, want 429", code)
	}
	if code := b.guess(t, other, auth.DefaultMaxFailuresPerEmail+1); code != http.StatusTooManyRequests {
		t.Fatalf("another account: %d, want the strangers' limit", code)
	}
}

// A made-up or altered cookie is a stranger's.
func TestForgedBrowserCookieIsUnknown(t *testing.T) {
	e := newEnv(t)
	email := e.users[auth.RoleAgent]
	b := e.visitor(ownerAddress)
	b.login(t, email, password)
	issued := b.cookies[browserCookie].Value
	for i, tt := range []struct{ name, value string }{
		{"not base64", "%%%"},
		{"too short", issued[:20]},
		{"another nonce", strings.Repeat("A", 8) + issued[8:]},
	} {
		// Each forger has its own address, so only its cookie decides which limit applies.
		forger := e.visitor(fmt.Sprintf("203.0.113.%d", i+1))
		forger.cookies[browserCookie] = &http.Cookie{Name: browserCookie, Value: tt.value}
		if code := forger.guess(t, email, auth.DefaultMaxFailuresPerEmail); code != http.StatusUnauthorized {
			t.Errorf("%s: guess %d answered %d, want 401", tt.name, auth.DefaultMaxFailuresPerEmail, code)
		}
		if code := forger.guess(t, email, 1); code != http.StatusTooManyRequests {
			t.Errorf("%s: %d, want the strangers' limit", tt.name, code)
		}
	}
}

// The cookie is hard to steal or misuse, and doesn't say whose browser it is.
func TestBrowserCookieAttributes(t *testing.T) {
	e := newEnv(t)
	b := e.visitor(ownerAddress)
	b.login(t, e.users[auth.RoleAgent], password)
	c := b.cookies[browserCookie]
	if c == nil || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.MaxAge <= 0 || c.Path != "/" {
		t.Fatalf("cookie = %+v", c)
	}
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil || strings.Contains(string(raw), "example.test") {
		t.Fatalf("value %q: %v", raw, err)
	}
	if b.cookies["sd_session"] == nil {
		t.Fatal("the session cookie went missing")
	}
}

// Every way to set a password refuses one an attacker tries first, and a refusal doesn't use up
// the link.
func TestGuessablePasswordsAreRefused(t *testing.T) {
	e := newEnv(t)
	email := e.users[auth.RoleRequester]
	token := e.resetToken(t, email)
	for _, pw := range []string{"password123", "aaaaaaaaaa", strings.ToUpper(email)} {
		expectProblem(t, e.resetPassword(token, pw), http.StatusBadRequest, apperr.CodeWeakPassword)
	}
	if rec := e.resetPassword(token, "brand-new-password"); rec.Code != http.StatusNoContent {
		t.Fatalf("the same link with a good password: %d %s", rec.Code, rec.Body)
	}

	in := auth.NewUser{Email: "new.person@example.test", Name: "New", Password: "New.Person", Role: auth.RoleAdmin}
	if _, err := e.auth.CreateUser(context.Background(), in); !apperr.IsCode(err, apperr.CodeWeakPassword) {
		t.Fatalf("command line: %v, want %s", err, apperr.CodeWeakPassword)
	}
}

// A stolen session can't be turned into a token: that takes the password, tries are limited, and
// none of it costs the user their session.
func TestTokensNeedThePassword(t *testing.T) {
	e := newEnv(t)
	agent := e.as(auth.RoleAgent)
	in := gen.PersonalTokenInput{Name: "x", Access: gen.TokenAccessWrite, ExpiresInDays: gen.PersonalTokenInputExpiresInDaysN365}
	expectProblem(t, agent.do(http.MethodPost, "/me/tokens", in), http.StatusBadRequest, apperr.CodeInvalidRequest)
	in.Password = wrongPassword
	for range auth.DefaultMaxFailuresPerEmail {
		expectProblem(t, agent.do(http.MethodPost, "/me/tokens", in), http.StatusBadRequest, apperr.CodeInvalidPassword)
	}
	in.Password = password
	expectProblem(t, agent.do(http.MethodPost, "/me/tokens", in), http.StatusTooManyRequests, apperr.CodeRateLimited)
	if list := decode[gen.PersonalTokens](t, agent.do(http.MethodGet, "/me/tokens", nil), http.StatusOK); len(list.Items) != 0 {
		t.Fatalf("tokens were made: %+v", list.Items)
	}
	if code := agent.do(http.MethodGet, "/auth/me", nil).Code; code != http.StatusOK {
		t.Fatalf("the session after wrong passwords: %d", code)
	}
	// The limit is the user's own, and doesn't touch sign-ins.
	e.as(auth.RoleSupervisor).tokenFor(t, gen.TokenAccessRead)
	if code := e.login(e.users[auth.RoleAgent], password).Code; code != http.StatusOK {
		t.Fatalf("sign-in: %d", code)
	}
}

// The owner hears about every new token, even one revoked before the email goes out, and the
// email and its job never hold the secret.
func TestNewTokensAreEmailed(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	agent := e.as(auth.RoleAgent)
	made := agent.tokenFor(t, gen.TokenAccessWrite)
	var args string
	if err := e.st.Pool().QueryRow(ctx, `SELECT args::text FROM river_job WHERE kind = $1`, auth.JobKindTokenCreated).Scan(&args); err != nil {
		t.Fatal(err)
	}
	if rec := agent.do(http.MethodDelete, "/me/tokens/"+made.Token.Id.String(), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d", rec.Code)
	}
	if n := runJobs(t, e, e.tokenCreated); n != 1 {
		t.Fatalf("%d emails, want 1", n)
	}
	msgs := e.mailer.Messages()
	msg := msgs[len(msgs)-1]
	if msg.To != e.users[auth.RoleAgent] {
		t.Fatalf("sent to %s", msg.To)
	}
	for _, body := range []string{msg.Text, msg.HTML} {
		for _, want := range []string{"Claude Code", "Read and write", appURL + "/" + auth.TokensPath} {
			if !strings.Contains(body, want) {
				t.Errorf("the email lacks %q:\n%s", want, body)
			}
		}
	}
	if strings.Contains(args+msg.Subject+msg.Text+msg.HTML, made.Secret) {
		t.Fatal("the secret left the response")
	}
}

// The app works as the restricted role: people sign in and work, a real job client runs what they
// queue, and the purges delete what they should.
func TestAppRunsAsTheRestrictedRole(t *testing.T) {
	e := newEnvOn(t, testdb.NewAsApp(t))
	ctx := t.Context()
	admin := e.as(auth.RoleAdmin)
	project := testdb.Project(t, e.st, requesterClientID(t, e), "e-Office", true)
	tk := e.as(auth.RoleRequester).report(t, incident(project, "Printer on fire"))
	if rec := admin.message(tk.Key, gen.MessageVisibilityPublic, "On it."); rec.Code != http.StatusCreated {
		t.Fatalf("reply: %d %s", rec.Code, rec.Body)
	}
	admin.tokenFor(t, gen.TokenAccessRead)
	e.login("nobody@example.test", wrongPassword)

	workers := river.NewWorkers()
	river.AddWorker(workers, e.tokenCreated)
	river.AddWorker(workers, e.fanoutWorker)
	river.AddWorker(workers, auth.NewPurgeWorker(e.st))
	jobs, err := river.NewClient(riverpgxv5.New(e.st.Pool()), &river.Config{
		Workers: workers, Queues: map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 1}},
		PeriodicJobs: []*river.PeriodicJob{auth.PurgeJob()}, Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	done, cancel := jobs.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed)
	defer cancel()
	if err := jobs.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = jobs.Stop(context.Background()) }()
	want := map[string]bool{auth.JobKindTokenCreated: true, auth.JobKindPurge: true, notification.JobKindFanout: true}
	timeout := time.After(20 * time.Second)
	for len(want) > 0 {
		select {
		case ev := <-done:
			if ev.Kind == river.EventKindJobFailed {
				t.Fatalf("%s: %+v", ev.Job.Kind, ev.Job.Errors)
			}
			delete(want, ev.Job.Kind)
		case <-timeout:
			t.Fatalf("jobs that never ran: %v", want)
		}
	}
}

func requesterClientID(t *testing.T, e *env) uuid.UUID {
	t.Helper()
	c, err := e.st.Q().GetClientByName(context.Background(), db.GetClientByNameParams{OrganizationID: e.org, Name: requesterClient})
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

// A script with a requester's session can't flood the team: tickets, messages and rejected tests
// stop at an hourly limit, which is the person's own and clears as the hour passes.
func TestWritesAreLimited(t *testing.T) {
	te := newTicketEnv(t)
	first := te.requester.report(t, incident(te.projectA, "First"))
	open := func(s session) *httptest.ResponseRecorder {
		return s.do(http.MethodPost, "/tickets", incident(te.projectA, "Again"))
	}
	var codes sync.Map
	var wg sync.WaitGroup
	for i := range tickets.MaxRequesterTickets + 5 {
		wg.Go(func() { codes.Store(i, open(te.requester).Code) })
	}
	wg.Wait()
	created := 1
	codes.Range(func(_, code any) bool {
		if code == http.StatusCreated {
			created++
		}
		return true
	})
	if created != tickets.MaxRequesterTickets {
		t.Fatalf("%d tickets from a parallel burst, want %d", created, tickets.MaxRequesterTickets)
	}
	rec := open(te.requester)
	expectProblem(t, rec, http.StatusTooManyRequests, apperr.CodeRateLimited)
	if s := rec.Header().Get("Retry-After"); s == "" || s == "0" {
		t.Fatalf("Retry-After = %q", s)
	}
	te.supervisor.logFor(t, te.clientA, te.requesterID, incident(te.projectA, "By phone"))

	te.exec(t, `INSERT INTO ticket_messages (ticket_id, author_id, visibility, body)
		SELECT $1, $2, 'public', 'spam' FROM generate_series(1, $3::int)`, te.ticketID(t, first.Key), te.requesterID, tickets.MaxRequesterMessages)
	expectProblem(t, te.requester.message(first.Key, gen.MessageVisibilityPublic, "More"), http.StatusTooManyRequests, apperr.CodeRateLimited)
	te.toUAT(t, first.Key)
	expectProblem(t, te.requester.answer(first.Key, gen.UatAnswerReject, "Still broken"), http.StatusTooManyRequests, apperr.CodeRateLimited)
	if rec := te.agent.message(first.Key, gen.MessageVisibilityPublic, "Looking into it."); rec.Code != http.StatusCreated {
		t.Fatalf("the agent: %d %s", rec.Code, rec.Body)
	}

	te.exec(t, `UPDATE ticket_messages SET created_at = created_at - interval '1 hour'`)
	te.exec(t, `UPDATE tickets SET created_at = created_at - interval '1 hour'`)
	if rec := te.requester.answer(first.Key, gen.UatAnswerReject, "Still broken"); rec.Code != http.StatusOK {
		t.Fatalf("a rejected test an hour later: %d %s", rec.Code, rec.Body)
	}
	if rec := open(te.requester); rec.Code != http.StatusCreated {
		t.Fatalf("a ticket an hour later: %d %s", rec.Code, rec.Body)
	}
}

func TestUploadsAreLimited(t *testing.T) {
	te := newTicketEnv(t)
	tk := te.requester.report(t, incident(te.projectA, "First"))
	te.exec(t, `INSERT INTO attachments (storage_key, filename, content_type, size_bytes, sha256, uploaded_by, ticket_id, linked_at)
		SELECT 'k' || g, 'a.png', 'image/png', 1, sha256('x'), $1, $2, now() FROM generate_series(1, $3::int) AS g`,
		te.requesterID, te.ticketID(t, tk.Key), tickets.MaxUploads)
	expectProblem(t, te.requester.uploadFile("shot.png", pngBytes), http.StatusTooManyRequests, apperr.CodeRateLimited)
	te.exec(t, `UPDATE attachments SET created_at = created_at - interval '1 hour'`)
	te.requester.attach(t, "shot.png")
}
