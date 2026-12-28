package commonpasswords

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// minListed is the shortest password on the list: auth.MinPasswordLen, below which length refuses.
const minListed = 10

func TestContains(t *testing.T) {
	for pw, want := range map[string]bool{
		"1234567890": true, "password123": true, "PassWord123": true, "qwertyuiop": true,
		"correct-horse-battery": false, "": false, "password": false,
	} {
		if got := Contains(pw); got != want {
			t.Errorf("Contains(%q) = %v, want %v", pw, got, want)
		}
	}
}

func TestListIsReadyToMatch(t *testing.T) {
	if len(set()) < 2000 {
		t.Fatalf("only %d passwords: is the list embedded?", len(set()))
	}
	for pw := range set() {
		if utf8.RuneCountInString(pw) < minListed || pw != strings.ToLower(pw) {
			t.Errorf("%q can never match", pw)
		}
	}
}
