package reports

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/calendar"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/lang"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/priorities"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/report"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testlabels"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/ticket"
)

// pdfOutEnv names a directory to keep the rendered PDFs in, for a look by eye.
const pdfOutEnv = "SIMDESK_REPORT_PDF_DIR"

func testPeriod(t *testing.T) Period {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	p := Period{Range: report.ThisMonth(calendar.NewDate(2026, time.October, 1)), Location: loc}
	p.Start, p.End = p.Range.Bounds(loc)
	return p
}

func testProject() db.ListReportProjectsRow {
	no := "027/KOMINFO-JMB/2026"
	start, end := calendar.NewDate(2026, time.January, 1), calendar.NewDate(2026, time.December, 31)
	return db.ListReportProjectsRow{
		ID: uuid.New(), Name: "e-Office", Active: true, ClientID: uuid.New(), ClientName: "Dinas Kominfo Jambi",
		ContractNo: &no, ContractStart: &start, ContractEnd: &end,
	}
}

// testPriorities are the built-in priority names of l.
func testPriorities(l lang.Language) map[sla.Priority]string {
	names := map[sla.Priority]string{}
	for _, p := range sla.Priorities {
		names[p] = priorities.Name(l, p, nil)
	}
	return names
}

func testRows(project db.ListReportProjectsRow, start time.Time, n int) []db.ListReportTicketsRow {
	subjects := []string{
		"Cannot sign in to e-Office after the password reset",
		"Disposisi surat tidak muncul di kotak masuk kepala bidang sejak pembaruan sistem kemarin sore 🙏",
		"=HYPERLINK(\"http://evil.test\")",
		"Short",
	}
	assignees := []string{"Rina Pratiwi", "Adi Saputra", "Yoga Hidayat"}
	item := "VPN / remote access"
	responseTarget, resolveTarget := (30 * time.Minute).Milliseconds(), (4 * time.Hour).Milliseconds()
	rows := make([]db.ListReportTicketsRow, n)
	for i := range rows {
		created := start.Add(time.Duration(i) * 7 * time.Hour)
		answered := created.Add(20 * time.Minute)
		used := (time.Duration(i%5+1) * 10 * time.Minute).Milliseconds()
		row := db.ListReportTicketsRow{
			ID: uuid.New(), Key: fmt.Sprintf("HD-%d", 24000+i), ClientID: project.ClientID, ClientName: project.ClientName,
			ProjectID: project.ID, ProjectName: project.Name, RequesterName: "Hendra Gunawan",
			Type: string(ticket.TypeIncident), Channel: string(ticket.ChannelPortal), Status: string(ticket.StatusClosed),
			Priority: string(sla.Priorities[i%len(sla.Priorities)]), Subject: subjects[i%len(subjects)], CreatedAt: created,
			FirstResponseAt: &answered, FirstResponseMetAt: &answered, FirstResponseElapsedMs: &used, FirstResponseBudgetMs: &responseTarget,
			ResolutionBudgetMs: &resolveTarget, PausesWhileWaiting: true,
		}
		if used > responseTarget {
			row.FirstResponseBreachedAt = &answered
		}
		if i%3 == 0 {
			row.Type, row.CatalogItemName = string(ticket.TypeRequest), &item
		}
		if i%6 != 5 {
			row.AssigneeName = &assignees[i%len(assignees)]
		}
		if i%11 != 0 {
			hours := time.Duration(i%6+1) * time.Hour
			resolved, onClock := created.Add(9*hours+10*time.Minute), hours.Milliseconds()
			row.ResolvedAt, row.ResolutionMetAt, row.ResolutionElapsedMs = &resolved, &resolved, &onClock
			if onClock > resolveTarget {
				row.ResolutionBreachedAt = &resolved
			}
		} else {
			row.Status = string(ticket.StatusInProgress)
			if i%2 == 0 {
				row.SlaHeldSince = &answered
			}
		}
		if i%4 == 2 {
			row.WasHeld, row.HeldMs = true, (time.Duration(i+1) * 80 * time.Minute).Milliseconds()
		}
		rows[i] = row
	}
	return rows
}

