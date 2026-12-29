package httpapi

import (
	"bytes"
	"context"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/auth"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/httpapi/gen"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/report"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/reports"
)

func (s *server) GetSlaReport(ctx context.Context, req gen.GetSlaReportRequestObject) (gen.GetSlaReportResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapReportsView)
	if err != nil {
		return nil, err
	}
	r, err := s.reports.SLA(ctx, p.OrganizationID, reportDays(req.Params.From, req.Params.To))
	if err != nil {
		return nil, err
	}
	out := gen.GetSlaReport200JSONResponse{
		From: apiDate(r.Range.From), To: apiDate(r.Range.To), OldestDay: apiDate(r.Oldest), ToDate: r.ToDate,
		TargetPercent: report.TargetPercent, Totals: apiSlaFigures(r.Totals),
		ProjectsWithTickets: r.ProjectsWithTickets, ProjectsBelowTarget: r.ProjectsBelowTarget,
		Projects: make([]gen.SlaReportProject, len(r.Projects)),
	}
	if r.WaitingPause != nil {
		wp := gen.SlaWaitingPause(*r.WaitingPause)
		out.WaitingPause = &wp
	}
	for i, g := range r.Projects {
		out.Projects[i] = gen.SlaReportProject{
			Id: g.ID, Name: g.Name, Client: gen.Ref{Id: g.Client.ID, Name: g.Client.Name}, Active: g.Active,
			BelowTarget: g.BelowTarget(), Figures: apiSlaFigures(g.Figures),
		}
	}
	return out, nil
}

func (s *server) ExportSlaReportExcel(ctx context.Context, req gen.ExportSlaReportExcelRequestObject) (gen.ExportSlaReportExcelResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapReportsView)
	if err != nil {
		return nil, err
	}
	l, err := s.auth.Language(ctx, p)
	if err != nil {
		return nil, err
	}
	f, err := s.reports.Excel(ctx, l, p.OrganizationID, reportDays(req.Params.From, req.Params.To))
	if err != nil {
		return nil, err
	}
	disposition, cache, csp := downloadHeaders(f.Filename)
	return gen.ExportSlaReportExcel200ApplicationvndOpenxmlformatsOfficedocumentSpreadsheetmlSheetResponse{
		Body: bytes.NewReader(f.Body), ContentLength: int64(len(f.Body)),
		Headers: gen.ExportSlaReportExcel200ResponseHeaders{
			ContentDisposition: &disposition, CacheControl: &cache, ContentSecurityPolicy: &csp,
		},
	}, nil
}

func (s *server) ExportSlaProjectPdf(ctx context.Context, req gen.ExportSlaProjectPdfRequestObject) (gen.ExportSlaProjectPdfResponseObject, error) {
	p, err := requireOrg(ctx, auth.CapReportsView)
	if err != nil {
		return nil, err
	}
	l, err := s.auth.Language(ctx, p)
	if err != nil {
		return nil, err
	}
	f, err := s.reports.ProjectPDF(ctx, l, p.OrganizationID, req.ProjectId, reportDays(req.Params.From, req.Params.To))
	if err != nil {
		return nil, err
	}
	disposition, cache, csp := downloadHeaders(f.Filename)
	return gen.ExportSlaProjectPdf200ApplicationpdfResponse{
		Body: bytes.NewReader(f.Body), ContentLength: int64(len(f.Body)),
		Headers: gen.ExportSlaProjectPdf200ResponseHeaders{
			ContentDisposition: &disposition, CacheControl: &cache, ContentSecurityPolicy: &csp,
		},
	}, nil
}

// reportDays are the days asked for; the spec's date format has already checked them.
func reportDays(from *gen.ReportFrom, to *gen.ReportTo) reports.Days {
	return reports.Days{From: domainDatePtr(from), To: domainDatePtr(to)}
}

func apiSlaFigures(f report.Figures) gen.SlaFigures {
	out := gen.SlaFigures{
		Tickets: f.Tickets, Incidents: f.Incidents, Requests: f.Requests, Done: f.Done, Closed: f.Closed, Breaches: f.Breaches,
		WithinSlaPercent: f.WithinPercent, HeldTickets: f.HeldTickets, HeldMs: f.HeldTime.Milliseconds(),
	}
	if f.AvgFirstResponse != nil {
		ms := f.AvgFirstResponse.Milliseconds()
		out.AvgFirstResponseMs = &ms
	}
	return out
}
