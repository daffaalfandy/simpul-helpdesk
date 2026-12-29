package reports

import (
	"cmp"
	_ "embed"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/signintech/gopdf"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/lang"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/palette"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/report"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
)

// Plus Jakarta Sans (SIL Open Font License, fonts/OFL.txt), the app's typeface (HANDOFF §14.1).
var (
	//go:embed fonts/PlusJakartaSans-Regular.ttf
	fontRegular []byte
	//go:embed fonts/PlusJakartaSans-Bold.ttf
	fontBold []byte
	//go:embed fonts/PlusJakartaSans-ExtraBold.ttf
	fontExtraBold []byte
)

const pdfExt = ".pdf"

// Font families. gopdf styles stop at bold, so each weight is a family of its own.
const (
	familyRegular   = "jakarta"
	familyBold      = "jakarta-bold"
	familyExtraBold = "jakarta-extrabold"
	// glyphMissing stands in for characters the font lacks (e.g. emoji in a subject).
	glyphMissing = '?'
	ellipsis     = "…"
	// infoSeparator joins the parts of the file's title in its document properties.
	infoSeparator = " · "
)

// Page geometry in points: A4 landscape, as gopdf.PageSizeA4Landscape, wide enough for the ticket
// list's sixteen columns.
const (
	pageWidth      = 842.0
	pageHeight     = 595.0
	pageMargin     = 24.0
	footerHeight   = 14.0 // a rule and one line
	footerTop      = pageHeight - pageMargin - footerHeight
	contentBottom  = footerTop - sectionGap/2
	contentWidth   = pageWidth - 2*pageMargin
	columnGap      = 24.0 // between the summary and the evaluation, side by side
	halfWidth      = (contentWidth - columnGap) / 2
	sectionGap     = 16.0
	ruleWidth      = 0.75
	cellPaddingX   = 3.0
	cellPaddingY   = 3.5
	numericPadding = 7.0 // right of a number, so it stands clear of the next column
	cellMaxLines   = 6
	noteGap        = 3.0
)

// Font sizes in points.
const (
	sizeOrg     = 9.0
	sizeMeta    = 7.5
	sizeTitle   = 20.0
	sizeProject = 12.0
	sizePeriod  = 9.5
	sizeSection = 11.0
	sizeHead    = 6.3 // the ticket list, small enough for sixteen columns
	sizeTicket  = 6.8
	sizeTotals  = 8.5
	sizeNote    = 7.5
	sizeFooter  = 7.0
)

// lineSpacing is the height of a line of text, as a multiple of its size.
const lineSpacing = 1.3

// Vertical steps between header lines, in points.
const (
	stepTitle   = 16.0
	stepProject = 27.0
	stepPeriod  = 18.0
	stepRule    = 16.0
	stepSection = 17.0
)

// pdfColumn is a table column: its header label block, its width (0 takes what is left) and
// whether it holds numbers, which line up on the right.
type pdfColumn struct {
	label   string
	width   float64
	numeric bool
}

// ticketListColumns are the ticket list the owner asked for (29 Dec), in that order.
var ticketListColumns = []pdfColumn{
	{label: labelListKey, width: 48},
	{label: labelListTitle},
	{label: labelListState, width: 56},
	{label: labelListPriority, width: 36},
	{label: labelListGroup, width: 44},
	{label: labelListCustomer, width: 46},
	{label: labelListCategory, width: 52},
	{label: labelListAssignee, width: 49},
	{label: labelListCreated, width: 48},
	{label: labelListFirstResponse, width: 48},
	{label: labelListFirstResponseMinutes, width: 43, numeric: true},
	{label: labelListFirstResponseDiff, width: 43, numeric: true},
	{label: labelListCompleted, width: 48},
	{label: labelListCompletedMinutes, width: 46, numeric: true},
	{label: labelListCompletedDiff, width: 46, numeric: true},
	{label: labelListDuration, width: 43},
}

var evaluationColumns = []pdfColumn{
	{label: labelEvaluationPriority},
	{label: labelEvaluationTickets, width: 76, numeric: true},
	{label: labelEvaluationWithin, width: 76, numeric: true},
	{label: labelEvaluationBreached, width: 84, numeric: true},
}

// states lists the summary's states in order.
var states = []report.State{report.StateDone, report.StateClosed, report.StateInProgress, report.StateOnHold}

// pdfCell is one cell's text and look.
type pdfCell struct {
	text   string
	family string
	color  string
}

func plain(s string) pdfCell { return pdfCell{text: s, family: familyRegular, color: "ink-2"} }

