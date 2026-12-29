package lang

import (
	"testing"
	"time"
)

func TestDates(t *testing.T) {
	at := time.Date(2026, time.May, 9, 7, 5, 0, 0, time.UTC)
	tests := []struct {
		l                     Language
		clock, short, long, m string
	}{
		{English, "07:05", "9 May", "9 May 2026", "August"},
		{Indonesian, "07.05", "9 Mei", "9 Mei 2026", "Agustus"},
		{"fr", "07.05", "9 Mei", "9 Mei 2026", "Agustus"}, // unknown: the default
	}
	for _, tt := range tests {
		if got := tt.l.Clock(at); got != tt.clock {
			t.Errorf("%s clock = %q, want %q", tt.l, got, tt.clock)
		}
		if got := tt.l.ShortDay(at); got != tt.short {
			t.Errorf("%s short day = %q, want %q", tt.l, got, tt.short)
		}
		if got := tt.l.LongDate(at); got != tt.long {
			t.Errorf("%s long date = %q, want %q", tt.l, got, tt.long)
		}
		if got := tt.l.MonthName(time.August); got != tt.m {
			t.Errorf("%s August = %q, want %q", tt.l, got, tt.m)
		}
	}
}

func TestEveryLanguageHasItsNames(t *testing.T) {
	for _, l := range Languages {
		if clockLayouts[l] == "" {
			t.Errorf("%s has no clock layout", l)
		}
		for m := range 12 {
			if monthNames[l][m] == "" || shortMonthNames[l][m] == "" {
				t.Errorf("%s has no name for month %d", l, m+1)
			}
		}
	}
	if !Default.Valid() {
		t.Errorf("default language %q isn't one", Default)
	}
}