func TestRenderPDF(t *testing.T) {
	period := testPeriod(t)
	project := testProject()
	note := "Data stored in Indonesia."
	tests := []struct {
		name      string
		rows      int
		wantPages int
	}{
		{"no tickets", 0, 1},
		{"a few tickets, the notes on a second page", 5, 2},
		{"a month that runs over several pages", 90, 8},
	}
	for _, l := range lang.Languages {
		for _, tt := range tests {
			t.Run(string(l)+" "+tt.name, func(t *testing.T) {
				d := exportData{
					Period: period, Lang: l, Generated: time.Date(2026, time.November, 16, 7, 5, 0, 0, time.UTC),
					Org:  db.GetOrganizationRow{Name: "PT Vendor Teknologi", FooterNote: &note},
					Rows: testRows(project, period.Start, tt.rows),
				}
				body, pages, err := renderPDF(d, project, testPriorities(l))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.HasPrefix(body, []byte("%PDF-")) {
					t.Fatalf("not a PDF: %q", body[:min(len(body), 16)])
				}
				if pages != tt.wantPages {
					t.Errorf("pages = %d, want %d", pages, tt.wantPages)
				}
				if dir := os.Getenv(pdfOutEnv); dir != "" {
					if err := os.WriteFile(fmt.Sprintf("%s/%s-%d-tickets.pdf", dir, l, tt.rows), body, 0o600); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}

func TestPDFFileName(t *testing.T) {
	period := testPeriod(t)
	tests := []struct {
		client, project, want string
	}{
		{"Dinas Kominfo Jambi", "e-Office", "sla-report-2026-10-01-to-2026-10-31-dinas-kominfo-jambi-e-office.pdf"},
		{"Bappeda Prov. Riau", "SIPD (lama)", "sla-report-2026-10-01-to-2026-10-31-bappeda-prov-riau-sipd-lama.pdf"},
		{"日本", "e-Office", "sla-report-2026-10-01-to-2026-10-31-e-office.pdf"},
		{"Dinas Kominfo Jambi", "日本", "sla-report-2026-10-01-to-2026-10-31-dinas-kominfo-jambi.pdf"},
	}
	for _, tt := range tests {
		p := testProject()
		p.ClientName, p.Name = tt.client, tt.project
		f, err := buildPDF(exportData{Period: period, Lang: lang.English}, p, testPriorities(lang.English))
		if err != nil {
			t.Fatal(err)
		}
		if f.Filename != tt.want {
			t.Errorf("file name for %q / %q = %q, want %q", tt.client, tt.project, f.Filename, tt.want)
		}
	}
	p := testProject()
	p.ClientName, p.Name = "日本", "東京"
	f, err := buildPDF(exportData{Period: period, Lang: lang.English}, p, testPriorities(lang.English))
	if err != nil {
		t.Fatal(err)
	}
	if want := "sla-report-2026-10-01-to-2026-10-31-" + p.ID.String() + ".pdf"; f.Filename != want {
		t.Errorf("file name without ASCII letters = %q, want %q", f.Filename, want)
	}
}

func TestPeriodLabels(t *testing.T) {
	oct1, oct31 := calendar.NewDate(2026, time.October, 1), calendar.NewDate(2026, time.October, 31)
	tests := []struct {
		name                    string
		l                       lang.Language
		r                       report.DayRange
		toDate                  bool
		period, noTickets, file string
	}{
		{"a range", lang.English, report.DayRange{From: oct1, To: oct31}, false, "1 October 2026 to 31 October 2026",
			"No tickets reported from 1 October 2026 to 31 October 2026.", "sla-report-2026-10-01-to-2026-10-31.xlsx"},
		{"a range to date", lang.English, report.DayRange{From: oct1, To: oct31}, true, "1 October 2026 to 31 October 2026 (to date)",
			"No tickets reported from 1 October 2026 to 31 October 2026 (to date).", "sla-report-2026-10-01-to-2026-10-31.xlsx"},
		{"one day", lang.English, report.DayRange{From: oct1, To: oct1}, false, "1 October 2026",
			"No tickets reported on 1 October 2026.", "sla-report-2026-10-01.xlsx"},
		{"Indonesian", lang.Indonesian, report.DayRange{From: oct1, To: oct31}, true, "1 Oktober 2026 sampai 31 Oktober 2026 (masih berjalan)",
			"Tidak ada tiket yang dilaporkan dari 1 Oktober 2026 sampai 31 Oktober 2026 (masih berjalan).",
			"laporan-sla-2026-10-01-sampai-2026-10-31.xlsx"},
	}
	for _, tt := range tests {
		c := newCopywriter(tt.l)
		p := Period{Range: tt.r, ToDate: tt.toDate}
		if got := c.period(p); got != tt.period {
			t.Errorf("%s: period = %q, want %q", tt.name, got, tt.period)
		}
		if got := c.text(labelNoTickets, c.periodArgs(p)); got != tt.noTickets {
			t.Errorf("%s: no tickets = %q, want %q", tt.name, got, tt.noTickets)
		}
		if got := c.fileName(tt.r, "", excelExt); got != tt.file {
			t.Errorf("%s: file = %q, want %q", tt.name, got, tt.file)
		}
		if c.err != nil {
			t.Fatal(c.err)
		}
	}
}

func TestLabelFilesMatch(t *testing.T) {
	testlabels.Check(t, labelFiles, labelsFormat)
}

func TestNumbersPerLanguage(t *testing.T) {
	tests := []struct {
		l                       lang.Language
		percent, span, calendar string
	}{
		{lang.English, "95.3", "26h 5m", "1d 2h 5m"},
		{lang.Indonesian, "95,3", "26 jam 5 mnt", "1 hr 2 jam 5 mnt"},
	}
	const d = 26*time.Hour + 5*time.Minute
	for _, tt := range tests {
		c := newCopywriter(tt.l)
		if got := c.percent(95.25); got != tt.percent {
			t.Errorf("%s percent = %q, want %q", tt.l, got, tt.percent)
		}
		if got := c.span(d); got != tt.span {
			t.Errorf("%s span = %q, want %q", tt.l, got, tt.span)
		}
		if got := c.calendarSpan(d); got != tt.calendar {
			t.Errorf("%s calendar span = %q, want %q", tt.l, got, tt.calendar)
		}
		if c.err != nil {
			t.Fatal(c.err)
		}
	}
}

// A header may wrap between words, never inside one ("Complete / d At").
func TestHeadersKeepWordsWhole(t *testing.T) {
	for _, l := range lang.Languages {
		w, err := newPDFWriter(l)
		if err != nil {
			t.Fatal(err)
		}
		for _, table := range []*pdfTable{
			w.table(pageMargin, contentWidth, ticketListColumns, sizeHead, sizeTicket),
			w.table(pageMargin, halfWidth, evaluationColumns, sizeTotals, sizeTotals),
		} {
			w.font(familyBold, table.headSize)
			for i, col := range table.cols {
				for _, word := range strings.Fields(w.c.text(col.label, nil)) {
					if width, room := w.measure(word), table.textWidth(i); width > room {
						t.Errorf("%s %s: %q is %.1f pt wide, the column has room for %.1f", l, col.label, word, width, room)
					}
				}
			}
		}
		if w.err != nil || w.c.err != nil {
			t.Fatal(w.err, w.c.err)
		}
	}
}

// The ticket list shows what each ticket has so far: minutes only for a clock that is met, and
// minutes left below zero in the alert style.
func TestTicketCells(t *testing.T) {
	period := testPeriod(t)
	created := time.Date(2026, time.October, 5, 2, 0, 0, 0, time.UTC) // 09:00 in Jakarta
	ptr := func(v time.Time) *time.Time { return &v }
	ms := func(d time.Duration) *int64 { v := d.Milliseconds(); return &v }
	rina, item := "Rina Pratiwi", "New email account"
	base := db.ListReportTicketsRow{Key: "HD-1", Subject: "VPN", Status: string(ticket.StatusNew), Priority: string(sla.P1), ProjectName: "Network",
		RequesterName: "Hendra", Type: string(ticket.TypeIncident), CreatedAt: created,
		FirstResponseBudgetMs: ms(30 * time.Minute), FirstResponseElapsedMs: ms(12 * time.Minute),
		ResolutionBudgetMs: ms(8 * time.Hour), ResolutionElapsedMs: ms(12 * time.Minute)}
	held := base
	held.Status, held.SlaHeldSince = string(ticket.StatusInProgress), ptr(created.Add(time.Hour))
	done := base
	done.Status, done.Type, done.CatalogItemName, done.AssigneeName = string(ticket.StatusClosed), string(ticket.TypeRequest), &item, &rina
	done.FirstResponseAt, done.FirstResponseMetAt = ptr(created.Add(12*time.Minute)), ptr(created.Add(12*time.Minute))
	done.ResolvedAt, done.ResolutionMetAt = ptr(created.Add(26*time.Hour)), ptr(created.Add(26*time.Hour))
	done.ResolutionElapsedMs = ms(8*time.Hour + 20*time.Second)
	tests := []struct {
		name string
		row  db.ListReportTicketsRow
		want []string
	}{
		{"open, not answered", base, []string{"HD-1", "VPN", "New", "P1", "Network", "Hendra", "Incident", "-",
			"2026-10-05 09:00", "-", "-", "-", "-", "-", "-", "-"}},
		{"on hold", held, []string{"HD-1", "VPN", "In progress (on hold)", "P1", "Network", "Hendra", "Incident", "-",
			"2026-10-05 09:00", "-", "-", "-", "-", "-", "-", "-"}},
		{"done, resolved seconds late", done, []string{"HD-1", "VPN", "Closed", "P1", "Network", "Hendra", "Service request: New email account", rina,
			"2026-10-05 09:00", "2026-10-05 09:12", "12", "18", "2026-10-06 11:00", "481", "-1", "1d 2h"}},
	}
	for _, tt := range tests {
		w, err := newPDFWriter(lang.English)
		if err != nil {
			t.Fatal(err)
		}
		cells := w.ticketCells(tt.row, reportTicket(tt.row), exportData{Period: period})
		if len(cells) != len(ticketListColumns) {
			t.Fatalf("%s: %d cells for %d columns", tt.name, len(cells), len(ticketListColumns))
		}
		for i, c := range cells {
			if c.text != tt.want[i] {
				t.Errorf("%s: %s = %q, want %q", tt.name, ticketListColumns[i].label, c.text, tt.want[i])
			}
			if late := strings.HasPrefix(c.text, "-") && c.text != "-"; late != (c == alert(c.text)) {
				t.Errorf("%s: %s %q in style %+v", tt.name, ticketListColumns[i].label, c.text, c)
			}
		}
		if w.err != nil || w.c.err != nil {
			t.Fatal(w.err, w.c.err)
		}
	}
}