func strong(s string) pdfCell { return pdfCell{text: s, family: familyBold, color: "ink"} }

// alert marks a missed target: bold and red, beside a minus sign or a count, so never by colour alone.
func alert(s string) pdfCell { return pdfCell{text: s, family: familyBold, color: "danger-fg"} }

// buildPDF writes one project's range: every ticket, the summary and the SLA evaluation.
// priorities names the priority levels in the reader's language.
func buildPDF(d exportData, project db.ListReportProjectsRow, priorities map[sla.Priority]string) (Export, error) {
	body, _, err := renderPDF(d, project, priorities)
	if err != nil {
		return Export{}, err
	}
	c := newCopywriter(d.Lang)
	return Export{Filename: c.fileName(d.Range, pdfStem(project), pdfExt), Body: body}, c.err
}

// pdfStem names the file after the client and the project, or the project's id when neither
// name has an ASCII letter or digit.
func pdfStem(p db.ListReportProjectsRow) string {
	var parts []string
	for _, name := range []string{p.ClientName, p.Name} {
		if s := slug(name); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return p.ID.String()
	}
	return strings.Join(parts, fileStemJoin)
}

// renderPDF returns the file and its page count.
func renderPDF(d exportData, project db.ListReportProjectsRow, priorities map[sla.Priority]string) ([]byte, int, error) {
	w, err := newPDFWriter(d.Lang)
	if err != nil {
		return nil, 0, err
	}
	c := w.c
	tickets := reportTickets(d.Rows)
	period := c.period(d.Period)
	w.pdf.SetInfo(gopdf.PdfInfo{
		Title:   c.text(labelHeading, period) + infoSeparator + project.ClientName + infoSeparator + project.Name,
		Author:  d.Org.Name,
		Creator: c.text(labelCreator, nil), Producer: c.text(labelCreator, nil),
		CreationDate: d.Generated,
	})
	w.newPage()
	w.header(d, project, period)
	w.section(pageMargin, c.text(labelTickets, nil))
	if len(tickets) == 0 {
		w.write(familyRegular, sizePeriod, "ink-2", pageMargin, contentWidth, c.text(labelNoTickets, c.periodArgs(d.Period)), gopdf.Left)
		w.y += sizePeriod * lineSpacing
	} else {
		w.ticketList(d, tickets)
	}
	w.totals(report.OverviewOf(tickets), priorities)
	w.notes([]string{
		c.text(labelMinutesNote, nil), c.text(labelCompletedNote, nil), c.text(labelStateNote, nil), c.text(labelEvaluationNote, nil),
		c.waiting(tickets), c.held(report.Summarize(tickets)),
	})

	pages := w.pdf.GetNumberOfPages()
	w.footers(pages, d.Org.FooterNote)
	if w.err != nil {
		return nil, 0, w.err
	}
	if c.err != nil {
		return nil, 0, c.err
	}
	body, err := w.pdf.GetBytesPdfReturnErr()
	return body, pages, err
}

// header says whose report this is and which days it covers.
func (w *pdfWriter) header(d exportData, project db.ListReportProjectsRow, period string) {
	c := w.c
	w.write(familyBold, sizeOrg, "muted", pageMargin, contentWidth, d.Org.Name, gopdf.Left)
	w.write(familyRegular, sizeMeta, "muted", pageMargin, contentWidth, c.generated(d.Generated, d.Location), gopdf.Right)
	w.y += stepTitle
	w.write(familyExtraBold, sizeTitle, "ink", pageMargin, contentWidth, c.text(labelTitle, nil), gopdf.Left)
	w.y += stepProject
	w.font(familyBold, sizeProject)
	name := w.fit(c.text(labelFor, forArgs{Client: project.ClientName, Project: project.Name}), contentWidth)
	w.write(familyBold, sizeProject, "ink", pageMargin, contentWidth, name, gopdf.Left)
	w.y += stepPeriod
	w.write(familyRegular, sizePeriod, "ink-2", pageMargin, contentWidth, period, gopdf.Left)
	if contract := c.text(labelContract, contractFor(project)); contract != "" {
		w.write(familyRegular, sizeMeta, "muted", pageMargin, contentWidth, contract, gopdf.Right)
	}
	w.y += stepRule
	w.rule(pageMargin, contentWidth, "border")
	w.y += sectionGap / 2
}

// ticketList writes a row per ticket, repeating the header on every page.
func (w *pdfWriter) ticketList(d exportData, tickets []report.Ticket) {
	list := w.table(pageMargin, contentWidth, ticketListColumns, sizeHead, sizeTicket)
	list.header()
	for i, row := range d.Rows {
		cells := w.ticketCells(row, tickets[i], d)
		if w.y+list.height(cells) > contentBottom {
			w.newPage()
			list.header()
		}
		list.row(cells)
	}
}

