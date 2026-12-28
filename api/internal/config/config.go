// Package config loads runtime settings from environment variables.
package config

import (
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/mail"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/secretbox"
)

const (
	EnvDev  = "dev"
	EnvProd = "prod"
)

// Environment variable names. See .env.example for documentation.
const (
	VarAppEnv         = "APP_ENV"
	VarAppURL         = "APP_URL"
	VarHTTPAddr       = "HTTP_ADDR"
	VarDatabaseURL    = "DATABASE_URL"
	VarMigrateURL     = "MIGRATE_DATABASE_URL"
	VarDatabaseTLS    = "DATABASE_TLS"
	VarCookieSecure   = "COOKIE_SECURE"
	VarTrustedProxies = "TRUSTED_PROXIES"
	VarSMTPAddr       = "SMTP_ADDR"
	VarSMTPUser       = "SMTP_USER"
	VarSMTPPass       = "SMTP_PASS"
	VarSMTPTLS        = "SMTP_TLS"
	VarMailFrom       = "MAIL_FROM"
	VarMailFromName   = "MAIL_FROM_NAME"
	VarDocsEnabled    = "DOCS_ENABLED"
	VarStorageDir     = "STORAGE_DIR"
	VarEncryptionKey  = "ENCRYPTION_KEY"
)

// Defaults used when a variable is unset.
const (
	DefaultEnv          = EnvProd
	DefaultHTTPAddr     = ":8080"
	DefaultDevAppURL    = "http://localhost:5173"
	DefaultSMTPAddr     = "localhost:25"
	DefaultMailFrom     = "simdesk@localhost"
	DefaultMailFromName = "SimDesk"
	// DefaultDevStorageDir is relative to the working directory; production needs an
	// absolute STORAGE_DIR on persistent, backed-up disk.
	DefaultDevStorageDir = "data/storage"
	// DefaultDevEncryptionKey is a public key for development only ("simdesk-dev-only-key-do-not-use!").
	// Production needs its own ENCRYPTION_KEY.
	DefaultDevEncryptionKey = "c2ltZGVzay1kZXYtb25seS1rZXktZG8tbm90LXVzZSE="
)

const (
	listSeparator = ","
	schemeHTTPS   = "https"
	// unixSocketPrefix starts a database host that is a socket directory on this machine.
	unixSocketPrefix = "/"
)

// DatabaseTLS says whether production may reach the database without TLS.
type DatabaseTLS string

const (
	// DatabaseTLSAuto requires TLS, except for a database on this machine.
	DatabaseTLSAuto DatabaseTLS = "auto"
	// DatabaseTLSOff allows a database without TLS (one on a private network).
	DatabaseTLSOff DatabaseTLS = "off"
)

// DatabaseTLSPolicies lists the accepted values.
var DatabaseTLSPolicies = []DatabaseTLS{DatabaseTLSAuto, DatabaseTLSOff}

type Config struct {
	Env         string
	AppURL      *url.URL
	HTTPAddr    string
	DatabaseURL string
	// MigrateDatabaseURL connects as the tables' owner, for `simdesk migrate` only. DatabaseURL
	// when unset: then the app owns its tables.
	MigrateDatabaseURL string
	CookieSecure       bool
	TrustedProxies     []netip.Prefix
	SMTPAddr           string
	SMTPUser           string
	SMTPPass           string
	SMTPTLS            mail.TLSPolicy
	MailFrom           string
	MailFromName       string
	DocsEnabled        bool
	StorageDir         string
	EncryptionKey      []byte // secretbox key for secrets stored in the database
}

func (c Config) IsDev() bool { return c.Env == EnvDev }

