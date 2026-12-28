package httpapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestClientIP(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("127.0.0.1/32")}
	tests := []struct {
		name    string
		remote  string
		xff     []string
		trusted []netip.Prefix
		want    string
	}{
		{"direct client", "203.0.113.7:5000", nil, proxies, "203.0.113.7"},
		{"untrusted peer cannot spoof", "203.0.113.7:5000", []string{"1.2.3.4"}, proxies, "203.0.113.7"},
		{"trusted proxy forwards client", "10.1.2.3:443", []string{"198.51.100.9"}, proxies, "198.51.100.9"},
		{"right-most untrusted hop wins", "10.1.2.3:443", []string{"1.2.3.4, 198.51.100.9, 10.9.9.9"}, proxies, "198.51.100.9"},
		{"multiple headers", "127.0.0.1:1", []string{"1.2.3.4", "198.51.100.9"}, proxies, "198.51.100.9"},
		{"all hops trusted", "10.1.2.3:443", []string{"10.0.0.5"}, proxies, "10.0.0.5"},
		{"no proxies configured", "10.1.2.3:443", []string{"198.51.100.9"}, nil, "10.1.2.3"},
		{"ipv4-mapped ipv6", "[::ffff:203.0.113.7]:80", nil, nil, "203.0.113.7"},
		{"garbage in header ignored", "10.1.2.3:443", []string{"nonsense, 198.51.100.9"}, proxies, "198.51.100.9"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ClientIP(tt.remote, tt.xff, tt.trusted); got.String() != tt.want {
				t.Fatalf("ClientIP = %s, want %s", got, tt.want)
			}
		})
	}
}

// A proxy missing from TRUSTED_PROXIES is worth one warning, not one per request; a trusted one
// and direct visitors are worth none.
func TestUntrustedProxyWarnsOnce(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	tests := []struct {
		name, remote, forwarded string
		warnings                int
	}{
		{"a proxy that isn't listed", "10.1.2.3:443", "198.51.100.9", 1},
		{"a listed proxy", "127.0.0.1:443", "198.51.100.9", 0},
		{"a direct visitor", "203.0.113.7:5000", "", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logged bytes.Buffer
			h := withRequestInfo(trusted, browserCookieNameSecure, slog.New(slog.NewTextHandler(&logged, nil)))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			for range 3 {
				r := httptest.NewRequest(http.MethodGet, "/", nil)
				r.RemoteAddr = tt.remote
				if tt.forwarded != "" {
					r.Header.Set(headerForwardedFor, tt.forwarded)
				}
				h.ServeHTTP(httptest.NewRecorder(), r)
			}
			if got := strings.Count(logged.String(), "level=WARN"); got != tt.warnings {
				t.Fatalf("%d warnings, want %d:\n%s", got, tt.warnings, logged.String())
			}
		})
	}
}
