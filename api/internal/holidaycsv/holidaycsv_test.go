package holidaycsv

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/calendar"
)

const testMaxName = 20

func d(y int, m time.Month, day int) calendar.Date { return calendar.NewDate(y, m, day) }

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []Row
	}{
		{
			name: "comma, no header",
			in:   "2026-08-17,Kemerdekaan\n2026-12-25,Natal\n",
			want: []Row{
				{Line: 1, DateText: "2026-08-17", Date: d(2026, 8, 17), Name: "Kemerdekaan"},
				{Line: 2, DateText: "2026-12-25", Date: d(2026, 12, 25), Name: "Natal"},
			},
		},
		{
			name: "semicolon with header, BOM, CRLF and day-first dates",
			in:   "\xEF\xBB\xBFTanggal;Nama\r\n17/08/2026;Kemerdekaan, HUT RI\r\n1/6/2026;Pancasila\r\n",
			want: []Row{
				{Line: 2, DateText: "17/08/2026", Date: d(2026, 8, 17), Name: "Kemerdekaan, HUT RI"},
				{Line: 3, DateText: "1/6/2026", Date: d(2026, 6, 1), Name: "Pancasila"},
			},
		},
		{
			name: "quoted name with a comma, blank lines and spaces",
			in:   "date,name\n\n 2026-01-01 , \"Tahun Baru, 2026\"\n",
			want: []Row{{Line: 3, DateText: "2026-01-01", Date: d(2026, 1, 1), Name: "Tahun Baru, 2026"}},
		},
		{
			name: "trailing empty columns are fine",
			in:   "2026-01-01;Tahun Baru;;\n",
			want: []Row{{Line: 1, DateText: "2026-01-01", Date: d(2026, 1, 1), Name: "Tahun Baru"}},
		},
		{
			name: "row problems",
			in: strings.Join([]string{
				"31/02/2026,Not a day",
				"2026-13-01,Not a month",
				"tomorrow,Words",
				"2026-05-01",
				"2026-05-02,   ",
				"2026-05-03," + strings.Repeat("x", testMaxName+1),
				"2026-05-04,Labour,extra",
				"2026-05-05,First",
				"05/05/2026,Same day again",
			}, "\n"),
			want: []Row{
				{Line: 1, DateText: "31/02/2026", Name: "Not a day", Problem: ProblemBadDate},
				{Line: 2, DateText: "2026-13-01", Name: "Not a month", Problem: ProblemBadDate},
				{Line: 3, DateText: "tomorrow", Name: "Words", Problem: ProblemBadDate},
				{Line: 4, DateText: "2026-05-01", Date: d(2026, 5, 1), Problem: ProblemMissingName},
				{Line: 5, DateText: "2026-05-02", Date: d(2026, 5, 2), Problem: ProblemMissingName},
				{Line: 6, DateText: "2026-05-03", Date: d(2026, 5, 3), Name: strings.Repeat("x", testMaxName+1), Problem: ProblemNameTooLong},
				{Line: 7, DateText: "2026-05-04", Date: d(2026, 5, 4), Name: "Labour", Problem: ProblemExtraColumns},
				{Line: 8, DateText: "2026-05-05", Date: d(2026, 5, 5), Name: "First"},
				{Line: 9, DateText: "05/05/2026", Date: d(2026, 5, 5), Name: "Same day again", Problem: ProblemDuplicateDate},
			},
		},
		{
			name: "a name at the limit counts characters, not bytes",
			in:   "2026-01-01," + strings.Repeat("é", testMaxName),
			want: []Row{{Line: 1, DateText: "2026-01-01", Date: d(2026, 1, 1), Name: strings.Repeat("é", testMaxName)}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.in, testMaxName)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d rows %+v, want %d", len(got), got, len(tt.want))
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("row %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestParseFileErrors(t *testing.T) {
	tooMany := strings.Repeat("2026-01-01,x\n", MaxRows+1)
	tests := []struct {
		name string
		in   string
		want error
	}{
		{"empty", "", ErrEmpty},
		{"header only", "date,name\n", ErrEmpty},
		{"blank lines only", "\n\n\r\n", ErrEmpty},
		{"too large", strings.Repeat("x", MaxBytes+1), ErrTooLarge},
		{"too many rows", tooMany, ErrTooManyRows},
		{"bare quote", "2026-01-01,Tahun \"Baru\n", ErrUnreadable},
		{"not UTF-8", "2026-01-01,\xff\n", ErrUnreadable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Parse(tt.in, testMaxName); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}
	if rows, err := Parse(strings.Repeat("2026-01-01,x\n", MaxRows), testMaxName); err != nil || len(rows) != MaxRows {
		t.Fatalf("MaxRows rows: %d, %v", len(rows), err)
	}
}