func Load() (Config, error) {
	var errs []error
	c := Config{
		Env:          getenv(VarAppEnv, DefaultEnv),
		HTTPAddr:     getenv(VarHTTPAddr, DefaultHTTPAddr),
		DatabaseURL:  os.Getenv(VarDatabaseURL),
		SMTPAddr:     getenv(VarSMTPAddr, DefaultSMTPAddr),
		SMTPUser:     os.Getenv(VarSMTPUser),
		SMTPPass:     os.Getenv(VarSMTPPass),
		SMTPTLS:      mail.TLSPolicy(strings.ToLower(getenv(VarSMTPTLS, string(mail.TLSAuto)))),
		MailFrom:     getenv(VarMailFrom, DefaultMailFrom),
		MailFromName: getenv(VarMailFromName, DefaultMailFromName),
	}
	if !c.SMTPTLS.Valid() {
		errs = append(errs, fmt.Errorf("%s must be one of %v, got %q", VarSMTPTLS, mail.TLSPolicies, c.SMTPTLS))
	}
	if c.Env != EnvDev && c.Env != EnvProd {
		errs = append(errs, fmt.Errorf("%s must be %s or %s, got %q", VarAppEnv, EnvDev, EnvProd, c.Env))
	}
	dbTLS := DatabaseTLS(strings.ToLower(getenv(VarDatabaseTLS, string(DatabaseTLSAuto))))
	if !slices.Contains(DatabaseTLSPolicies, dbTLS) {
		errs = append(errs, fmt.Errorf("%s must be one of %v, got %q", VarDatabaseTLS, DatabaseTLSPolicies, dbTLS))
	}
	if c.DatabaseURL == "" {
		errs = append(errs, fmt.Errorf("%s is required", VarDatabaseURL))
	} else if !c.IsDev() && dbTLS == DatabaseTLSAuto {
		errs = append(errs, checkDatabaseTLS(VarDatabaseURL, c.DatabaseURL))
	}
	if c.MigrateDatabaseURL = getenv(VarMigrateURL, c.DatabaseURL); c.MigrateDatabaseURL != c.DatabaseURL && !c.IsDev() && dbTLS == DatabaseTLSAuto {
		errs = append(errs, checkDatabaseTLS(VarMigrateURL, c.MigrateDatabaseURL))
	}

	rawURL := os.Getenv(VarAppURL)
	if rawURL == "" && c.IsDev() {
		rawURL = DefaultDevAppURL
	}
	if u, err := url.Parse(strings.TrimRight(rawURL, "/")); err != nil || u.Scheme == "" || u.Host == "" {
		errs = append(errs, fmt.Errorf("%s must be an absolute URL, got %q", VarAppURL, rawURL))
	} else {
		c.AppURL = u
		if !c.IsDev() && u.Scheme != schemeHTTPS && !mail.IsLoopback(u.Hostname()) {
			// Reset links and sessions would cross the network in plain text.
			errs = append(errs, fmt.Errorf("%s must start with https:// in production, got %q", VarAppURL, rawURL))
		}
	}

	var err error
	if c.CookieSecure, err = getbool(VarCookieSecure, !c.IsDev()); err != nil {
		errs = append(errs, err)
	} else if !c.IsDev() && !c.CookieSecure {
		errs = append(errs, fmt.Errorf("%s can't be false in production: browsers would send the session over plain HTTP", VarCookieSecure))
	}
	if c.DocsEnabled, err = getbool(VarDocsEnabled, c.IsDev()); err != nil {
		errs = append(errs, err)
	}
	if c.TrustedProxies, err = parsePrefixes(os.Getenv(VarTrustedProxies)); err != nil {
		errs = append(errs, err)
	}
	c.StorageDir = strings.TrimSpace(os.Getenv(VarStorageDir))
	switch {
	case c.StorageDir == "" && c.IsDev():
		c.StorageDir = DefaultDevStorageDir
	case c.StorageDir == "":
		errs = append(errs, fmt.Errorf("%s is required", VarStorageDir))
	case !c.IsDev() && !filepath.IsAbs(c.StorageDir):
		errs = append(errs, fmt.Errorf("%s must be an absolute path, got %q", VarStorageDir, c.StorageDir))
	}
	rawKey := os.Getenv(VarEncryptionKey)
	switch {
	case strings.TrimSpace(rawKey) == "" && c.IsDev():
		rawKey = DefaultDevEncryptionKey
	case strings.TrimSpace(rawKey) == "":
		errs = append(errs, fmt.Errorf("%s is required: 32 random bytes, base64 (openssl rand -base64 32)", VarEncryptionKey))
	}
	if rawKey != "" {
		if c.EncryptionKey, err = secretbox.ParseKey(rawKey); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", VarEncryptionKey, err))
		} else if !c.IsDev() && isDevKey(c.EncryptionKey) {
			// Compared decoded: the key parser also takes unpadded and URL-safe spellings.
			errs = append(errs, fmt.Errorf("%s is the public development key; generate your own", VarEncryptionKey))
		}
	}
	return c, errors.Join(errs...)
}

// checkDatabaseTLS refuses a database on another machine that the connection may reach without
// TLS: sslmode disable, allow, or prefer (the default), which falls back to plain text.
func checkDatabaseTLS(variable, databaseURL string) error {
	c, err := pgconn.ParseConfig(databaseURL)
	if err != nil {
		return fmt.Errorf("%s: %w", variable, err)
	}
	plain := func(host string, t *tls.Config) bool {
		return t == nil && !strings.HasPrefix(host, unixSocketPrefix) && !mail.IsLoopback(host)
	}
	refused := plain(c.Host, c.TLSConfig)
	for _, f := range c.Fallbacks {
		refused = refused || plain(f.Host, f.TLSConfig)
	}
	if !refused {
		return nil
	}
	return fmt.Errorf("%s may reach the database on %s without TLS: add sslmode=require (or verify-full), or set %s=%s on a private network",
		variable, c.Host, VarDatabaseTLS, DatabaseTLSOff)
}

func isDevKey(key []byte) bool {
	dev, err := secretbox.ParseKey(DefaultDevEncryptionKey)
	return err == nil && bytes.Equal(key, dev)
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getbool(key string, fallback bool) (bool, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false, got %q", key, v)
	}
	return b, nil
}

// parsePrefixes parses a comma-separated list of CIDRs or single addresses.
func parsePrefixes(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for part := range strings.SplitSeq(s, listSeparator) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if p, err := netip.ParsePrefix(part); err == nil {
			if p.Bits() == 0 {
				// Trusting every address would let anyone set their own X-Forwarded-For and dodge
				// the per-address sign-in limits.
				return nil, fmt.Errorf("%s: %q trusts every address; list your proxies' addresses", VarTrustedProxies, part)
			}
			out = append(out, p.Masked())
			continue
		}
		addr, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("%s: invalid address or CIDR %q", VarTrustedProxies, part)
		}
		out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return out, nil
}
