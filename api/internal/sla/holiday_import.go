package sla

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/audit"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/calendar"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/holidaycsv"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
)

// ImportStatus says what importing a CSV row does. The values are API enum values.
type ImportStatus string

const (
	ImportNew     ImportStatus = "new"     // no holiday on that date yet
	ImportRename  ImportStatus = "rename"  // the date's holiday gets the CSV's name
	ImportSame    ImportStatus = "same"    // the date already has that name
	ImportInvalid ImportStatus = "invalid" // the row has a problem; nothing is imported
)

// ImportStatuses lists every row status, for the API enum check.
var ImportStatuses = []ImportStatus{ImportNew, ImportRename, ImportSame, ImportInvalid}

// ImportRow is one CSV row and what importing it does.
type ImportRow struct {
	holidaycsv.Row
	Status       ImportStatus
	PreviousName string // the name a rename replaces
}

// HolidayImport is a CSV import's rows and counts.
type HolidayImport struct {
	Rows      []ImportRow
	Added     int
	Renamed   int
	Unchanged int
	Invalid   int
}

// ImportHolidays reads a holiday CSV. A dry run only reports what each row would do; otherwise
// every row is applied in one transaction, and a file with any invalid row changes nothing.
// A row on a date that already has a holiday replaces its name.
func (s *Service) ImportHolidays(ctx context.Context, actor audit.Actor, orgID uuid.UUID, text string, dryRun bool) (HolidayImport, error) {
	rows, err := holidaycsv.Parse(text, MaxHolidayNameLen)
	if err != nil {
		return HolidayImport{}, csvError(err)
	}
	if dryRun {
		return classifyImport(ctx, s.store.Q(), orgID, rows)
	}
	var out HolidayImport
	err = s.store.Tx(ctx, func(tx store.Tx) error {
		var err error
		if out, err = classifyImport(ctx, tx.Q, orgID, rows); err != nil {
			return err
		}
		if out.Invalid > 0 {
			return apperr.Invalid(apperr.CodeHolidayImportInvalid, "Some rows can't be imported", "")
		}
		for _, r := range out.Rows {
			switch r.Status {
			case ImportNew:
				_, err = tx.Q.InsertHolidayIfMissing(ctx, db.InsertHolidayIfMissingParams{OrganizationID: orgID, Date: r.Date, Name: r.Name})
			case ImportRename:
				_, err = tx.Q.RenameHoliday(ctx, db.RenameHolidayParams{OrganizationID: orgID, Date: r.Date, Name: r.Name})
			}
			if err != nil {
				return err
			}
		}
		if out.Added+out.Renamed == 0 {
			return nil
		}
		if err := audit.Write(ctx, tx.Q, actor.Entry(ActionHolidaysImported, TargetHoliday, nil, map[string]any{
			dataAdded: out.Added, dataRenamed: out.Renamed, dataUnchanged: out.Unchanged,
		})); err != nil {
			return err
		}
		return s.Recompute(ctx, tx, orgID)
	})
	if err != nil {
		return HolidayImport{}, err
	}
	return out, nil
}

// classifyImport compares the rows with the holidays already on their dates.
func classifyImport(ctx context.Context, q *db.Queries, orgID uuid.UUID, rows []holidaycsv.Row) (HolidayImport, error) {
	var from, to calendar.Date
	for _, r := range rows {
		if r.Problem != holidaycsv.ProblemNone {
			continue
		}
		if from.IsZero() || r.Date.Before(from) {
			from = r.Date
		}
		if to.IsZero() || r.Date.After(to) {
			to = r.Date
		}
	}
	names := map[calendar.Date]string{}
	if !from.IsZero() {
		have, err := q.ListHolidays(ctx, db.ListHolidaysParams{OrganizationID: orgID, FromDate: &from, ToDate: &to})
		if err != nil {
			return HolidayImport{}, err
		}
		for _, h := range have {
			names[h.Date] = h.Name
		}
	}
	out := HolidayImport{Rows: make([]ImportRow, len(rows))}
	for i, r := range rows {
		row := ImportRow{Row: r}
		existing, taken := names[r.Date]
		switch {
		case r.Problem != holidaycsv.ProblemNone:
			row.Status = ImportInvalid
			out.Invalid++
		case !taken:
			row.Status = ImportNew
			out.Added++
		case existing == r.Name:
			row.Status = ImportSame
			out.Unchanged++
		default:
			row.Status, row.PreviousName = ImportRename, existing
			out.Renamed++
		}
		out.Rows[i] = row
	}
	return out, nil
}

func csvError(err error) error {
	switch {
	case errors.Is(err, holidaycsv.ErrEmpty):
		return apperr.Invalid(apperr.CodeHolidayCSVEmpty, "The file has no holidays", "")
	case errors.Is(err, holidaycsv.ErrTooLarge), errors.Is(err, holidaycsv.ErrTooManyRows):
		return apperr.Invalid(apperr.CodeHolidayCSVTooLarge, "The file has too many rows", "")
	case errors.Is(err, holidaycsv.ErrUnreadable):
		return apperr.Invalid(apperr.CodeHolidayCSVUnreadable, "The file isn't a readable CSV", "")
	}
	return err
}
