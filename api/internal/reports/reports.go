// Package reports serves the SLA report over a range of days (HANDOFF §10) and its Excel and
// PDF exports.
// The rules live in the pure internal/report package; this package loads the rows.
package reports

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/calendar"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/lang"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/priorities"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/report"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/ticket"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/tickets"
)

type Service struct {
	store *store.Store
	now   func() time.Time
}

func NewService(st *store.Store) *Service { return &Service{store: st, now: time.Now} }

// Days are the first and last day asked for; without either, the report covers the current month.
type Days struct {
	From, To *calendar.Date
}

// Period is the report's days placed in the organisation's time zone.
type Period struct {
	Range      report.DayRange
	Oldest     calendar.Date // the earliest day the report shows
	ToDate     bool          // the range reaches today, which hasn't ended yet
	Start, End time.Time
	Location   *time.Location
}

// SLA is the report page: every project over the range.
type SLA struct {
	Period
	report.Report
	// WaitingPause is nil without tickets.
	WaitingPause *report.WaitingPause
}

// SLA returns the organization's report over the days asked for.
func (s *Service) SLA(ctx context.Context, orgID uuid.UUID, days Days) (SLA, error) {
	q := s.store.Q()
	p, err := s.period(ctx, q, orgID, days)
	if err != nil {
		return SLA{}, err
	}
	projects, err := q.ListReportProjects(ctx, orgID)
	if err != nil {
		return SLA{}, err
	}
	rows, err := s.tickets(ctx, q, orgID, p, nil)
	if err != nil {
		return SLA{}, err
	}
	list := reportTickets(rows)
	out := SLA{Period: p, Report: report.Build(reportProjects(projects), list)}
	if wp, ok := report.WaitingPauseOf(list); ok {
		out.WaitingPause = &wp
	}
	return out, nil
}

// period places the days asked for in the organization's time zone. A range that starts in the
// future or before report.Oldest, ends before it starts, or names only one end is refused.
func (s *Service) period(ctx context.Context, q *db.Queries, orgID uuid.UUID, days Days) (Period, error) {
	loc, err := sla.Location(ctx, q, orgID)
	if err != nil {
		return Period{}, err
	}
	today := calendar.DateOf(s.now().In(loc))
	r := report.ThisMonth(today)
	switch {
	case days.From != nil && days.To != nil:
		r = report.DayRange{From: *days.From, To: *days.To}
	case days.From != nil || days.To != nil:
		return Period{}, apperr.Invalid(apperr.CodeInvalidDateRange, "Choose both a start and an end date", "")
	}
	oldest := report.Oldest(today)
	if err := r.Validate(today); err != nil {
		return Period{}, rangeError(err, oldest)
	}
	p := Period{Range: r, Oldest: oldest, ToDate: r.ToDate(today), Location: loc}
	p.Start, p.End = r.Bounds(loc)
	return p, nil
}

// rangeError is the API error for a range report.DayRange.Validate refused.
func rangeError(err error, oldest calendar.Date) error {
	switch {
	case errors.Is(err, report.ErrDayInFuture):
		return apperr.Invalid(apperr.CodeDateInFuture, "These dates are in the future", "")
	case errors.Is(err, report.ErrDayTooOld):
		return apperr.Invalid(apperr.CodeDateOutOfRange, "These dates are too far back",
			fmt.Sprintf("The report goes back to %s.", oldest))
	case errors.Is(err, report.ErrDaysReversed):
		return apperr.Invalid(apperr.CodeInvalidDateRange, "The end date is before the start date", "")
	}
	return err
}

