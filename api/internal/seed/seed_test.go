package seed_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/riverqueue/river"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/auth"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/config"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/holidaypreset"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/secretbox"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/seed"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testdb"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/tickets"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

// sqlClosedByRequester matches a ticket t whose own requester closed it.
const sqlClosedByRequester = `EXISTS (SELECT 1 FROM audit_log a WHERE a.target_id = t.id AND a.action = 'ticket.status_changed'
	AND a.data->>'cause' = 'closed_by_client' AND a.actor_user_id = t.requester_id)`

var cheapParams = auth.Params{Memory: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}

func testBox(t *testing.T) *secretbox.Box {
	t.Helper()
	b, err := secretbox.New(bytes.Repeat([]byte{1}, secretbox.KeyBytes))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSeedIsIdempotent(t *testing.T) {
	ctx := context.Background()
	st := testdb.New(t)
	h := auth.NewHasher(cheapParams, 1)
	for range 2 {
		if err := seed.Run(ctx, config.EnvDev, st, h, testBox(t), io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	count := func(sql string) int {
		var n int
		if err := st.Pool().QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// The demo tickets from the mock; the finished history below them is checked on its own.
	const demo = "t.number >= 24826"
	// Demo Vendor and PT Mitra Data each keep their own holiday calendar.
	const organizations = 2
	presetDays := 0
	for _, year := range holidaypreset.Years() {
		p, _ := holidaypreset.ForYear(year)
		presetDays += len(p.Holidays)
	}
	got := map[string]int{
		"users":               count(`SELECT count(*) FROM users`),
		"clients":             count(`SELECT count(*) FROM clients`),
		"agent links":         count(`SELECT count(*) FROM client_agents`),
		"setup open":          count(`SELECT count(*) FROM install WHERE setup_completed_at IS NULL`),
		"holidays":            count(`SELECT count(*) FROM holidays`),
		"invited":             count(`SELECT count(*) FROM users WHERE status = 'invited' AND password_hash IS NULL`),
		"catalog items":       count(`SELECT count(*) FROM catalog_items`),
		"tickets on projects": count(`SELECT count(*) FROM tickets t JOIN projects p ON p.id = t.project_id AND p.client_id = t.client_id WHERE ` + demo),
		"requests on default": count(`SELECT count(*) FROM tickets t JOIN projects p ON p.id = t.project_id WHERE t.type = 'request' AND p.is_default AND ` + demo),
		"projects":            count(`SELECT count(*) FROM projects`),
		"project targets":     count(`SELECT count(*) FROM project_sla_targets`),
		"default projects":    count(`SELECT count(*) FROM projects WHERE is_default`),
		"e-Office P0 fix":     count(`SELECT resolve_value FROM project_sla_targets t JOIN projects p ON p.id = t.project_id WHERE p.name = 'e-Office' AND t.priority = 'P0'`),
		"tickets":             count(`SELECT count(*) FROM tickets t WHERE ` + demo),
		"messages":            count(`SELECT count(*) FROM ticket_messages m JOIN tickets t ON t.id = m.ticket_id WHERE ` + demo),
		"internal notes":      count(`SELECT count(*) FROM ticket_messages WHERE visibility = 'internal'`),
		"ticket history":      count(`SELECT count(DISTINCT a.target_id) FROM audit_log a JOIN tickets t ON t.id = a.target_id WHERE a.action = 'ticket.created' AND ` + demo),
		"next number":         count(`SELECT nextval('ticket_number_seq')::int`),
		// The board's resolved column starts at local midnight.
		"resolved today": count(`SELECT count(*) FROM tickets t JOIN organizations o ON o.id = t.organization_id
			WHERE t.status = 'resolved' AND t.resolved_at >= date_trunc('day', now() AT TIME ZONE o.timezone) AT TIME ZONE o.timezone`),
		"assigned, not started": count(`SELECT count(*) FROM tickets WHERE status = 'assigned'`),
		"watchers":              count(`SELECT count(*) FROM ticket_watchers`),
		"notifications":         count(`SELECT count(*) FROM notifications`),
		"unread notifications":  count(`SELECT count(*) FROM notifications WHERE read_at IS NULL`),
		"emails pending":        count(`SELECT count(*) FROM notifications WHERE email AND emailed_at IS NULL`),
		"internal notes to client staff": count(`SELECT count(*) FROM notifications n JOIN users u ON u.id = n.user_id
			WHERE n.event_type = 'internal_note' AND u.role = 'requester'`),
		"projects asking for UAT":      count(`SELECT count(*) FROM projects WHERE (dod_config->'uat'->>'enabled')::boolean`),
		"projects asking to confirm":   count(`SELECT count(*) FROM projects WHERE (dod_config->>'requester_confirms')::boolean`),
		"in UAT":                       count(`SELECT count(*) FROM tickets WHERE status = 'in_uat'`),
		"items met by the requester":   count(`SELECT count(*) FROM ticket_dod_items i JOIN tickets t ON t.id = i.ticket_id WHERE i.done_by = t.requester_id AND ` + demo),
		"projects asking for code":     count(`SELECT count(*) FROM projects WHERE (dod_config->'code_on_branch'->>'enabled')::boolean`),
		"items met by a commit":        count(`SELECT count(*) FROM ticket_dod_items i JOIN tickets t ON t.id = i.ticket_id WHERE i.code_event_id IS NOT NULL AND i.done_by IS NULL AND ` + demo),
		"mandatory projects":           count(`SELECT count(*) FROM projects WHERE dod_mandatory`),
		"UAT requests to client staff": count(`SELECT count(*) FROM notifications WHERE event_type = 'uat_requested'`),
		"repositories":                 count(`SELECT count(*) FROM repositories WHERE last_delivery_at IS NOT NULL`),
		"projects reading code":        count(`SELECT count(*) FROM projects WHERE repository_id IS NOT NULL`),
		"code events":                  count(`SELECT count(*) FROM code_events`),
		"code links":                   count(`SELECT count(*) FROM code_event_links`),
		"unknown keys":                 count(`SELECT count(*) FROM code_event_links WHERE outcome = 'unknown_ticket'`),
		"code notifications":           count(`SELECT count(*) FROM notifications WHERE event_type = 'code'`),
		"new tickets to supervisors":   count(`SELECT count(*) FROM notifications WHERE event_type = 'new_ticket'`),
	}
	want := map[string]int{
		"users": 13, "clients": 9, "agent links": 8, "setup open": 0,
		"holidays": presetDays * organizations, "invited": 4, "catalog items": 5,
		"projects": 9, "tickets on projects": 15, "requests on default": 4, "project targets": 45, "default projects": 6, "e-Office P0 fix": 2,
		"tickets": 15, "messages": 14, "internal notes": 1, "ticket history": 15, "next number": 24898,
		"resolved today": 2, "assigned, not started": 1,
		"watchers": 1, "notifications": 63, "emails pending": 0, "internal notes to client staff": 0,
		"projects asking for UAT": 2, "projects asking to confirm": 3, "in UAT": 2, "items met by the requester": 1,
		"projects asking for code": 1, "items met by a commit": 1, "mandatory projects": 9,
		"UAT requests to client staff": 3,
		"repositories":                 3, "projects reading code": 4, "code events": 8, "code links": 8, "unknown keys": 1,
		"code notifications": 2, "new tickets to supervisors": 12,
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %d, want %d", k, got[k], w)
		}
	}
	// Only the latest day's demo changes are unread; how many depends on the time of day.
	if u := got["unread notifications"]; u == 0 || u >= got["notifications"] {
		t.Errorf("unread notifications = %d of %d", u, got["notifications"])
	}
	org, err := st.Q().GetFirstOrganization(ctx)
	if err != nil || org.Name != seed.OrgName {
		t.Fatalf("org = %+v err %v", org, err)
	}
	// Rina works in both vendors, with a role in each.
	if roles := count(`SELECT count(DISTINCT m.role) FROM organization_members m JOIN users u ON u.id = m.user_id
		WHERE u.email = 'rina@demo-vendor.test'`); roles != organizations {
		t.Errorf("Rina's roles = %d, want one per organization", roles)
	}
	if n := count(`SELECT count(*) FROM tickets t JOIN organizations o ON o.id = t.organization_id WHERE o.name = '` + seed.SecondOrgName + `'`); n == 0 {
		t.Error("the second organization has no tickets")
	}

	// History: finished tickets over more than one month, most of them done and some closed by the
	// client, before the team finished them or after.
	for ending, where := range map[string]string{
		"done":                 `status = 'resolved'`,
		"closed while open":    `status = 'closed' AND closed_at = resolved_at`,
		"closed after done":    `status = 'closed' AND closed_at > resolved_at`,
		"closed by the client": sqlClosedByRequester,
	} {
		if n := count(`SELECT count(*) FROM tickets t WHERE NOT ` + demo + ` AND ` + where); n == 0 {
			t.Errorf("no history ticket %s", ending)
		}
	}
	if n := count(`SELECT count(*) FROM tickets t WHERE NOT ` + demo + ` AND status NOT IN ('resolved', 'closed')`); n != 0 {
		t.Errorf("%d history tickets are still open", n)
	}
	if n := count(`SELECT count(*) FROM tickets t WHERE status = 'closed' AND NOT ` + sqlClosedByRequester); n != 0 {
		t.Errorf("%d tickets were closed by someone else than their requester", n)
	}
	if n := count(`SELECT count(DISTINCT date_trunc('month', created_at AT TIME ZONE 'Asia/Jakarta')) FROM tickets t WHERE NOT ` + demo); n < 2 {
		t.Errorf("history spans %d months, want at least 2", n)
	}

	// The SLA scan replays every history ticket (silently: no notifications) and finds the
	// breaches the history was built with.
	var logs bytes.Buffer
	notificationsBefore := count(`SELECT count(*) FROM notifications`)
	slaScan := tickets.NewSLAScanner(st, sla.NewService(st, nil), nil, slog.New(slog.NewTextHandler(&logs, nil)))
	if err := slaScan.Work(ctx, &river.Job[tickets.SLAScanArgs]{}); err != nil {
		t.Fatal(err)
	}
	if logs.Len() > 0 {
		t.Errorf("SLA scan: %s", logs.String())
	}
	if n := count(`SELECT count(*) FROM tickets t LEFT JOIN ticket_sla s ON s.ticket_id = t.id WHERE s.ticket_id IS NULL`); n != 0 {
		t.Errorf("%d tickets not replayed", n)
	}
	if n := count(`SELECT count(*) FROM ticket_sla s JOIN tickets t ON t.id = s.ticket_id WHERE NOT ` + demo +
		` AND (s.first_response_breached_at IS NOT NULL OR s.resolution_breached_at IS NOT NULL)`); n == 0 {
		t.Error("no history ticket breached")
	}
	if n := count(`SELECT count(*) FROM notifications`) - notificationsBefore; n != 0 {
		t.Errorf("the backfill notified %d times", n)
	}

	// No client deadline has passed yet: the demo's tests and reopen windows are all open.
	lifecycle := `SELECT count(*) FROM audit_log WHERE actor_name = '` + tickets.ActorNameLifecycle + `'`
	before := count(lifecycle)
	scan := tickets.NewLifecycleScanner(tickets.NewService(st, nil, sla.NewService(st, nil), nil), slog.New(slog.DiscardHandler))
	if err := scan.Work(ctx, &river.Job[tickets.LifecycleScanArgs]{}); err != nil {
		t.Fatal(err)
	}
	if n := count(lifecycle) - before; n != 0 {
		t.Errorf("the lifecycle scan moved %d demo tickets", n)
	}
}

func TestSeedRefusesOutsideDev(t *testing.T) {
	err := seed.Run(context.Background(), config.EnvProd, testdb.New(t), auth.NewHasher(cheapParams, 1), testBox(t), io.Discard)
	if !errors.Is(err, seed.ErrNotDev) {
		t.Fatalf("err = %v, want ErrNotDev", err)
	}
}