func (w *pdfWriter) ticketCells(row db.ListReportTicketsRow, t report.Ticket, d exportData) []pdfCell {
	c := w.c
	state := c.text(labelStatus, row.Status)
	if t.State == report.StateOnHold {
		state = c.text(labelOnHold, state)
	}
	missing := plain(c.text(labelMissing, nil))
	at := func(v *time.Time) pdfCell {
		if v == nil {
			return missing
		}
		return plain(localTime(v, d.Location))
	}
	answered, answerLeft := w.clockCells(row.FirstResponseMetAt, row.FirstResponseElapsedMs, row.FirstResponseBudgetMs)
	completed, completedLeft := w.clockCells(row.ResolutionMetAt, row.ResolutionElapsedMs, row.ResolutionBudgetMs)
	duration := missing
	if row.ResolvedAt != nil {
		duration = plain(c.calendarSpan(row.ResolvedAt.Sub(row.CreatedAt)))
	}
	return []pdfCell{
		strong(row.Key),
		{text: row.Subject, family: familyRegular, color: "ink"},
		plain(state),
		plain(row.Priority),
		plain(row.ProjectName),
		plain(row.RequesterName),
		plain(c.text(labelCategory, categoryArgs{Type: row.Type, Item: orEmpty(row.CatalogItemName)})),
		plain(cmp.Or(orEmpty(row.AssigneeName), missing.text)),
		plain(localTime(&row.CreatedAt, d.Location)),
		at(row.FirstResponseAt),
		answered, answerLeft,
		at(row.ResolvedAt),
		completed, completedLeft,
		duration,
	}
}

// clockCells are a clock's minutes used and left; both are missing until the clock is met.
func (w *pdfWriter) clockCells(met *time.Time, usedMs, targetMs *int64) (used, left pdfCell) {
	if met == nil || usedMs == nil || targetMs == nil {
		missing := plain(w.c.text(labelMissing, nil))
		return missing, missing
	}
	m := report.MinutesOf(time.Duration(*usedMs)*time.Millisecond, time.Duration(*targetMs)*time.Millisecond)
	left = plain(strconv.Itoa(m.Left))
	if m.Left < 0 {
		left = alert(left.text)
	}
	return plain(strconv.Itoa(m.Used)), left
}

// totals writes the summary and the SLA evaluation side by side, on a new page when they don't
// fit under the list.
func (w *pdfWriter) totals(o report.Overview, priorities map[sla.Priority]string) {
	c := w.c
	rows := 1 + len(o.Priorities) + len(states)
	w.y += sectionGap
	if w.y+stepSection+float64(rows)*(sizeTotals*lineSpacing+2*cellPaddingY) > contentBottom {
		w.newPage()
	}
	level := func(p sla.Priority) string {
		return c.text(labelPriorityLevel, priorityArgs{Code: string(p), Name: priorities[p]})
	}
	top := w.y
	right := pageMargin + halfWidth + columnGap

	w.section(pageMargin, c.text(labelSummary, nil))
	summary := w.table(pageMargin, halfWidth, []pdfColumn{{}, {width: 60, numeric: true}}, sizeTotals, sizeTotals)
	summary.row([]pdfCell{strong(c.text(labelSummaryTotal, nil)), strong(strconv.Itoa(o.Total.Tickets))})
	for _, p := range o.Priorities {
		summary.row([]pdfCell{plain(level(p.Priority)), plain(strconv.Itoa(p.Tickets))})
	}
	for _, st := range states {
		summary.row([]pdfCell{plain(c.text(labelSummaryState, st)), plain(strconv.Itoa(o.States[st]))})
	}
	bottom := w.y

	w.y = top
	w.section(right, c.text(labelEvaluation, nil))
	evaluation := w.table(right, halfWidth, evaluationColumns, sizeTotals, sizeTotals)
	evaluation.header()
	breached := func(n int, normal func(string) pdfCell) pdfCell {
		if n > 0 {
			return alert(strconv.Itoa(n))
		}
		return normal(strconv.Itoa(n))
	}
	line := func(name string, e report.Evaluation, normal func(string) pdfCell) {
		evaluation.row([]pdfCell{normal(name), normal(strconv.Itoa(e.Tickets)), normal(strconv.Itoa(e.Within)), breached(e.Breached, normal)})
	}
	for _, p := range o.Priorities {
		line(level(p.Priority), p.Evaluation, plain)
	}
	line(c.text(labelEvaluationTotal, nil), o.Total, strong)
	w.y = max(bottom, w.y)
}

