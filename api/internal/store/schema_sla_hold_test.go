package store_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
)

const (
	constraintClientHoursClientFK = "client_business_hours_client_id_fkey"
	constraintClientHoursWindow   = "client_business_hours_window"
	constraintTicketHoldOpen      = "tickets_sla_hold_open"
	sqlInsertClientHours          = `INSERT INTO client_business_hours (organization_id, client_id, weekday, open_minute, close_minute)
		VALUES ($1, $2, $3, $4, $5)`
)

// A client's hours belong to its own organization, are a real window, and go with the client.
func TestClientBusinessHoursSchema(t *testing.T) {
	ctx := context.Background()
	f := newTicketFixture(t)
	var org, client, other uuid.UUID
	if err := f.pool.QueryRow(ctx, `SELECT id FROM organizations LIMIT 1`).Scan(&org); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(ctx, `INSERT INTO clients (organization_id, name) VALUES ($1, 'Own hours') RETURNING id`, org).Scan(&client); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(ctx, `INSERT INTO organizations (name, ticket_prefix) VALUES ('Other', 'OTH') RETURNING id`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, sqlInsertClientHours, org, client, 1, 420, 900); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, sqlInsertClientHours, other, client, 2, 420, 900); !store.IsViolation(err, store.SQLStateForeignKeyViolation, constraintClientHoursClientFK) {
		t.Errorf("hours in another organization: err = %v", err)
	}
	if _, err := f.pool.Exec(ctx, sqlInsertClientHours, org, client, 2, 900, 420); !store.IsViolation(err, store.SQLStateCheckViolation, constraintClientHoursWindow) {
		t.Errorf("closing before opening: err = %v", err)
	}
	if _, err := f.pool.Exec(ctx, `DELETE FROM clients WHERE id = $1`, client); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM client_business_hours`).Scan(&left); err != nil || left != 0 {
		t.Errorf("hours left after the client = %d, %v", left, err)
	}
}

// Only an open ticket's SLA can be on hold.
func TestHoldOnlyOnOpenTickets(t *testing.T) {
	ctx := context.Background()
	f := newTicketFixture(t)
	tk := f.mustInsert(t, ticket{})
	if _, err := f.pool.Exec(ctx, `UPDATE tickets SET sla_held_since = now() WHERE id = $1`, tk); err != nil {
		t.Fatal(err)
	}
	_, err := f.pool.Exec(ctx, `UPDATE tickets SET status = 'resolved', resolved_at = now() WHERE id = $1`, tk)
	if !store.IsViolation(err, store.SQLStateCheckViolation, constraintTicketHoldOpen) {
		t.Errorf("resolved while on hold: err = %v", err)
	}
}