// tickets lists the range's tickets, of one project when projectID is set. A hold still open is
// added to each ticket's HeldMs up to now, on the ticket's own SLA clock.
func (s *Service) tickets(ctx context.Context, q *db.Queries, orgID uuid.UUID, p Period, projectID *uuid.UUID) ([]db.ListReportTicketsRow, error) {
	target := tickets.TargetTicket
	rows, err := q.ListReportTickets(ctx, db.ListReportTicketsParams{
		OrganizationID: orgID, PeriodStart: p.Start, PeriodEnd: p.End, ProjectID: projectID,
		TargetType: &target, HeldAction: tickets.ActionSLAHeld,
	})
	if err != nil || !slices.ContainsFunc(rows, onHold) {
		return rows, err
	}
	schedules, err := sla.LoadOrgSchedules(ctx, q, orgID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	for i := range rows {
		if r := &rows[i]; onHold(*r) {
			clock := schedules.For(r.ClientID).For(sla.CalendarKind(*r.ResolutionCalendar))
			r.HeldMs += max(clock.Between(*r.SlaHeldSince, now), 0).Milliseconds()
		}
	}
	return rows, nil
}

// onHold reports whether a ticket's SLA is on hold now.
func onHold(r db.ListReportTicketsRow) bool {
	return r.SlaHeldSince != nil && r.ResolutionCalendar != nil
}

func reportProjects(rows []db.ListReportProjectsRow) []report.Project {
	out := make([]report.Project, len(rows))
	for i, r := range rows {
		out[i] = report.Project{ID: r.ID, Name: r.Name, Client: report.Ref{ID: r.ClientID, Name: r.ClientName}, Active: r.Active}
	}
	return out
}

func reportTickets(rows []db.ListReportTicketsRow) []report.Ticket {
	out := make([]report.Ticket, len(rows))
	for i, r := range rows {
		out[i] = reportTicket(r)
	}
	return out
}

func reportTicket(r db.ListReportTicketsRow) report.Ticket {
	t := report.Ticket{
		ProjectID: r.ProjectID, Priority: sla.Priority(r.Priority),
		Type: ticket.Type(r.Type), Channel: ticket.Channel(r.Channel),
		State:                 report.StateOf(ticket.Status(r.Status), r.SlaHeldSince != nil),
		FirstResponseBreached: r.FirstResponseBreachedAt != nil, ResolutionBreached: r.ResolutionBreachedAt != nil,
		PausesWhileWaiting: r.PausesWhileWaiting,
	}
	if r.FirstResponseMetAt != nil && r.FirstResponseElapsedMs != nil {
		d := time.Duration(*r.FirstResponseElapsedMs) * time.Millisecond
		t.FirstResponse = &d
	}
	if r.WasHeld {
		d := time.Duration(r.HeldMs) * time.Millisecond
		t.Held = &d
	}
	return t
}

// Export is a file to download.
type Export struct {
	Filename string
	Body     []byte
}

// exportData is everything a file shows.
type exportData struct {
	Period
	Lang      lang.Language // the reader's
	Org       db.GetOrganizationRow
	Generated time.Time
	Projects  []db.ListReportProjectsRow
	Rows      []db.ListReportTicketsRow
}

// Excel returns the range for every project, written in l: a Summary sheet and a Tickets sheet.
func (s *Service) Excel(ctx context.Context, l lang.Language, orgID uuid.UUID, days Days) (Export, error) {
	q := s.store.Q()
	d, err := s.exportData(ctx, q, l, orgID, days)
	if err != nil {
		return Export{}, err
	}
	if d.Projects, err = q.ListReportProjects(ctx, orgID); err != nil {
		return Export{}, err
	}
	if d.Rows, err = s.tickets(ctx, q, orgID, d.Period, nil); err != nil {
		return Export{}, err
	}
	return buildExcel(d)
}

func (s *Service) exportData(ctx context.Context, q *db.Queries, l lang.Language, orgID uuid.UUID, days Days) (exportData, error) {
	p, err := s.period(ctx, q, orgID, days)
	if err != nil {
		return exportData{}, err
	}
	org, err := q.GetOrganization(ctx, orgID)
	if err != nil {
		return exportData{}, err
	}
	return exportData{Period: p, Lang: l, Org: org, Generated: s.now()}, nil
}

// ProjectPDF returns one project's range, written in l, to send to its client: every ticket, then
// the summary and the SLA evaluation. It never shows another project's numbers.
func (s *Service) ProjectPDF(ctx context.Context, l lang.Language, orgID, projectID uuid.UUID, days Days) (Export, error) {
	q := s.store.Q()
	d, err := s.exportData(ctx, q, l, orgID, days)
	if err != nil {
		return Export{}, err
	}
	project, err := q.GetReportProject(ctx, db.GetReportProjectParams{ID: projectID, OrganizationID: orgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Export{}, apperr.NotFound()
	}
	if err != nil {
		return Export{}, err
	}
	if d.Rows, err = s.tickets(ctx, q, orgID, d.Period, &projectID); err != nil {
		return Export{}, err
	}
	levels, err := q.ListPriorityLevels(ctx, orgID)
	if err != nil {
		return Export{}, err
	}
	names := make(map[sla.Priority]string, len(levels))
	for _, level := range levels {
		code := sla.Priority(level.Code)
		names[code] = priorities.Name(l, code, level.Name)
	}
	return buildPDF(d, db.ListReportProjectsRow(project), names)
}
