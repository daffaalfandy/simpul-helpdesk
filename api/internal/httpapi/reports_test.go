package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/calendar"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/httpapi/gen"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/lang"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/report"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/reports"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testdb"
)

func (s session) slaReport(t *testing.T, query string) gen.SlaReport {
	t.Helper()
	return decode[gen.SlaReport](t, s.do(http.MethodGet, "/reports/sla"+query, nil), http.StatusOK)
}

// reportedAt moves a ticket's creation into another month.
func (te *ticketEnv) reportedAt(t *testing.T, key string, at time.Time) {
	t.Helper()
	te.exec(t, `UPDATE tickets SET created_at = $2 WHERE key = $1`, key, at)
}

// answeredAfter marks the first-response clock met after elapsed time on the clock.
func (te *ticketEnv) answeredAfter(t *testing.T, key string, elapsed time.Duration) {
	t.Helper()
	te.exec(t, `UPDATE ticket_sla SET first_response_met_at = now(), first_response_elapsed_ms = $2,
		first_response_running_since = NULL, first_response_due_at = NULL, first_response_at_risk_at = NULL
		WHERE ticket_id = (SELECT id FROM tickets WHERE key = $1)`, key, elapsed.Milliseconds())
}

func (te *ticketEnv) resolutionBreached(t *testing.T, key string) {
	t.Helper()
	te.exec(t, `UPDATE ticket_sla SET resolution_breached_at = now()
		WHERE ticket_id = (SELECT id FROM tickets WHERE key = $1)`, key)
}

