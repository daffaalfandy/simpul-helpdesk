// Package commonpasswords knows passwords that turn up again and again in leaks, so nobody picks
// one an attacker tries first. The list ships with the binary: installs work offline.
package commonpasswords

import (
	_ "embed"
	"strings"
	"sync"
)

// passwords.txt is SecLists' xato-net-10-million-passwords-100000.txt (MIT, see LICENSE), lower
// case, sorted, and cut to 10 characters or more: shorter ones are refused by length already.
//
//go:embed passwords.txt
var passwords string

var set = sync.OnceValue(func() map[string]struct{} {
	out := map[string]struct{}{}
	for line := range strings.Lines(passwords) {
		if pw := strings.TrimSpace(line); pw != "" {
			out[pw] = struct{}{}
		}
	}
	return out
})

// Contains reports whether pw is on the list, whatever its upper and lower case.
func Contains(pw string) bool {
	_, ok := set()[strings.ToLower(pw)]
	return ok
}
