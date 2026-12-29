// Package priorities holds the priority names and descriptions requesters see. They are shared by
// every project (follow-up #1); SLA targets live on each project.
package priorities

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/audit"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
)

// Audit action and target type. Priority levels have no UUID, so entries carry the code in data.
const (
	ActionUpdated       = "priority_level.updated"
	TargetPriorityLevel = "priority_level"
)

const (
	dataCode        = "code"
	dataName        = "name"
	dataDescription = "description"
)

// Field limits, matching the database CHECK constraints.
const (
	MaxNameLen        = 40
	MaxDescriptionLen = 200
)

// Level is one priority's name and description. Nil is the built-in wording, which each reader
// sees in their own language; anything else is shown as typed (owner, 29 Dec).
type Level struct {
	Code        sla.Priority
	Name        *string
	Description *string
}

type Service struct {
	store *store.Store
}

func NewService(st *store.Store) *Service { return &Service{store: st} }

// List returns the organization's five levels, P0 first.
func (s *Service) List(ctx context.Context, orgID uuid.UUID) ([]Level, error) {
	rows, err := s.store.Q().ListPriorityLevels(ctx, orgID)
	if err != nil {
		return nil, err
	}
	out := make([]Level, 0, len(rows))
	for _, r := range rows {
		out = append(out, Level{Code: sla.Priority(r.Code), Name: r.Name, Description: r.Description})
	}
	return out, nil
}

// Update replaces every level's name and description. Each changed level gets an audit entry.
func (s *Service) Update(ctx context.Context, actor audit.Actor, orgID uuid.UUID, in []Level) ([]Level, error) {
	levels, err := normalize(in)
	if err != nil {
		return nil, err
	}
	err = s.store.Tx(ctx, func(tx store.Tx) error {
		old, err := tx.Q.ListPriorityLevelsForUpdate(ctx, orgID)
		if err != nil {
			return err
		}
		before := make(map[string]db.ListPriorityLevelsForUpdateRow, len(old))
		for _, r := range old {
			before[r.Code] = r
		}
		for _, l := range levels {
			prev := before[string(l.Code)]
			changes := audit.Changes{}
			audit.Track(changes, dataName, deref(prev.Name), deref(l.Name))
			audit.Track(changes, dataDescription, deref(prev.Description), deref(l.Description))
			if len(changes) == 0 {
				continue
			}
			if err := tx.Q.UpdatePriorityLevel(ctx, db.UpdatePriorityLevelParams{
				OrganizationID: orgID, Code: string(l.Code), Name: l.Name, Description: l.Description,
			}); err != nil {
				return err
			}
			changes[dataCode] = l.Code
			if err := audit.Write(ctx, tx.Q, actor.Entry(ActionUpdated, TargetPriorityLevel, nil, changes)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.List(ctx, orgID)
}

// normalize trims the text, reads an empty one as the built-in wording and checks there is exactly one level per priority, ordered P0–P4.
func normalize(in []Level) ([]Level, error) {
	invalid := apperr.Invalid(apperr.CodeInvalidPriorityLevels,
		"Check the priority names and descriptions", "Names are up to 40 characters, descriptions up to 200.")
	if len(in) != len(sla.Priorities) {
		return nil, invalid
	}
	byCode := make(map[sla.Priority]Level, len(in))
	for _, l := range in {
		l.Name, l.Description = trimmed(l.Name), trimmed(l.Description)
		_, dup := byCode[l.Code]
		if !l.Code.Valid() || dup ||
			utf8.RuneCountInString(deref(l.Name)) > MaxNameLen ||
			utf8.RuneCountInString(deref(l.Description)) > MaxDescriptionLen {
			return nil, invalid
		}
		byCode[l.Code] = l
	}
	out := make([]Level, 0, len(sla.Priorities))
	for _, p := range sla.Priorities {
		out = append(out, byCode[p])
	}
	return out, nil
}

// trimmed is the text without outer spaces, nil when nothing is left.
func trimmed(s *string) *string {
	if v := strings.TrimSpace(deref(s)); v != "" {
		return &v
	}
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
