package priorities

import (
	_ "embed"
	"encoding/json"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/lang"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
)

// namesJSON holds the built-in names per language, for emails and the SLA report's files. The web
// app has the same names, and the descriptions, in its translation files (priority.builtin).
//
//go:embed names.json
var namesJSON []byte

var builtinNames = func() map[lang.Language]map[sla.Priority]string {
	var names map[lang.Language]map[sla.Priority]string
	if err := json.Unmarshal(namesJSON, &names); err != nil {
		panic("priorities: names.json: " + err.Error())
	}
	return names
}()

// Name is what a reader of l sees for a level: the organization's own name, or the built-in one
// when it has none.
func Name(l lang.Language, code sla.Priority, own *string) string {
	if own != nil && *own != "" {
		return *own
	}
	return builtinNames[l.OrDefault()][code]
}
