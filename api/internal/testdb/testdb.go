// Package testdb gives each integration test a fresh database, cloned from a template migrated
// once per package (one Postgres container per package, or TEST_PG_URL).
package testdb

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/lang"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/organization"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
)

const (
	// EnvURL points tests at an existing server instead of starting a container.
	// The user must be allowed to create databases.
	EnvURL = "TEST_PG_URL"

	image       = "postgres:18.6-alpine"
	adminDB     = "postgres"
	adminUser   = "postgres"
	adminPass   = "postgres"
	sslDisabled = "sslmode=disable"
	// appUser is the restricted role of NewAsApp.
	appUser = "simdesk_test_app"
	appPass = "simdesk_test_app"
	// duplicateObject answers CREATE ROLE for a role that exists.
	duplicateObject = "42710"
	exitFailure     = 1

	startAttempts   = 3
	startRetryDelay = 2 * time.Second
)

var (
	adminURL     string
	templateName = fmt.Sprintf("simdesk_tmpl_%d", os.Getpid())
	createMu     sync.Mutex // CREATE DATABASE … TEMPLATE fails if run concurrently
	counter      atomic.Int64
)

// Main runs the package's tests against a migrated template database.
func Main(m *testing.M) int {
	ctx := context.Background()
	var terminate func()
	adminURL = os.Getenv(EnvURL)
	if adminURL == "" {
		c, err := startContainer(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "testdb: start postgres (is Docker running? or set %s): %v\n", EnvURL, err)
			return exitFailure
		}
		terminate = func() { _ = testcontainers.TerminateContainer(c) }
		if adminURL, err = c.ConnectionString(ctx, sslDisabled); err != nil {
			terminate()
			fmt.Fprintln(os.Stderr, "testdb:", err)
			return exitFailure
		}
	}
	if err := buildTemplate(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "testdb: build template:", err)
		if terminate != nil {
			terminate()
		}
		return exitFailure
	}
	code := m.Run()
	_ = adminExec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", templateName))
	if terminate != nil {
		terminate()
	}
	return code
}

// startContainer starts Postgres, retrying because test packages run in
// parallel and can race while testcontainers starts its shared reaper.
func startContainer(ctx context.Context) (*postgres.PostgresContainer, error) {
	var lastErr error
	for attempt := range startAttempts {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * startRetryDelay)
		}
		c, err := postgres.Run(ctx, image,
			postgres.WithDatabase(adminDB), postgres.WithUsername(adminUser), postgres.WithPassword(adminPass),
			postgres.BasicWaitStrategies())
		if err == nil {
			return c, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func buildTemplate(ctx context.Context) error {
	if err := adminExec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", templateName)); err != nil {
		return err
	}
	if err := adminExec(ctx, fmt.Sprintf("CREATE DATABASE %s", templateName)); err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, withDB(adminURL, templateName))
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := store.MigrateUp(ctx, pool, io.Discard); err != nil {
		return err
	}
	if err := createAppRole(ctx, pool); err != nil {
		return err
	}
	return addOrganization(ctx, db.New(pool))
}

// createAppRole makes the restricted role of NewAsApp and grants it the template's tables, which
// every clone keeps. Roles belong to the server, which other packages' tests may share.
func createAppRole(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD '%s'", appUser, appPass))
	if code, _, ok := store.Violation(err); err != nil && (!ok || (code != duplicateObject && code != store.SQLStateUniqueViolation)) {
		return err
	}
	return store.GrantApp(ctx, pool, appUser)
}

// addOrganization gives the template one organization, as an install has after first-run
// setup: the product's name, the default prefix and time zone, and the default priorities and
// business hours. It reads English, so tests can check copy; tests of Indonesian switch. Tests of a fresh install remove it.
func addOrganization(ctx context.Context, q *db.Queries) error {
	id, err := q.CreateOrganization(ctx, db.CreateOrganizationParams{
		Name: organization.ProductName, TicketPrefix: organization.DefaultTicketPrefix, Timezone: organization.DefaultTimezone,
		DefaultLanguage: string(lang.English),
	})
	if err != nil {
		return err
	}
	if err := q.InsertDefaultPriorities(ctx, id); err != nil {
		return err
	}
	return q.InsertDefaultBusinessHours(ctx, id)
}

// Organization returns the id of the template's organization.
func Organization(tb testing.TB, st *store.Store) uuid.UUID {
	tb.Helper()
	org, err := st.Q().GetFirstOrganization(context.Background())
	if err != nil {
		tb.Fatalf("testdb: organization: %v", err)
	}
	return org.ID
}

// NewEmpty returns a Store on a new database with no migrations applied, dropped when the test
// ends. Migration tests apply versions themselves.
func NewEmpty(tb testing.TB) *store.Store {
	tb.Helper()
	ctx := context.Background()
	name := fmt.Sprintf("e_%d_%d", os.Getpid(), counter.Add(1))
	if err := adminExec(ctx, fmt.Sprintf("CREATE DATABASE %s", name)); err != nil {
		tb.Fatalf("testdb: create database: %v", err)
	}
	return open(tb, name)
}

// New returns a Store on a new database cloned from the migrated template.
// The database is dropped when the test ends.
func New(tb testing.TB) *store.Store {
	tb.Helper()
	ctx := context.Background()
	name := fmt.Sprintf("t_%d_%d", os.Getpid(), counter.Add(1))
	createMu.Lock()
	err := adminExec(ctx, fmt.Sprintf("CREATE DATABASE %s TEMPLATE %s", name, templateName))
	createMu.Unlock()
	if err != nil {
		tb.Fatalf("testdb: create database: %v", err)
	}
	return open(tb, name)
}

// NewAsApp is New connected as the restricted role `simdesk migrate` sets up, not as the owner.
func NewAsApp(tb testing.TB) *store.Store {
	tb.Helper()
	owner := New(tb)
	cfg := owner.Pool().Config()
	cfg.ConnConfig.User, cfg.ConnConfig.Password = appUser, appPass
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		tb.Fatalf("testdb: connect as %s: %v", appUser, err)
	}
	tb.Cleanup(pool.Close)
	return store.New(pool)
}

// open connects to database name and drops it when the test ends.
func open(tb testing.TB, name string) *store.Store {
	tb.Helper()
	pool, err := pgxpool.New(context.Background(), withDB(adminURL, name))
	if err != nil {
		tb.Fatalf("testdb: connect: %v", err)
	}
	tb.Cleanup(func() {
		pool.Close()
		_ = adminExec(context.Background(), fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", name))
	})
	return store.New(pool)
}

func adminExec(ctx context.Context, sql string) error {
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, sql)
	return err
}

func withDB(raw, db string) string {
	u, err := url.Parse(raw)
	if err != nil {
		panic(err)
	}
	u.Path = "/" + db
	return u.String()
}
