// Package testlabels checks that a package's label templates say the same things in every
// language. Only tests import it.
package testlabels

import (
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/lang"
)

var (
	block  = regexp.MustCompile(`(?s)\{\{-? *define "([^"]+)" *-?\}\}`)
	field  = regexp.MustCompile(`\.[A-Z][A-Za-z]*`)
	emDash = "—"
)

// Check compares the label files format names (one %s, the language) in files: the same blocks,
// each reading the same fields, and no em dash.
func Check(t *testing.T, files fs.FS, format string) {
	t.Helper()
	want := blocks(t, files, format, lang.English)
	for _, l := range lang.Languages {
		got := blocks(t, files, format, l)
		for name, fields := range want {
			other, ok := got[name]
			if !ok {
				t.Errorf("%s has no block %q", l, name)
			} else if !slices.Equal(fields, other) {
				t.Errorf("%s block %q reads %v, want %v", l, name, other, fields)
			}
		}
		for name := range got {
			if _, ok := want[name]; !ok {
				t.Errorf("%s has a block %q English lacks", l, name)
			}
		}
	}
}

// blocks maps each block of a label file to the fields it reads, sorted, each once.
func blocks(t *testing.T, files fs.FS, format string, l lang.Language) map[string][]string {
	t.Helper()
	name := fmt.Sprintf(format, l)
	raw, err := fs.ReadFile(files, name)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, emDash) {
		t.Errorf("%s has an em dash", name)
	}
	out := map[string][]string{}
	starts := block.FindAllStringSubmatchIndex(text, -1)
	for i, m := range starts {
		end := len(text)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		fields := field.FindAllString(text[m[1]:end], -1)
		slices.Sort(fields)
		out[text[m[2]:m[3]]] = slices.Compact(fields)
	}
	return out
}
