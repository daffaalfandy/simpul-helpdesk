// Package holidaycsv reads a holiday list an admin imports: one "date,name" row per line, an
// optional header row, comma or semicolon separated (spreadsheets in an Indonesian locale save
// with semicolons), dates as 2026-08-17 or 17/08/2026.
package holidaycsv

import (
	"encoding/csv"
	"errors"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/calendar"
)

// Import limits. A year has at most a few dozen holidays; MaxRows leaves room for several years.
const (
	MaxBytes = 64 << 10
	MaxRows  = 500
)

const (
	delimiterComma     = ','
	delimiterSemicolon = ';'
	byteOrderMark      = "\xEF\xBB\xBF"
	// layoutDayFirst also takes one-digit days and months (7/8/2026).
	layoutDayFirst = "2/1/2006"
	colDate        = 0
	colName        = 1
	minColumns     = colName + 1
)

// headerDateWords name the date column in an optional header row (English and Indonesian).
var headerDateWords = []string{"date", "tanggal"}

// Problem says why a row can't be imported. The values are API enum values.
type Problem string

const (
	ProblemNone          Problem = ""
	ProblemBadDate       Problem = "bad_date"
	ProblemMissingName   Problem = "missing_name"
	ProblemNameTooLong   Problem = "name_too_long"
	ProblemDuplicateDate Problem = "duplicate_date"
	ProblemExtraColumns  Problem = "extra_columns"
)

// Problems lists every row problem, for the API enum check.
var Problems = []Problem{ProblemBadDate, ProblemMissingName, ProblemNameTooLong, ProblemDuplicateDate, ProblemExtraColumns}

// Errors about the file as a whole.
var (
	ErrEmpty       = errors.New("holidaycsv: the file has no holidays")
	ErrTooLarge    = errors.New("holidaycsv: the file is too large")
	ErrTooManyRows = errors.New("holidaycsv: the file has too many rows")
	ErrUnreadable  = errors.New("holidaycsv: the file is not valid CSV")
)

// Row is one data line. Date is set only when DateText parsed; Problem is empty for a row that
// can be imported.
type Row struct {
	Line     int
	DateText string
	Date     calendar.Date
	Name     string
	Problem  Problem
}

// Parse reads text as a holiday CSV. Names longer than maxNameLen characters are a problem.
func Parse(text string, maxNameLen int) ([]Row, error) {
	if len(text) > MaxBytes {
		return nil, ErrTooLarge
	}
	text = strings.TrimPrefix(text, byteOrderMark)
	if !utf8.ValidString(text) {
		return nil, ErrUnreadable
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = delimiterOf(text)
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true

	var rows []Row
	seen := map[calendar.Date]bool{}
	for first := true; ; first = false {
		record, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, ErrUnreadable
		}
		if first && isHeader(record) {
			continue
		}
		if len(rows) == MaxRows {
			return nil, ErrTooManyRows
		}
		line, _ := r.FieldPos(colDate)
		row := parseRow(record, maxNameLen)
		row.Line = line
		if row.Problem == ProblemNone {
			if seen[row.Date] {
				row.Problem = ProblemDuplicateDate
			}
			seen[row.Date] = true
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, ErrEmpty
	}
	return rows, nil
}

func parseRow(record []string, maxNameLen int) Row {
	row := Row{DateText: strings.TrimSpace(record[colDate])}
	if len(record) >= minColumns {
		row.Name = strings.TrimSpace(record[colName])
	}
	date, ok := parseDate(row.DateText)
	if ok {
		row.Date = date
	}
	switch {
	case !ok:
		row.Problem = ProblemBadDate
	case row.Name == "":
		row.Problem = ProblemMissingName
	case utf8.RuneCountInString(row.Name) > maxNameLen:
		row.Problem = ProblemNameTooLong
	case slices.ContainsFunc(record[min(len(record), minColumns):], func(s string) bool { return strings.TrimSpace(s) != "" }):
		row.Problem = ProblemExtraColumns
	}
	return row
}

func parseDate(s string) (calendar.Date, bool) {
	if d, err := calendar.ParseDate(s); err == nil {
		return d, true
	}
	t, err := time.Parse(layoutDayFirst, s)
	if err != nil {
		return calendar.Date{}, false
	}
	return calendar.DateOf(t), true
}

// delimiterOf picks the separator the first line uses more: a semicolon file can still have
// commas inside its names.
func delimiterOf(text string) rune {
	first, _, _ := strings.Cut(text, "\n")
	if strings.Count(first, string(delimiterSemicolon)) > strings.Count(first, string(delimiterComma)) {
		return delimiterSemicolon
	}
	return delimiterComma
}

func isHeader(record []string) bool {
	return slices.Contains(headerDateWords, strings.ToLower(strings.TrimSpace(record[colDate])))
}
