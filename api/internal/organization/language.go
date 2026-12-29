package organization

import (
	"context"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/lang"
)

// LanguageOf is the language userID reads: their own choice, else the default of orgID (uuid.Nil:
// the organization they belong to or last worked in).
func LanguageOf(ctx context.Context, q *db.Queries, userID, orgID uuid.UUID) (lang.Language, error) {
	params := db.GetUserLanguageParams{ID: userID, Fallback: string(lang.Default)}
	if orgID != uuid.Nil {
		params.OrganizationID = &orgID
	}
	l, err := q.GetUserLanguage(ctx, params)
	return lang.Language(l), err
}
