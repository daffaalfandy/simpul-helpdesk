package store_test

import (
	"context"
	"io"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testdb"
)

func currentVersion(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var v int
	if err := pool.QueryRow(context.Background(), `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// Failed sign-ins move out of the audit log, also those of accounts that are gone, and nothing
// else does. The log says how many, and is append-only again afterwards.
func TestSignInFailuresLeaveTheAuditLog(t *testing.T) {
	ctx := context.Background()
	pool := testdb.NewEmpty(t).Pool()
	if err := store.MigrateUpTo(ctx, pool, versionBeforeSignInFailures); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	count := func(sql string) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	exec(`INSERT INTO users (email, name, role) VALUES ('a@v.test', 'Ana', 'admin')`)
	exec(`INSERT INTO audit_log (at, actor_kind, actor_name, action, target_type, target_id, ip, request_id)
		SELECT '2026-12-01T02:00:00Z', 'system', name, 'auth.login_failed', 'user', id, '203.0.113.9', 'r1' FROM users`)
	exec(`INSERT INTO audit_log (actor_kind, action, target_type, target_id, ip) VALUES ('system', 'auth.login_failed', 'user', uuidv7(), '203.0.113.9')`)
	exec(`INSERT INTO audit_log (actor_kind, action, ip) VALUES ('system', 'auth.login_failed', '203.0.113.9'), ('user', 'auth.login', '198.51.100.7')`)

	if err := store.MigrateUp(ctx, pool, io.Discard); err != nil {
		t.Fatal(err)
	}
	for sql, want := range map[string]int{
		`SELECT count(*) FROM audit_log WHERE action = 'auth.login_failed'`:                                                                    0,
		`SELECT count(*) FROM audit_log WHERE action = 'auth.login'`:                                                                           1,
		`SELECT (data->>'count')::int FROM audit_log WHERE action = 'auth.login_failures_moved'`:                                               3,
		`SELECT count(*) FROM sign_in_failures`:                                                                                                3,
		`SELECT count(*) FROM sign_in_failures f JOIN users u ON u.id = f.user_id WHERE f.at = '2026-12-01T02:00:00Z' AND f.request_id = 'r1'`: 1,
	} {
		if got := count(sql); got != want {
			t.Errorf("%s = %d, want %d", sql, got, want)
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM audit_log`); err == nil {
		t.Error("the audit log lost its trigger")
	}

	for range currentVersion(t, pool) - versionBeforeSignInFailures {
		if err := store.MigrateDown(ctx, pool, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	if got := count(`SELECT count(*) FROM audit_log WHERE action = 'auth.login_failed'`); got != 3 {
		t.Errorf("after going back: %d failed sign-ins in the audit log, want 3", got)
	}
	if err := store.MigrateUp(ctx, pool, io.Discard); err != nil {
		t.Fatal(err)
	}
}

// An install without failed sign-ins gets no entry about moving none.
func TestNoSignInFailuresToMove(t *testing.T) {
	var n int
	if err := testdb.New(t).Pool().QueryRow(context.Background(), `SELECT count(*) FROM audit_log`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a new install's audit log has %d entries (err %v)", n, err)
	}
}
