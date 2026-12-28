package store_test

import (
	"context"
	"net/url"
	"testing"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testdb"
)

// The app's connections have time limits, a DATABASE_URL can set its own, and migrations have none.
func TestConnectionTimeouts(t *testing.T) {
	ctx := context.Background()
	base := testdb.New(t).Pool().Config().ConnString()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("statement_timeout", "5000")
	u.RawQuery = q.Encode()
	tests := []struct {
		name, url string
		open      func(context.Context, string) (*store.Store, error)
		want      map[string]string
	}{
		{"the app", base, store.Open, map[string]string{
			"statement_timeout": "1min", "lock_timeout": "10s", "idle_in_transaction_session_timeout": "1min"}},
		{"a URL with its own", u.String(), store.Open, map[string]string{"statement_timeout": "5s", "lock_timeout": "10s"}},
		{"migrations", base, store.OpenForMigrations, map[string]string{
			"statement_timeout": "0", "lock_timeout": "0", "idle_in_transaction_session_timeout": "0"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, err := tt.open(ctx, tt.url)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			for name, want := range tt.want {
				var got string
				if err := st.Pool().QueryRow(ctx, "SELECT current_setting($1)", name).Scan(&got); err != nil || got != want {
					t.Errorf("%s = %q (err %v), want %q", name, got, err, want)
				}
			}
		})
	}
}