// notes explains how the numbers are counted, at the end of the report. Empty ones are left out.
func (w *pdfWriter) notes(all []string) {
	all = slices.DeleteFunc(all, func(note string) bool { return note == "" })
	w.font(familyRegular, sizeNote)
	var lines [][]string
	height := stepSection
	for _, note := range all {
		wrapped := w.wrap(note, contentWidth, cellMaxLines)
		lines = append(lines, wrapped)
		height += float64(len(wrapped))*sizeNote*lineSpacing + noteGap
	}
	w.y += sectionGap
	if w.y+height > contentBottom {
		w.newPage()
	}
	w.section(pageMargin, w.c.text(labelNotes, nil))
	for _, wrapped := range lines {
		for _, line := range wrapped {
			w.write(familyRegular, sizeNote, "muted", pageMargin, contentWidth, line, gopdf.Left)
			w.y += sizeNote * lineSpacing
		}
		w.y += noteGap
	}
}

// contractFor is the project's client's contract.
func contractFor(p db.ListReportProjectsRow) contractArgs {
	var a contractArgs
	if p.ContractNo != nil {
		a.No = *p.ContractNo
	}
	if p.ContractStart != nil && p.ContractEnd != nil {
		a.Start, a.End = p.ContractStart.String(), p.ContractEnd.String()
	}
	return a
}

// columnWidths gives the flexible column (width 0) whatever the fixed ones leave of width.
func columnWidths(cols []pdfColumn, width float64) []float64 {
	fixed := 0.0
	for _, col := range cols {
		fixed += col.width
	}
	out := make([]float64, len(cols))
	for i, col := range cols {
		out[i] = col.width
		if col.width == 0 {
			out[i] = width - fixed
		}
	}
	return out
}

// pdfWriter draws on the PDF and keeps the first error.
type pdfWriter struct {
	pdf *gopdf.GoPdf
	c   *copywriter
	y   float64
	err error
}

func newPDFWriter(l lang.Language) (*pdfWriter, error) {
	pdf := &gopdf.GoPdf{}
	pdf.Start(gopdf.Config{PageSize: *gopdf.PageSizeA4Landscape, Unit: gopdf.UnitPT})
	opt := gopdf.TtfOption{OnGlyphNotFoundSubstitute: func(rune) rune { return glyphMissing }}
	for family, data := range map[string][]byte{familyRegular: fontRegular, familyBold: fontBold, familyExtraBold: fontExtraBold} {
		if err := pdf.AddTTFFontDataWithOption(family, data, opt); err != nil {
			return nil, err
		}
	}
	return &pdfWriter{pdf: pdf, c: newCopywriter(l)}, nil
}

func (w *pdfWriter) font(family string, size float64) {
	if w.err == nil {
		w.err = w.pdf.SetFont(family, "", size)
	}
}

func (w *pdfWriter) rgb(name string) (uint8, uint8, uint8) {
	r, g, b, err := palette.RGB(name)
	if err != nil && w.err == nil {
		w.err = err
	}
	return r, g, b
}

// write puts one line of text in a box of the given width at the current y.
func (w *pdfWriter) write(family string, size float64, color string, x, width float64, s string, align int) {
	w.font(family, size)
	w.pdf.SetTextColor(w.rgb(color))
	w.pdf.SetXY(x, w.y)
	if w.err == nil {
		w.err = w.pdf.CellWithOption(&gopdf.Rect{W: width, H: size}, clean(s), gopdf.CellOption{Align: align | gopdf.Top})
	}
}

func (w *pdfWriter) measure(s string) float64 {
	if w.err != nil {
		return 0
	}
	width, err := w.pdf.MeasureTextWidth(s)
	if err != nil {
		w.err = err
	}
	return width
}