func reportProject(t *testing.T, r gen.SlaReport, name string) gen.SlaReportProject {
	t.Helper()
	for _, p := range r.Projects {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("no project %q in the report", name)
	return gen.SlaReportProject{}
}

// reportRows names the report's rows "client / project", in order.
func reportRows(r gen.SlaReport) []string {
	out := make([]string, len(r.Projects))
	for i, p := range r.Projects {
		out[i] = p.Client.Name + " / " + p.Name
	}
	return out
}

// testMonth is a whole calendar month in the test organization's zone (Asia/Jakarta).
type testMonth struct {
	report.DayRange
	loc *time.Location
}

func thisMonth(t *testing.T) testMonth {
	t.Helper()
	loc := mustJakarta(t)
	return testMonth{DayRange: report.ThisMonth(calendar.DateOf(time.Now().In(loc))), loc: loc}
}

// add is the month n months later, or earlier when n is negative.
func (m testMonth) add(n int) testMonth {
	return testMonth{DayRange: report.ThisMonth(calendar.NewDate(m.From.Year, m.From.Month+time.Month(n), 1)), loc: m.loc}
}

// lastMonth is where report tests put their tickets, so they stay inside the report's 12-month
// window whenever the tests run.
func lastMonth(t *testing.T) testMonth {
	t.Helper()
	return thisMonth(t).add(-1)
}

// at is a time on a day of the month (day 0 is the last day of the month before).
func (m testMonth) at(day, hour, minute int) time.Time {
	return time.Date(m.From.Year, m.From.Month, day, hour, minute, 0, 0, m.loc)
}

// lastDayAt is a time on the month's last day.
func (m testMonth) lastDayAt(hour, minute int) time.Time { return m.at(m.To.Day, hour, minute) }

func daysQuery(from, to calendar.Date) string { return "?from=" + from.String() + "&to=" + to.String() }

// query asks for this month alone.
func (m testMonth) query() string { return daysQuery(m.From, m.To) }

// fileDays is how file names name a range: "2026-11-01-to-2026-11-30".
func fileDays(from, to calendar.Date) string { return from.String() + "-to-" + to.String() }

// longDays is how the files name a range: "1 November 2026 to 30 November 2026".
func longDays(from, to calendar.Date) string {
	return lang.English.LongDate(from.In(time.UTC)) + " to " + lang.English.LongDate(to.In(time.UTC))
}

func TestSLAReport(t *testing.T) {
	te := newTicketEnv(t)
	month := lastMonth(t)
	mid := month.at(15, 9, 0)

	quick := te.requester.report(t, incident(te.projectA, "Printer offline"))
	slow := te.requester.report(t, incident(te.projectA, "e-Office down"))
	logged := te.agent.logFor(t, te.clientA, te.requesterID, incident(te.projectA, "Called about VPN"))
	request := incident(te.projectA2, "New mailbox")
	request.Type, request.ProjectId = gen.TicketTypeRequest, nil
	unanswered := te.requester.report(t, request)
	// The team finishes one, the client ends two: one while it was open, one that was done already.
	te.move(t, quick.Key, gen.TicketStatusResolved)
	te.move(t, logged.Key, gen.TicketStatusResolved)
	for _, k := range []string{logged.Key, unanswered.Key} {
		decode[gen.Ticket](t, te.requester.close(k), http.StatusOK)
	}
	for _, k := range []string{quick.Key, slow.Key, logged.Key, unanswered.Key} {
		te.reportedAt(t, k, mid)
	}
	te.answeredAfter(t, quick.Key, 10*time.Minute)
	te.answeredAfter(t, slow.Key, 30*time.Minute)
	te.answeredAfter(t, logged.Key, 0)
	te.resolutionBreached(t, slow.Key)
	// Answered late as well: still one breached ticket.
	te.exec(t, `UPDATE ticket_sla SET first_response_breached_at = now() WHERE ticket_id = $1`, slow.Id)

	// Month edges are local midnight in the organisation's time zone.
	monthEnd := te.otherRequester.report(t, incident(te.projectB, "Router down"))
	te.reportedAt(t, monthEnd.Key, month.lastDayAt(23, 30))
	nextMonthStart := te.otherRequester.report(t, incident(te.projectB, "Switch down"))
	te.reportedAt(t, nextMonthStart.Key, month.add(1).at(1, 0, 0))
	// This ticket's project ran its clock while waiting on the client.
	te.exec(t, `UPDATE tickets SET sla_snapshot = jsonb_set(sla_snapshot, '{pauseOnWaitingClient}', 'false') WHERE key = $1`,
		monthEnd.Key)

	r := te.supervisor.slaReport(t, month.query())
	current := thisMonth(t)
	if r.From.String() != month.From.String() || r.To.String() != month.To.String() || r.ToDate {
		t.Fatalf("days = %s..%s, toDate = %v", r.From, r.To, r.ToDate)
	}
	if want := current.add(-report.MonthsBack).From.String(); r.OldestDay.String() != want {
		t.Errorf("oldest = %s, want %s", r.OldestDay, want)
	}
	if r.TargetPercent != report.TargetPercent {
		t.Errorf("target = %v", r.TargetPercent)
	}
	tot := r.Totals
	if tot.Tickets != 5 || tot.Incidents != 4 || tot.Requests != 1 || tot.Breaches != 1 {
		t.Errorf("totals = %+v, want 5 tickets (4 incidents, 1 request), 1 breach", tot)
	}
	if tot.Done != 1 || tot.Closed != 2 {
		t.Errorf("done = %d, closed = %d; want 1 and 2", tot.Done, tot.Closed)
	}
	if tot.WithinSlaPercent == nil || *tot.WithinSlaPercent != 80 {
		t.Errorf("within = %v, want 80", tot.WithinSlaPercent)
	}
	// Portal reports answered after 10 and 30 minutes; the logged ticket stays out.
	if tot.AvgFirstResponseMs == nil || *tot.AvgFirstResponseMs != (20*time.Minute).Milliseconds() {
		t.Errorf("avg first response = %v ms, want 20 min", tot.AvgFirstResponseMs)
	}
	// The service request went to the client's default project, e-Office.
	a := reportProject(t, r, "e-Office")
	if a.Client.Id != te.clientA || a.Client.Name != requesterClient || !a.Active ||
		a.Figures.Tickets != 4 || a.Figures.Breaches != 1 || a.Figures.Done != 1 || a.Figures.Closed != 2 || !a.BelowTarget {
		t.Errorf("%s = %+v, below target %v; want %s's, 4 tickets, 1 breach, below target", a.Name, a.Figures, a.BelowTarget, requesterClient)
	}
	b := reportProject(t, r, "Network & infra support")
	if b.Figures.Tickets != 1 || b.BelowTarget || b.Figures.AvgFirstResponseMs != nil {
		t.Errorf("%s = %+v; want only the month-end ticket, on target, no average", b.Name, b.Figures)
	}
	// Busiest first; a project without tickets is still listed.
	want := []string{requesterClient + " / e-Office", otherClient + " / Network & infra support", requesterClient + " / Email"}
	if got := reportRows(r); !slices.Equal(got, want) {
		t.Errorf("rows = %v, want %v", got, want)
	}
	if r.ProjectsWithTickets != 2 || r.ProjectsBelowTarget != 1 {
		t.Errorf("projects with tickets = %d, below target = %d", r.ProjectsWithTickets, r.ProjectsBelowTarget)
	}
	if r.WaitingPause == nil || *r.WaitingPause != gen.SlaWaitingPauseSome {
		t.Errorf("waitingPause = %v, want some", r.WaitingPause)
	}

	// Without days: the current month, to date. Admins may read it too.
	running := te.admin.slaReport(t, "")
	if running.From.String() != current.From.String() || running.To.String() != current.To.String() || !running.ToDate {
		t.Errorf("default days = %s..%s (to date %v), want %s", running.From, running.To, running.ToDate, current.query())
	}

	// A range can start and end on any day, both included.
	days := te.supervisor.slaReport(t, daysQuery(month.From, month.To.AddDays(-1)))
	if days.Totals.Tickets != 4 {
		t.Errorf("without the last day = %d tickets, want 4", days.Totals.Tickets)
	}
	if last := te.supervisor.slaReport(t, daysQuery(month.To, month.To)); last.Totals.Tickets != 1 || last.ToDate {
		t.Errorf("the last day alone = %d tickets (to date %v), want 1", last.Totals.Tickets, last.ToDate)
	}

	// Every project is listed, even without tickets in the range.
	empty := te.supervisor.slaReport(t, month.add(-1).query())
	if empty.Totals.Tickets != 0 || empty.Totals.WithinSlaPercent != nil || empty.WaitingPause != nil ||
		len(empty.Projects) != len(r.Projects) || empty.ProjectsWithTickets != 0 || empty.ProjectsBelowTarget != 0 {
		t.Errorf("empty range = %+v", empty)
	}
}

// A hidden project shows only in months it has tickets; its tickets count in the totals.
func TestSLAReportHiddenProjects(t *testing.T) {
	te := newTicketEnv(t)
	legacy := testdb.Project(t, te.st, te.clientA, "Legacy portal", false)
	archive := testdb.Project(t, te.st, te.clientB, "Archive", false)
	old := te.requester.report(t, incident(legacy, "Old portal down"))
	te.exec(t, `UPDATE projects SET active = false WHERE id = ANY($1)`, []uuid.UUID{legacy, archive})

	r := te.supervisor.slaReport(t, "")
	want := []string{requesterClient + " / Legacy portal", otherClient + " / Network & infra support",
		requesterClient + " / e-Office", requesterClient + " / Email"}
	if got := reportRows(r); !slices.Equal(got, want) {
		t.Errorf("rows = %v, want %v (hidden Archive left out)", got, want)
	}
	if p := reportProject(t, r, "Legacy portal"); p.Active || p.Figures.Tickets != 1 {
		t.Errorf("Legacy portal = active %v, %+v; want hidden with 1 ticket", p.Active, p.Figures)
	}
	if r.Totals.Tickets != 1 || r.ProjectsWithTickets != 1 {
		t.Errorf("totals = %+v, with tickets = %d", r.Totals, r.ProjectsWithTickets)
	}

	// Moved to another month, the hidden project drops off this one.
	te.reportedAt(t, old.Key, time.Now().AddDate(0, -2, 0))
	r = te.supervisor.slaReport(t, "")
	if got := reportRows(r); slices.Contains(got, requesterClient+" / Legacy portal") || len(got) != 3 {
		t.Errorf("rows without its tickets = %v", got)
	}
	// A hidden project still has its PDF.
	if rec := te.supervisor.do(http.MethodGet, "/reports/sla/projects/"+archive.String()+"/pdf", nil); rec.Code != http.StatusOK {
		t.Errorf("hidden project's PDF: status %d", rec.Code)
	}
}

func mustJakarta(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestSLAReportAccessAndDays(t *testing.T) {
	te := newTicketEnv(t)
	for name, s := range map[string]session{"agent": te.agent, "requester": te.requester} {
		if rec := s.do(http.MethodGet, "/reports/sla", nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", name, rec.Code)
		}
	}
	for _, q := range []string{"?from=2026-13-01", "?to=2026-02-30", "?from=2026-11", "?to=26-10-01"} {
		expectProblem(t, te.supervisor.do(http.MethodGet, "/reports/sla"+q, nil), http.StatusBadRequest, apperr.CodeInvalidRequest)
	}
	now := thisMonth(t)
	today := calendar.DateOf(time.Now().In(now.loc))
	oldest := now.add(-report.MonthsBack)
	refused := []struct {
		query, code string
	}{
		{daysQuery(now.From, now.To.AddDays(1)), apperr.CodeDateInFuture},
		{now.add(1).query(), apperr.CodeDateInFuture},
		{daysQuery(oldest.From.AddDays(-1), today), apperr.CodeDateOutOfRange},
		{daysQuery(today, today.AddDays(-1)), apperr.CodeInvalidDateRange},
		// Half a range says too little.
		{"?from=" + now.From.String(), apperr.CodeInvalidDateRange},
		{"?to=" + today.String(), apperr.CodeInvalidDateRange},
	}
	for _, path := range []string{"/reports/sla", "/reports/sla/excel", "/reports/sla/projects/" + te.projectA.String() + "/pdf"} {
		for _, r := range refused {
			expectProblem(t, te.supervisor.do(http.MethodGet, path+r.query, nil), http.StatusBadRequest, r.code)
		}
	}
	// The oldest day is still served, as the start of the whole window.
	r := te.supervisor.slaReport(t, daysQuery(oldest.From, now.To))
	if r.From.String() != oldest.From.String() || r.OldestDay.String() != oldest.From.String() || r.To.String() != now.To.String() || !r.ToDate {
		t.Errorf("whole window = %s..%s (oldest %s, to date %v)", r.From, r.To, r.OldestDay, r.ToDate)
	}
}

// pdfInfoText is text as gopdf writes it in the PDF's document properties: UTF-16BE in hex.
func pdfInfoText(s string) []byte {
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", u)
	}
	b.WriteString(">")
	return []byte(b.String())
}

// A range counts the tickets reported on its days, and the files cover and name the range.
func TestSLAReportDayRange(t *testing.T) {
	te := newTicketEnv(t)
	now := thisMonth(t)
	prev, before := now.add(-1), now.add(-2)
	current := te.requester.report(t, incident(te.projectA, "Printer offline"))
	last := te.requester.report(t, incident(te.projectA, "e-Office down"))
	te.reportedAt(t, last.Key, prev.at(15, 0, 0))
	te.resolutionBreached(t, last.Key)
	older := te.otherRequester.report(t, incident(te.projectB, "Router down"))
	te.reportedAt(t, older.Key, before.at(15, 0, 0))

	from, to := prev.From, now.To
	query := daysQuery(from, to)
	both := te.supervisor.slaReport(t, query)
	if both.From.String() != from.String() || both.To.String() != to.String() || !both.ToDate {
		t.Errorf("days = %s..%s (to date %v), want %s to date", both.From, both.To, both.ToDate, query)
	}
	if tot := both.Totals; tot.Tickets != 2 || tot.Breaches != 1 || both.ProjectsWithTickets != 1 {
		t.Errorf("two months = %+v with tickets on %d projects; want 2 tickets, 1 breach, 1 project", tot, both.ProjectsWithTickets)
	}
	if p := reportProject(t, both, "e-Office"); p.Figures.Tickets != 2 {
		t.Errorf("e-Office over two months = %d tickets, want 2", p.Figures.Tickets)
	}
	if p := reportProject(t, both, "Network & infra support"); p.Figures.Tickets != 0 {
		t.Errorf("the ticket before the range counted: %d", p.Figures.Tickets)
	}

	span := longDays(from, to) + " (to date)"
	rec := te.supervisor.do(http.MethodGet, "/reports/sla/excel"+query, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Excel: status %d: %s", rec.Code, rec.Body)
	}
	if got, want := rec.Header().Get("Content-Disposition"), "attachment; filename=sla-report-"+fileDays(from, to)+".xlsx"; got != want {
		t.Errorf("Excel Content-Disposition = %q, want %q", got, want)
	}
	f, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	cells := map[string]string{"Summary!A2": "SLA report · " + span, "Tickets!A2": last.Key, "Tickets!A3": current.Key, "Tickets!A4": ""}
	for ref, want := range cells {
		sheet, cell, _ := strings.Cut(ref, "!")
		if got, err := f.GetCellValue(sheet, cell); err != nil || got != want {
			t.Errorf("Excel %s = %q (%v), want %q", ref, got, err, want)
		}
	}

	path := "/reports/sla/projects/" + te.projectA.String() + "/pdf" + query
	rec = te.supervisor.do(http.MethodGet, path, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("PDF: status %d: %s", rec.Code, rec.Body)
	}
	want := "attachment; filename=sla-report-" + fileDays(from, to) + "-dinas-kominfo-jambi-e-office.pdf"
	if got := rec.Header().Get("Content-Disposition"); got != want {
		t.Errorf("PDF Content-Disposition = %q, want %q", got, want)
	}
	if title := pdfInfoText("SLA report · " + span + " · " + requesterClient + " · e-Office"); !bytes.Contains(rec.Body.Bytes(), title) {
		t.Errorf("the PDF's title does not name %q", span)
	}
}

func TestSLAReportExcel(t *testing.T) {
	te := newTicketEnv(t)
	month := lastMonth(t)
	formula := te.requester.report(t, incident(te.projectA, `=HYPERLINK("http://evil.test","Click")`))
	te.reportedAt(t, formula.Key, month.at(15, 9, 0))
	te.answeredAfter(t, formula.Key, 16*time.Minute)
	closed := te.requester.report(t, incident(te.projectA, "Printer offline"))
	te.reportedAt(t, closed.Key, month.at(16, 9, 0))
	decode[gen.Ticket](t, te.requester.close(closed.Key), http.StatusOK)

	for name, s := range map[string]session{"agent": te.agent, "requester": te.requester} {
		if rec := s.do(http.MethodGet, "/reports/sla/excel", nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", name, rec.Code)
		}
	}
	rec := te.supervisor.do(http.MethodGet, "/reports/sla/excel"+month.query(), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	h := rec.Header()
	if got := h.Get("Content-Type"); got != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := h.Get("Content-Disposition"); got != "attachment; filename=sla-report-"+fileDays(month.From, month.To)+".xlsx" {
		t.Errorf("Content-Disposition = %q", got)
	}
	if h.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", h.Get("Cache-Control"))
	}

	f, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if got := f.GetSheetList(); !slices.Equal(got, []string{"Summary", "Tickets"}) {
		t.Fatalf("sheets = %v", got)
	}
	cell := func(sheet, ref string) string {
		t.Helper()
		v, err := f.GetCellValue(sheet, ref)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := cell("Summary", "A2"); got != "SLA report · "+longDays(month.From, month.To) {
		t.Errorf("heading = %q", got)
	}
	if got := cell("Summary", "H6"); got != "Projects below target" {
		t.Errorf("KPI header = %q", got)
	}
	if got := []string{cell("Summary", "D6"), cell("Summary", "D7"), cell("Summary", "E6"), cell("Summary", "E7")}; !slices.Equal(got, []string{"Done", "0", "Closed", "1"}) {
		t.Errorf("KPI endings = %v", got)
	}
	if got := []string{cell("Summary", "G9"), cell("Summary", "G10"), cell("Summary", "H9"), cell("Summary", "H10")}; !slices.Equal(got, []string{"Done", "0", "Closed", "1"}) {
		t.Errorf("e-Office's endings = %v", got)
	}
	header := []string{cell("Summary", "A9"), cell("Summary", "B9"), cell("Summary", "C9"), cell("Summary", "J9")}
	if want := []string{"Client", "Project", "Contract no.", "Within SLA"}; !slices.Equal(header, want) {
		t.Errorf("project header = %v, want %v", header, want)
	}
	// One row per project, the busiest first, then by client and project name.
	var rows []string
	for r := 10; r <= 13; r++ {
		row := strconv.Itoa(r)
		rows = append(rows, cell("Summary", "A"+row)+" / "+cell("Summary", "B"+row)+" / "+cell("Summary", "J"+row))
	}
	want := []string{
		requesterClient + " / e-Office / 100.0%", otherClient + " / Network & infra support / No tickets",
		requesterClient + " / Email / No tickets", " /  / ",
	}
	if !slices.Equal(rows, want) {
		t.Errorf("project rows = %q, want %q", rows, want)
	}
	if panes, err := f.GetPanes("Summary"); err != nil || !panes.Freeze || panes.YSplit != 9 {
		t.Errorf("Summary panes = %+v, %v; want frozen through the project header (row 9)", panes, err)
	}
	if got := cell("Tickets", "B2") + " / " + cell("Tickets", "C2"); got != requesterClient+" / e-Office" {
		t.Errorf("ticket's client and project = %q", got)
	}
	if got := cell("Tickets", "I1"); got != "Reported (Asia/Jakarta)" {
		t.Errorf("reported header = %q", got)
	}
	if got := cell("Tickets", "A2"); got != formula.Key {
		t.Errorf("first ticket = %q, want %s", got, formula.Key)
	}
	if got := cell("Tickets", "I2"); got != month.at(15, 9, 0).Format("2006-01-02 15:04") {
		t.Errorf("reported = %q, want local time", got)
	}
	if got := []string{cell("Tickets", "H3"), cell("Tickets", "L1")}; !slices.Equal(got, []string{"Closed", "Completed (Asia/Jakarta)"}) {
		t.Errorf("closed ticket's status and the completion header = %v", got)
	}
	if cell("Tickets", "L3") == "" || cell("Tickets", "L2") != "" {
		t.Errorf("completed: open ticket %q, closed one %q", cell("Tickets", "L2"), cell("Tickets", "L3"))
	}
	if got := cell("Tickets", "K2"); got != "16" {
		t.Errorf("time to first response = %q, want 16", got)
	}
	// A subject that looks like a formula is stored as text.
	if got, _ := f.GetCellFormula("Tickets", "G2"); got != "" {
		t.Errorf("subject became a formula: %q", got)
	}
	if got := cell("Tickets", "G2"); got != formula.Subject {
		t.Errorf("subject = %q", got)
	}
}

func TestSLAReportPDF(t *testing.T) {
	te := newTicketEnv(t)
	month := lastMonth(t)
	tk := te.requester.report(t, incident(te.projectA, "Printer offline"))
	te.reportedAt(t, tk.Key, month.at(15, 9, 0))

	path := "/reports/sla/projects/" + te.projectA.String() + "/pdf" + month.query()
	for name, s := range map[string]session{"agent": te.agent, "requester": te.requester} {
		if rec := s.do(http.MethodGet, path, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", name, rec.Code)
		}
	}
	rec := te.supervisor.do(http.MethodGet, path, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/pdf" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != "attachment; filename=sla-report-"+fileDays(month.From, month.To)+"-dinas-kominfo-jambi-e-office.pdf" {
		t.Errorf("Content-Disposition = %q", got)
	}
	if !bytes.HasPrefix(rec.Body.Bytes(), []byte("%PDF-")) {
		t.Errorf("body is not a PDF")
	}
	// A project without tickets still gets its report.
	if rec := te.admin.do(http.MethodGet, "/reports/sla/projects/"+te.projectB.String()+"/pdf"+month.query(), nil); rec.Code != http.StatusOK {
		t.Errorf("project without tickets: status %d", rec.Code)
	}
	expectProblem(t, te.supervisor.do(http.MethodGet, "/reports/sla/projects/"+uuid.NewString()+"/pdf", nil), http.StatusNotFound, apperr.CodeNotFound)

	// Another organization's project is not found, even for an Administrator.
	org2 := te.secondOrganization(t, "PT Mitra Data", "MD")
	foreignClient, err := te.st.Q().UpsertClient(context.Background(), db.UpsertClientParams{OrganizationID: org2, Name: "Dinas Kesehatan"})
	if err != nil {
		t.Fatal(err)
	}
	foreign := testdb.Project(t, te.st, foreignClient, "SIMRS", true)
	for _, s := range []session{te.supervisor, te.admin} {
		expectProblem(t, s.do(http.MethodGet, "/reports/sla/projects/"+foreign.String()+"/pdf", nil), http.StatusNotFound, apperr.CodeNotFound)
	}
}

// One project's PDF holds only that project's tickets, so a client never sees another's numbers.
func TestSLAReportPDFTickets(t *testing.T) {
	te := newTicketEnv(t)
	ctx := context.Background()
	own := te.requester.report(t, incident(te.projectA, "Printer offline"))
	te.requester.report(t, incident(te.projectA2, "Mailbox full"))
	te.otherRequester.report(t, incident(te.projectB, "Router down"))

	svc := reports.NewService(te.st)
	f, err := svc.ProjectPDF(ctx, lang.English, te.org, te.projectA, reports.Days{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(f.Body, []byte("%PDF-")) {
		t.Fatal("not a PDF")
	}
	rows, err := te.st.Q().ListReportTickets(ctx, db.ListReportTicketsParams{
		OrganizationID: te.org, PeriodStart: time.Now().Add(-time.Hour), PeriodEnd: time.Now().Add(time.Hour), ProjectID: &te.projectA,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Key != own.Key || rows[0].ClientName != requesterClient {
		t.Errorf("project rows = %+v, want only %s", rows, own.Key)
	}
	if r := rows[0]; r.RequesterName == "" || r.AssigneeName != nil || r.ResolutionBudgetMs == nil {
		t.Errorf("row = %+v, want its requester, no assignee yet and its SLA targets", r)
	}
}

// heldFor sets how long a ticket's finished holds lasted on its SLA clock.
func (te *ticketEnv) heldFor(t *testing.T, tk gen.Ticket, d time.Duration) {
	t.Helper()
	decode[gen.Ticket](t, te.requester.hold(tk.Key, ""), http.StatusOK)
	decode[gen.Ticket](t, te.requester.resume(tk.Key), http.StatusOK)
	te.exec(t, `UPDATE ticket_sla SET held_ms = $2 WHERE ticket_id = $1`, tk.Id, d.Milliseconds())
}

// The report shows time on hold, the same on the page and in the files, and counts a hold still
// open up to now on the ticket's own clock.
func TestSLAReportHolds(t *testing.T) {
	te := newTicketEnv(t)
	none := te.supervisor.slaReport(t, "").Totals
	if none.HeldTickets != 0 || none.HeldMs != 0 {
		t.Fatalf("without holds = %+v", none)
	}

	finished := te.requester.report(t, incident(te.projectA, "Printer offline"))
	te.heldFor(t, finished, 80*time.Minute)
	always := gen.SlaCalendarAlways
	in := incident(te.projectA, "Whole office offline")
	in.SlaCalendar = &always
	open := te.requester.report(t, in)
	decode[gen.Ticket](t, te.requester.hold(open.Key, ""), http.StatusOK)
	te.exec(t, `UPDATE tickets SET sla_held_since = now() - interval '3 hours' WHERE key = $1`, open.Key)
	te.requester.report(t, incident(te.projectA, "Never held"))
	elsewhere := te.otherRequester.report(t, incident(te.projectB, "Router down"))
	decode[gen.Ticket](t, te.otherRequester.hold(elsewhere.Key, ""), http.StatusOK)
	// This client works only on a day that isn't today: its hold takes no working time.
	tomorrow := time.Now().In(mustJakarta(t)).AddDate(0, 0, 1).Weekday()
	in2 := gen.ClientBusinessHoursInput{Hours: &gen.BusinessHoursInput{Weekdays: []gen.Weekday{everyDay[tomorrow]}, Opens: "08:00", Closes: "17:00"}}
	decode[gen.Client](t, te.admin.do(http.MethodPut, hoursPath(te.clientB), in2), http.StatusOK)

	r := te.supervisor.slaReport(t, "")
	a, b := reportProject(t, r, "e-Office").Figures, reportProject(t, r, "Network & infra support").Figures
	const wantMinutes = 80 + 180
	if got := a.HeldMs / time.Minute.Milliseconds(); a.HeldTickets != 2 || got != wantMinutes {
		t.Errorf("e-Office = %d tickets for %d min, want 2 for %d", a.HeldTickets, got, wantMinutes)
	}
	if b.HeldTickets != 1 || b.HeldMs != 0 {
		t.Errorf("a hold outside the client's hours = %d tickets for %d ms, want 1 for 0", b.HeldTickets, b.HeldMs)
	}
	if r.Totals.HeldTickets != 3 || r.Totals.HeldMs/time.Minute.Milliseconds() != wantMinutes {
		t.Errorf("totals = %+v", r.Totals)
	}

	rec := te.supervisor.do(http.MethodGet, "/reports/sla/excel", nil)
	f, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	want := map[string]string{
		"Summary!J6": "Tickets on hold", "Summary!K6": "Hold time (min)", "Summary!J7": "3", "Summary!K7": strconv.Itoa(wantMinutes),
		"Summary!L9": "Tickets on hold", "Summary!M9": "Hold time (min)", "Summary!N9": "Below target",
		"Summary!A10": requesterClient, "Summary!L10": "2", "Summary!M10": strconv.Itoa(wantMinutes),
		"Tickets!P1": "Hold time (min)", "Tickets!P2": "80", "Tickets!P3": "180", "Tickets!P4": "", "Tickets!P5": "0",
	}
	for ref, w := range want {
		sheet, cell, _ := strings.Cut(ref, "!")
		if got, err := f.GetCellValue(sheet, cell); err != nil || got != w {
			t.Errorf("%s = %q, want %q (%v)", ref, got, w, err)
		}
	}
	rows, err := f.GetRows("Summary")
	if err != nil {
		t.Fatal(err)
	}
	note := "3 tickets were on hold for 4h 20m in total, counted on each ticket's own SLA hours. That time isn't part of the SLA."
	if !slices.ContainsFunc(rows, func(r []string) bool { return len(r) > 0 && r[0] == note }) {
		t.Errorf("no footnote on holds in %q", rows)
	}
	if rec := te.supervisor.do(http.MethodGet, "/reports/sla/projects/"+te.projectA.String()+"/pdf", nil); rec.Code != http.StatusOK {
		t.Errorf("PDF: %d %s", rec.Code, rec.Body)
	}
}

// The files are in the reader's language, whatever the organization's default.
func TestSLAReportFilesFollowTheLanguage(t *testing.T) {
	te := newTicketEnv(t)
	month := lastMonth(t)
	tk := te.requester.report(t, incident(te.projectA, "Printer offline"))
	te.reportedAt(t, tk.Key, month.at(15, 9, 0))
	me := decode[gen.Me](t, te.supervisor.do(http.MethodPut, "/me/language", gen.SetMyLanguageJSONRequestBody{Language: gen.LanguageId}), http.StatusOK)
	if me.Language != gen.LanguageId {
		t.Fatalf("language = %q", me.Language)
	}

	days := month.From.String() + "-sampai-" + month.To.String()
	rec := te.supervisor.do(http.MethodGet, "/reports/sla/excel"+month.query(), nil)
	if got, want := rec.Header().Get("Content-Disposition"), "attachment; filename=laporan-sla-"+days+".xlsx"; got != want {
		t.Errorf("Excel Content-Disposition = %q, want %q", got, want)
	}
	f, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	span := lang.Indonesian.LongDate(month.From.In(time.UTC)) + " sampai " + lang.Indonesian.LongDate(month.To.In(time.UTC))
	if got, _ := f.GetCellValue("Ringkasan", "A2"); got != "Laporan SLA · "+span {
		t.Errorf("Excel heading = %q", got)
	}
	if got, _ := f.GetCellValue("Tiket", "H2"); got != "Baru" {
		t.Errorf("Excel status = %q", got)
	}

	rec = te.supervisor.do(http.MethodGet, "/reports/sla/projects/"+te.projectA.String()+"/pdf"+month.query(), nil)
	if got, want := rec.Header().Get("Content-Disposition"), "attachment; filename=laporan-sla-"+days+"-dinas-kominfo-jambi-e-office.pdf"; got != want {
		t.Errorf("PDF Content-Disposition = %q, want %q", got, want)
	}
	if title := pdfInfoText("Laporan SLA · " + span + " · " + requesterClient + " · e-Office"); !bytes.Contains(rec.Body.Bytes(), title) {
		t.Error("the PDF's title is not in Indonesian")
	}
	// Another reader of the same organization keeps theirs.
	rec = te.admin.do(http.MethodGet, "/reports/sla/excel"+month.query(), nil)
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "sla-report-") {
		t.Errorf("the administrator's file = %q", got)
	}
}
