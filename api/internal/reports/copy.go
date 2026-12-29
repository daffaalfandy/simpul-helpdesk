package reports

import (
	"embed"
	"fmt"
	"math"
	"strconv"
	"strings"
	"text/template"
	"time"
	"unicode"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/calendar"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/lang"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/report"
)

//go:embed templates/labels.*.txt.tmpl
var labelFiles embed.FS

const labelsFormat = "templates/labels.%s.txt.tmpl" // one file per language, with the same blocks

var labels = func() map[lang.Language]*template.Template {
	sets := make(map[lang.Language]*template.Template, len(lang.Languages))
	for _, l := range lang.Languages {
		sets[l] = template.Must(template.New(string(l)).ParseFS(labelFiles, fmt.Sprintf(labelsFormat, l)))
	}
	return sets
}()

// Label blocks in the labels files.
const (
	labelFileStem          = "file.stem"
	labelPeriod            = "report.period"
	labelTitle             = "report.title"
	labelHeading           = "report.heading"
	labelGenerated         = "report.generated"
	labelTarget            = "report.target"
	labelContract          = "report.contract"
	labelFor               = "report.for"
	labelTickets           = "report.tickets"
	labelSummary           = "report.summary"
	labelEvaluation        = "report.evaluation"
	labelNotes             = "report.notes"
	labelNoTickets         = "report.noTickets"
	labelPage              = "report.page"
	labelWaitingPrefix     = "report.waiting."
	labelMinutesNote       = "report.minutesNote"
	labelCompletedNote     = "report.completedNote"
	labelEndingNote        = "report.endingNote"
	labelStateNote         = "report.stateNote"
	labelEvaluationNote    = "report.evaluationNote"
	labelFirstResponseNote = "report.firstResponseNote"
	labelHeldNote          = "report.heldNote"
	labelKPITickets        = "kpi.tickets"
	labelKPIWithin         = "kpi.within"
	labelKPIBreaches       = "kpi.breaches"
	labelKPIBelowTarget    = "kpi.belowTarget"
	labelPriorityLevel     = "value.priority"
	labelDays              = "value.days"
	labelHours             = "value.hours"
	labelMinutes           = "value.minutes"
	labelNoTicketsValue    = "value.noTickets"
	labelMissing           = "value.missing"
	labelOnHold            = "value.onHold"
	labelCategory          = "value.category"
	labelYes               = "value.yes"
	labelNo                = "value.no"
	labelOutcome           = "value.outcome"
	labelType              = "value.type"
	labelChannel           = "value.channel"
	labelStatus            = "value.status"
	labelCreator           = "report.creator"

	labelSummaryTotal       = "summary.total"
	labelSummaryState       = "summary.state"
	labelEvaluationPriority = "evaluation.priority"
	labelEvaluationTickets  = "evaluation.tickets"
	labelEvaluationWithin   = "evaluation.within"
	labelEvaluationBreached = "evaluation.breached"
	labelEvaluationTotal    = "evaluation.total"

	labelListKey                  = "list.key"
	labelListTitle                = "list.title"
	labelListState                = "list.state"
	labelListPriority             = "list.priority"
	labelListGroup                = "list.group"
	labelListCustomer             = "list.customer"
	labelListCategory             = "list.category"
	labelListAssignee             = "list.assignee"
	labelListCreated              = "list.created"
	labelListFirstResponse        = "list.firstResponse"
	labelListFirstResponseMinutes = "list.firstResponseMinutes"
	labelListFirstResponseDiff    = "list.firstResponseDiff"
	labelListCompleted            = "list.completed"
	labelListCompletedMinutes     = "list.completedMinutes"
	labelListCompletedDiff        = "list.completedDiff"
	labelListDuration             = "list.duration"

	labelSheetSummary        = "sheet.summary"
	labelSheetTickets        = "sheet.tickets"
	labelColClient           = "col.client"
	labelColProject          = "col.project"
	labelColContract         = "col.contract"
	labelColTickets          = "col.tickets"
	labelColIncidents        = "col.incidents"
	labelColRequests         = "col.requests"
	labelColDone             = "col.done"
	labelColClosed           = "col.closed"
	labelColAvgFirstMinutes  = "col.avgFirstResponseMinutes"
	labelColWithin           = "col.within"
	labelColBreaches         = "col.breaches"
	labelColBelowTarget      = "col.belowTarget"
	labelColHeldTickets      = "col.heldTickets"
	labelColHeldMinutes      = "col.heldMinutes"
	labelColKey              = "col.key"
	labelColType             = "col.type"
	labelColPriority         = "col.priority"
	labelColChannel          = "col.channel"
	labelColSubject          = "col.subject"
	labelColStatus           = "col.status"
	labelColReportedAt       = "col.reportedAt"
	labelColFirstResponseAt  = "col.firstResponseAt"
	labelColTimeToFirst      = "col.timeToFirstResponse"
	labelColCompletedAt      = "col.completedAt"
	labelColFirstResponseSLA = "col.firstResponseSla"
	labelColResolutionSLA    = "col.resolutionSla"
)

