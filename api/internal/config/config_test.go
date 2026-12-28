package config

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/mail"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/secretbox"
)

// prodEnv sets a valid production environment; tests change one variable from there.
func prodEnv(t *testing.T) {
	t.Helper()
	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", secretbox.KeyBytes)))
	for name, value := range map[string]string{
		VarAppEnv: EnvProd, VarAppURL: "https://help.example.test", VarDatabaseURL: "postgres://localhost/simdesk",
		VarStorageDir: "/var/lib/simdesk", VarEncryptionKey: key, VarTrustedProxies: "", VarSMTPTLS: "",
		VarCookieSecure: "", VarDatabaseTLS: "", VarMigrateURL: "",
	} {
		t.Setenv(name, value)
	}
}

func TestLoadProduction(t *testing.T) {
	prodEnv(t)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.MigrateDatabaseURL != c.DatabaseURL {
		t.Fatalf("migrations use %q, want the app's own role by default", c.MigrateDatabaseURL)
	}
	if !c.CookieSecure || c.DocsEnabled || c.SMTPTLS != mail.TLSAuto {
		t.Fatalf("production defaults = %+v", c)
	}
}

func TestLoadRefusesUnsafeSettings(t *testing.T) {
	devKey := strings.TrimRight(DefaultDevEncryptionKey, "=")
	tests := []struct {
		name, variable, value, want string
	}{
		{"the dev key", VarEncryptionKey, DefaultDevEncryptionKey, "public development key"},
		{"the dev key unpadded", VarEncryptionKey, devKey, "public development key"},
		{"the dev key URL-safe", VarEncryptionKey, strings.NewReplacer("+", "-", "/", "_").Replace(devKey), "public development key"},
		{"trusting every IPv4 address", VarTrustedProxies, "10.0.0.1, 0.0.0.0/0", "trusts every address"},
		{"trusting every IPv6 address", VarTrustedProxies, "::/0", "trusts every address"},
		{"an unknown TLS policy", VarSMTPTLS, "sometimes", VarSMTPTLS},
		{"an insecure session cookie", VarCookieSecure, "false", VarCookieSecure},
		{"a plain HTTP address", VarAppURL, "http://help.example.test", "https://"},
		{"a remote database without TLS", VarDatabaseURL, "postgres://db.example.test/simdesk?sslmode=disable", "without TLS"},
		{"a remote database that may skip TLS", VarDatabaseURL, "postgres://db.example.test/simdesk", "without TLS"},
		{"a second database host without TLS", VarDatabaseURL, "postgres://localhost,db.example.test/simdesk?sslmode=disable", "without TLS"},
		{"a remote database without TLS for migrations", VarMigrateURL, "postgres://db.example.test/simdesk?sslmode=disable", VarMigrateURL},
		{"an unknown database TLS policy", VarDatabaseTLS, "maybe", VarDatabaseTLS},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prodEnv(t)
			t.Setenv(tt.variable, tt.value)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Load() error = %v, want it to mention %q", err, tt.want)
			}
		})
	}
}

// Addresses on this machine need no TLS, and a private network can opt out.
func TestLoadAcceptsSafeSettings(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{"a local address over HTTP", map[string]string{VarAppURL: "http://localhost:8080"}},
		{"a local database without TLS", map[string]string{VarDatabaseURL: "postgres://127.0.0.1/simdesk?sslmode=disable"}},
		{"a database socket", map[string]string{VarDatabaseURL: "host=/var/run/postgresql dbname=simdesk"}},
		{"a remote database with TLS", map[string]string{VarDatabaseURL: "postgres://db.example.test/simdesk?sslmode=require"}},
		{"a private database, opted out", map[string]string{VarDatabaseURL: "postgres://db/simdesk", VarDatabaseTLS: "off"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prodEnv(t)
			for name, value := range tt.env {
				t.Setenv(name, value)
			}
			if _, err := Load(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