// fit shortens s with an ellipsis until it fits width, in the current font.
func (w *pdfWriter) fit(s string, width float64) string {
	s = clean(s)
	if w.measure(s) <= width {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 && w.err == nil {
		runes = runes[:len(runes)-1]
		t := strings.TrimRightFunc(string(runes), unicode.IsSpace) + ellipsis
		if w.measure(t) <= width {
			return t
		}
	}
	return ellipsis
}

// wrap breaks s into at most maxLines lines of width; the last one ends in an ellipsis when cut.
func (w *pdfWriter) wrap(s string, width float64, maxLines int) []string {
	s = clean(s)
	if w.err != nil {
		return nil
	}
	lines, err := w.pdf.SplitTextWithWordWrap(s, width)
	if err != nil {
		w.err = err
		return nil
	}
	if len(lines) > maxLines {
		lines = append(lines[:maxLines-1], w.fit(strings.Join(lines[maxLines-1:], " "), width))
	}
	return lines
}

func (w *pdfWriter) rule(x, width float64, color string) {
	w.pdf.SetStrokeColor(w.rgb(color))
	w.pdf.SetLineWidth(ruleWidth)
	w.pdf.Line(x, w.y, x+width, w.y)
}

func (w *pdfWriter) newPage() {
	w.pdf.AddPage()
	w.y = pageMargin
}

func (w *pdfWriter) section(x float64, title string) {
	w.write(familyBold, sizeSection, "ink", x, halfWidth, title, gopdf.Left)
	w.y += stepSection
}

// pdfTable draws a table's header and rows at the writer's current y. Cells wrap in their column.
type pdfTable struct {
	w                  *pdfWriter
	x, width           float64
	cols               []pdfColumn
	widths             []float64
	headSize, cellSize float64
}

func (w *pdfWriter) table(x, width float64, cols []pdfColumn, headSize, cellSize float64) *pdfTable {
	return &pdfTable{w: w, x: x, width: width, cols: cols, widths: columnWidths(cols, width),
		headSize: headSize, cellSize: cellSize}
}

func (t *pdfTable) header() {
	cells := make([]pdfCell, len(t.cols))
	for i, col := range t.cols {
		cells[i] = pdfCell{text: t.w.c.text(col.label, nil), family: familyBold, color: "muted"}
	}
	lines, height := t.layout(cells, t.headSize)
	t.w.pdf.SetFillColor(t.w.rgb("tint"))
	t.w.pdf.RectFromUpperLeftWithStyle(t.x, t.w.y, t.width, height, "F")
	t.draw(cells, lines, height, t.headSize)
}

func (t *pdfTable) row(cells []pdfCell) {
	lines, height := t.layout(cells, t.cellSize)
	t.draw(cells, lines, height, t.cellSize)
	t.w.rule(t.x, t.width, "border-subtle")
}

func (t *pdfTable) height(cells []pdfCell) float64 {
	_, height := t.layout(cells, t.cellSize)
	return height
}

// textWidth is the room for text in column i.
func (t *pdfTable) textWidth(i int) float64 {
	if t.cols[i].numeric {
		return t.widths[i] - cellPaddingX - numericPadding
	}
	return t.widths[i] - 2*cellPaddingX
}

// layout wraps each cell's text in its column and returns the lines and the row's height.
func (t *pdfTable) layout(cells []pdfCell, size float64) ([][]string, float64) {
	lines := make([][]string, len(cells))
	most := 1
	for i, cell := range cells {
		t.w.font(cell.family, size)
		lines[i] = t.w.wrap(cell.text, t.textWidth(i), cellMaxLines)
		most = max(most, len(lines[i]))
	}
	return lines, float64(most)*size*lineSpacing + 2*cellPaddingY
}

func (t *pdfTable) draw(cells []pdfCell, lines [][]string, height, size float64) {
	top, x := t.w.y, t.x
	for i, cell := range cells {
		align := gopdf.Left
		if t.cols[i].numeric {
			align = gopdf.Right
		}
		t.w.y = top + cellPaddingY
		for _, line := range lines[i] {
			t.w.write(cell.family, size, cell.color, x+cellPaddingX, t.textWidth(i), line, align)
			t.w.y += size * lineSpacing
		}
		x += t.widths[i]
	}
	t.w.y = top + height
}

// footers draws each page's foot once the page count is known: the organization's note and
// "Page n of N".
func (w *pdfWriter) footers(pages int, footerNote *string) {
	for page := 1; page <= pages; page++ {
		if w.err == nil {
			w.err = w.pdf.SetPage(page)
		}
		w.y = footerTop
		w.rule(pageMargin, contentWidth, "border")
		w.y += footerHeight - sizeFooter
		label := w.c.text(labelPage, pageArgs{Page: page, Pages: pages})
		w.write(familyBold, sizeFooter, "muted", pageMargin, contentWidth, label, gopdf.Right)
		if note := orEmpty(footerNote); note != "" {
			width := contentWidth - w.measure(label) - columnGap
			w.font(familyRegular, sizeFooter)
			w.write(familyRegular, sizeFooter, "muted", pageMargin, width, w.fit(note, width), gopdf.Left)
		}
	}
}

// clean puts text on one line: subjects and names may hold tabs or line breaks.
func clean(s string) string {
	return strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " ")
}

func orEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
