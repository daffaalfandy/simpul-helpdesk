package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The app can run as a role that doesn't own its tables: then it can't switch off the trigger that
// keeps the audit log append-only. `simdesk migrate` runs as the owner (MIGRATE_DATABASE_URL) and
// grants the app's role what it needs, every time, so new tables are covered.

// appGrants gives role %[1]s everything the app does in schema %[2]s, and nothing more: the audit
// log is read and added to, the migration tables are only read. MAINTAIN lets River reindex its
// queue.
var appGrants = []string{
	`GRANT USAGE ON SCHEMA %[2]s TO %[1]s`,
	`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA %[2]s TO %[1]s`,
	`GRANT USAGE, SELECT, UPDATE ON ALL SEQUENCES IN SCHEMA %[2]s TO %[1]s`,
	`REVOKE UPDATE, DELETE, TRUNCATE ON %[2]s.audit_log FROM %[1]s`,
	`REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON %[2]s.goose_db_version, %[2]s.river_migration FROM %[1]s`,
	`GRANT MAINTAIN ON %[2]s.river_job TO %[1]s`,
}

// GrantApp gives role the app's privileges. pool is connected as the tables' owner.
func GrantApp(ctx context.Context, pool *pgxpool.Pool, role string) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var schema string
		if err := tx.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
			return err
		}
		for _, grant := range appGrants {
			_, err := tx.Exec(ctx, fmt.Sprintf(grant, pgx.Identifier{role}.Sanitize(), pgx.Identifier{schema}.Sanitize()))
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == sqlStateUndefinedObject {
				return fmt.Errorf("the database role %q in DATABASE_URL doesn't exist: create it first (see the README)", role)
			}
			if err != nil {
				return fmt.Errorf("grant privileges to %s: %w", role, err)
			}
		}
		return nil
	})
}

// sqlStateUndefinedObject answers a grant to a role that doesn't exist.
const sqlStateUndefinedObject = "42704"

// CanRewriteAuditLog reports whether the connection's role could get around the audit log's
// append-only trigger: it owns the table, belongs to the role that does, or is a superuser.
func (s *Store) CanRewriteAuditLog(ctx context.Context) (bool, error) {
	var can bool
	err := s.pool.QueryRow(ctx, `
		SELECT r.rolsuper OR pg_has_role(r.oid, c.relowner, 'MEMBER')
		FROM pg_class c, pg_roles r
		WHERE c.oid = 'audit_log'::regclass AND r.rolname = current_user`).Scan(&can)
	return can, err
}