// Data shapes the label blocks read.
type (
	// periodArgs names the range's days; To is empty for one day.
	periodArgs struct {
		From, To string
		ToDate   bool
	}
	// fileArgs are the days in a file name, written as in URLs; To is empty for one day.
	fileArgs      struct{ From, To string }
	generatedArgs struct{ At, Zone string }
	contractArgs  struct{ No, Start, End string }
	forArgs       struct{ Client, Project string }
	categoryArgs  struct{ Type, Item string }
	pageArgs      struct{ Page, Pages int }
	priorityArgs  struct{ Code, Name string }
	// heldArgs say how many tickets were on hold and for how long in all.
	heldArgs struct {
		Tickets int
		Span    string
	}
)

const (
	// dateTimeLayout writes times in the files: numeric, so it reads the same in any language.
	dateTimeLayout  = "2006-01-02 15:04"
	percentDecimals = 1
	decimalPoint    = "."
	decimalComma    = ","
	slugSeparator   = '-'
	fileStemJoin    = "-"
)

// copywriter runs one language's label blocks and keeps the first error, so a file is built
// straight through and checked once at the end.
type copywriter struct {
	lang lang.Language
	err  error
}

func newCopywriter(l lang.Language) *copywriter { return &copywriter{lang: l.OrDefault()} }

func (c *copywriter) text(name string, data any) string {
	if c.err != nil {
		return ""
	}
	var b strings.Builder
	if err := labels[c.lang].ExecuteTemplate(&b, name, data); err != nil {
		c.err = fmt.Errorf("reports: label %s: %w", name, err)
		return ""
	}
	return b.String()
}

// day is a calendar day in full: "1 November 2026".
func (c *copywriter) day(d calendar.Date) string { return c.lang.LongDate(d.In(time.UTC)) }

// periodArgs names p's days for the label blocks.
func (c *copywriter) periodArgs(p Period) periodArgs {
	a := periodArgs{From: c.day(p.Range.From), ToDate: p.ToDate}
	if !p.Range.Single() {
		a.To = c.day(p.Range.To)
	}
	return a
}

// period names the report's days: "1 November 2026 to 30 November 2026 (to date)".
func (c *copywriter) period(p Period) string {
	return c.text(labelPeriod, c.periodArgs(p))
}

// percent writes a share like the web app: one decimal at most, "95.3", "100"; Indonesian writes
// "95,3".
func (c *copywriter) percent(v float64) string {
	scale := math.Pow10(percentDecimals)
	n := strconv.FormatFloat(math.Round(v*scale)/scale, 'f', -1, 64)
	if c.lang == lang.Indonesian {
		return strings.Replace(n, decimalPoint, decimalComma, 1)
	}
	return n
}

func (c *copywriter) yesNo(v bool) string {
	if v {
		return c.text(labelYes, nil)
	}
	return c.text(labelNo, nil)
}

// waiting is the footnote on waiting time; empty without tickets.
func (c *copywriter) waiting(rows []report.Ticket) string {
	wp, ok := report.WaitingPauseOf(rows)
	if !ok {
		return ""
	}
	return c.text(labelWaitingPrefix+string(wp), nil)
}

// held is the footnote on time spent on hold; empty when no ticket was.
func (c *copywriter) held(f report.Figures) string {
	if f.HeldTickets == 0 {
		return ""
	}
	return c.text(labelHeldNote, heldArgs{Tickets: f.HeldTickets, Span: c.span(f.HeldTime)})
}

func (c *copywriter) generated(at time.Time, loc *time.Location) string {
	return c.text(labelGenerated, generatedArgs{At: at.In(loc).Format(dateTimeLayout), Zone: loc.String()})
}

// fileName is "sla-report-2026-11-01-to-2026-11-30.xlsx", or with a stem
// "sla-report-2026-11-01-to-2026-11-30-dinas-kominfo-jambi-e-office.pdf".
func (c *copywriter) fileName(r report.DayRange, stem, ext string) string {
	a := fileArgs{From: r.From.String()}
	if !r.Single() {
		a.To = r.To.String()
	}
	name := c.text(labelFileStem, a)
	if stem != "" {
		name += fileStemJoin + stem
	}
	return name + ext
}

// units joins the parts of a time that aren't zero: "2d 4h", "1h 20m". Nothing at all is "0m".
func (c *copywriter) units(days, hours, minutes int) string {
	var parts []string
	if days > 0 {
		parts = append(parts, c.text(labelDays, days))
	}
	if hours > 0 {
		parts = append(parts, c.text(labelHours, hours))
	}
	if minutes > 0 || len(parts) == 0 {
		parts = append(parts, c.text(labelMinutes, minutes))
	}
	return strings.Join(parts, " ")
}

// span writes a time on the clock in hours and minutes, like the web app: "16m", "5h", "1h 20m".
func (c *copywriter) span(d time.Duration) string {
	h, m := report.HoursMinutes(d)
	return c.units(0, h, m)
}

// calendarSpan writes calendar time, where a day is 24 hours: "2d 4h 10m".
func (c *copywriter) calendarSpan(d time.Duration) string { return c.units(report.DaysHoursMinutes(d)) }

// slug keeps ASCII letters and digits of name, lower-cased, joined by hyphens.
func slug(name string) string {
	var b strings.Builder
	pending := false
	for _, r := range strings.ToLower(name) {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			if pending && b.Len() > 0 {
				b.WriteRune(slugSeparator)
			}
			b.WriteRune(r)
			pending = false
			continue
		}
		pending = true
	}
	return b.String()
}

func localTime(t *time.Time, loc *time.Location) string {
	if t == nil {
		return ""
	}
	return t.In(loc).Format(dateTimeLayout)
}
