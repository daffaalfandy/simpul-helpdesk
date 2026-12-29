// Package lang holds the languages people read SimDesk in, and how each one writes dates and
// times. It is pure; copy lives in each package's templates and in the web app's translation files.
package lang

import (
	"fmt"
	"slices"
	"time"
)

// Language is a language code. Values match the users.language and
// organizations.default_language CHECK constraints.
type Language string

const (
	English    Language = "en"
	Indonesian Language = "id"
)

// Default is a new organization's language (owner, 29 Dec), and what an install without one uses.
const Default = Indonesian

// Languages lists every language.
var Languages = []Language{English, Indonesian}

func (l Language) Valid() bool { return slices.Contains(Languages, l) }

// OrDefault is l, or Default when l isn't a language SimDesk has.
func (l Language) OrDefault() Language {
	if l.Valid() {
		return l
	}
	return Default
}

// monthNames are the full month names, January first.
var monthNames = map[Language][12]string{
	English: {"January", "February", "March", "April", "May", "June",
		"July", "August", "September", "October", "November", "December"},
	Indonesian: {"Januari", "Februari", "Maret", "April", "Mei", "Juni",
		"Juli", "Agustus", "September", "Oktober", "November", "Desember"},
}

// shortMonthNames match the web app's Intl formats for en-GB and id-ID.
var shortMonthNames = map[Language][12]string{
	English:    {"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sept", "Oct", "Nov", "Dec"},
	Indonesian: {"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"},
}

// clockLayouts write a time of day. Indonesian separates hours and minutes with a full stop (EYD).
var clockLayouts = map[Language]string{English: "15:04", Indonesian: "15.04"}

// MonthName is a month in full: "December", "Desember".
func (l Language) MonthName(m time.Month) string { return monthNames[l.OrDefault()][m-1] }

// Clock is a time of day: "15:04", "15.04".
func (l Language) Clock(t time.Time) string { return t.Format(clockLayouts[l.OrDefault()]) }

// ShortDay is a day and month: "29 Dec", "29 Des".
func (l Language) ShortDay(t time.Time) string {
	return fmt.Sprintf("%d %s", t.Day(), shortMonthNames[l.OrDefault()][t.Month()-1])
}

// LongDate is a full date: "29 December 2026", "29 Desember 2026".
func (l Language) LongDate(t time.Time) string {
	return fmt.Sprintf("%d %s %d", t.Day(), l.MonthName(t.Month()), t.Year())
}
