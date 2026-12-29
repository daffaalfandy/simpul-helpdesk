package store_test

import (
	"context"
	"io"
	"testing"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testdb"
)

const (
	versionBeforeTenancyLinks   = 24
	versionBeforeSignInFailures = 25

	constraintTicketRequesterFK = "tickets_requester_id_fkey"
	constraintTicketAssignee    = "tickets_assignee_in_organization"
	constraintWatcherUserFK     = "ticket_watchers_user_id_fkey"
	constraintWatcherAddedByFK  = "ticket_watchers_added_by_fkey"
)

// Existing watchers get their ticket's client. From then on the database refuses anyone of
// another client or organization on a ticket.
func TestTicketPeopleStayInTheirTenancy(t *testing.T) {
	ctx := context.Background()
	pool := testdb.NewEmpty(t).Pool()
	if err := store.MigrateUpTo(ctx, pool, versionBeforeTenancyLinks); err != nil {
		t.Fatal(err)
	}
	row := func(sql string, args ...any) (id uuid.UUID) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	user := func(email, role string, client *uuid.UUID) uuid.UUID {
		t.Helper()
		return row(`INSERT INTO users (email, name, role, client_id) VALUES ($1, 'N', $2, $3) RETURNING id`, email, role, client)
	}
	org := row(`INSERT INTO organizations (name, ticket_prefix) VALUES ('Vendor', 'HD') RETURNING id`)
	other := row(`INSERT INTO organizations (name, ticket_prefix) VALUES ('Other', 'OT') RETURNING id`)
	for _, o := range []uuid.UUID{org, other} {
		exec(`INSERT INTO priorities (organization_id, code, name, description)
			SELECT $1, c, 'N', 'd' FROM unnest(ARRAY['P0', 'P1', 'P2', 'P3', 'P4']) AS c`, o)
	}
	clientA := row(`INSERT INTO clients (organization_id, name) VALUES ($1, 'A') RETURNING id`, org)
	clientB := row(`INSERT INTO clients (organization_id, name) VALUES ($1, 'B') RETURNING id`, other)
	project := row(insertProjectBefore23, clientA, "e-Office", true, true)
	hendra, dian := user("h@a.test", "requester", &clientA), user("d@a.test", "requester", &clientA)
	sri := user("s@b.test", "requester", &clientB)
	admin, member, stranger := user("a@v.test", "admin", nil), user("m@v.test", "staff", nil), user("x@o.test", "staff", nil)
	exec(`INSERT INTO organization_members (user_id, organization_id, role) VALUES ($1, $2, 'agent'), ($3, $4, 'agent')`, member, org, stranger, other)
	ticket := row(`INSERT INTO tickets (organization_id, number, key, type, status, priority, channel, client_id, requester_id, created_by,
		project_id, subject, description, sla_snapshot, assignee_id)
		VALUES ($1, 1, 'HD-1', 'incident', 'assigned', 'P2', 'portal', $2, $3, $3, $4, 'S', 'D', '{}', $5) RETURNING id`, org, clientA, hendra, project, member)
	exec(`INSERT INTO ticket_watchers (ticket_id, user_id, added_by) VALUES ($1, $2, $3)`, ticket, dian, hendra)

	if err := store.MigrateUp(ctx, pool, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got := row(`SELECT client_id FROM ticket_watchers WHERE user_id = $1`, dian); got != clientA {
		t.Errorf("the watcher's client = %s, want %s", got, clientA)
	}
	for _, tt := range []struct {
		name, constraint, sql string
		args                  []any
	}{
		{"another client's requester", constraintTicketRequesterFK, `UPDATE tickets SET requester_id = $2 WHERE id = $1`, []any{ticket, sri}},
		{"staff as the requester", constraintTicketRequesterFK, `UPDATE tickets SET requester_id = $2 WHERE id = $1`, []any{ticket, member}},
		{"another organization's agent", constraintTicketAssignee, `UPDATE tickets SET assignee_id = $2 WHERE id = $1`, []any{ticket, stranger}},
		{"a requester as the assignee", constraintTicketAssignee, `UPDATE tickets SET assignee_id = $2 WHERE id = $1`, []any{ticket, hendra}},
		{"another client's watcher", constraintWatcherUserFK, `INSERT INTO ticket_watchers (ticket_id, client_id, user_id, added_by) VALUES ($1, $2, $3, $4)`, []any{ticket, clientA, sri, hendra}},
		{"a watcher added by another client", constraintWatcherAddedByFK, `INSERT INTO ticket_watchers (ticket_id, client_id, user_id, added_by) VALUES ($1, $2, $3, $4)`, []any{ticket, clientA, hendra, sri}},
	} {
		if _, err := pool.Exec(ctx, tt.sql, tt.args...); !violates(err, tt.constraint) {
			t.Errorf("%s: err = %v, want %s", tt.name, err, tt.constraint)
		}
	}
	exec(`UPDATE tickets SET assignee_id = $2 WHERE id = $1`, ticket, admin)
	exec(`UPDATE tickets SET assignee_id = $2 WHERE id = $1`, ticket, member)

	// Someone who left keeps the tickets they had, and those can still change.
	exec(`DELETE FROM organization_members WHERE user_id = $1`, member)
	exec(`UPDATE tickets SET assignee_id = assignee_id, priority = 'P1' WHERE id = $1`, ticket)

	for range currentVersion(t, pool) - versionBeforeTenancyLinks {
		if err := store.MigrateDown(ctx, pool, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE tickets SET assignee_id = $2 WHERE id = $1`, ticket, stranger)
	exec(`UPDATE tickets SET assignee_id = $2 WHERE id = $1`, ticket, admin)
	if err := store.MigrateUp(ctx, pool, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func violates(err error, constraint string) bool {
	_, name, ok := store.Violation(err)
	return ok && name == constraint
}
