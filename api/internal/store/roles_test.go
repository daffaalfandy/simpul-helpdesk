package store_test

import (
	"context"
	"strings"
	"testing"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testdb"
)

const sqlStateInsufficientPrivilege = "42501"

// The restricted role can add to the audit log and read it. It can't change it, nor switch off
// the trigger that protects it, nor touch the migration tables or the schema.
func TestAppRoleCannotRewriteTheAuditLog(t *testing.T) {
	ctx := context.Background()
	st := testdb.NewAsApp(t)
	pool := st.Pool()
	for _, sql := range []string{
		`INSERT INTO audit_log (actor_kind, action) VALUES ('system', 'test.entry')`,
		`SELECT * FROM audit_log`,
		`INSERT INTO clients (organization_id, name) SELECT id, 'C' FROM organizations`,
		`UPDATE clients SET name = 'D'`,
		`DELETE FROM clients`,
		`SELECT nextval('ticket_number_seq')`,
		`REINDEX INDEX CONCURRENTLY river_job_kind`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Errorf("%s: %v", sql, err)
		}
	}
	for _, sql := range []string{
		`UPDATE audit_log SET action = 'x'`,
		`DELETE FROM audit_log`,
		`TRUNCATE audit_log`,
		`ALTER TABLE audit_log DISABLE TRIGGER USER`,
		`DROP TABLE audit_log`,
		`SET session_replication_role = replica`,
		`DELETE FROM goose_db_version`,
		`DELETE FROM river_migration`,
		`CREATE TABLE x (id int)`,
	} {
		_, err := pool.Exec(ctx, sql)
		if code, _, _ := store.Violation(err); code != sqlStateInsufficientPrivilege {
			t.Errorf("%s: err = %v, want insufficient privilege", sql, err)
		}
	}
}

func TestCanRewriteAuditLog(t *testing.T) {
	ctx := context.Background()
	for name, tt := range map[string]struct {
		st   *store.Store
		want bool
	}{"the owner": {testdb.New(t), true}, "the restricted role": {testdb.NewAsApp(t), false}} {
		if got, err := tt.st.CanRewriteAuditLog(ctx); err != nil || got != tt.want {
			t.Errorf("%s: %v, %v; want %v", name, got, err, tt.want)
		}
	}
}

func TestGrantAppNamesAMissingRole(t *testing.T) {
	err := store.GrantApp(context.Background(), testdb.New(t).Pool(), "nobody_made_me")
	if err == nil || !strings.Contains(err.Error(), "nobody_made_me") || !strings.Contains(err.Error(), "create it first") {
		t.Fatalf("err = %v", err)
	}
}
