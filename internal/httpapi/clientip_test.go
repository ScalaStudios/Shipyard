package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, p := range list {
		out[i] = netip.MustParsePrefix(p)
	}
	return out
}

func TestResolveClientIP(t *testing.T) {
	proxies := prefixes("10.0.0.0/8", "173.245.48.0/20", "2001:db8::/64")
	cases := []struct {
		name    string
		remote  string
		trusted []netip.Prefix
		header  string
		values  map[string][]string
		want    string
	}{
		{"no trusted proxies ignores spoofed xff", "203.0.113.9:4000", nil, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"1.1.1.1"}}, "203.0.113.9"},
		{"untrusted peer xff", "203.0.113.9:4000", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"1.1.1.1"}}, "203.0.113.9"},
		{"untrusted peer forwarded", "203.0.113.9:4000", proxies, "Forwarded", map[string][]string{"Forwarded": {"for=1.1.1.1"}}, "203.0.113.9"},
		{"untrusted peer x-real-ip", "203.0.113.9:4000", proxies, "X-Real-IP", map[string][]string{"X-Real-Ip": {"1.1.1.1"}}, "203.0.113.9"},
		{"untrusted peer cf-connecting-ip", "203.0.113.9:4000", proxies, "CF-Connecting-IP", map[string][]string{"Cf-Connecting-Ip": {"1.1.1.1"}}, "203.0.113.9"},
		{"trusted single hop", "10.0.0.2:4000", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"198.51.100.7"}}, "198.51.100.7"},
		{"trusted peer without header", "10.0.0.2:4000", proxies, "X-Forwarded-For", nil, "10.0.0.2"},
		{"multi hop with spoofed leftmost entries", "10.0.0.2:4000", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"6.6.6.6, 7.7.7.7, 198.51.100.7, 173.245.48.5, 10.0.0.9"}}, "198.51.100.7"},
		{"multiple xff header lines", "10.0.0.2:4000", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"6.6.6.6", "198.51.100.7, 10.0.0.9"}}, "198.51.100.7"},
		{"every hop trusted", "10.0.0.2:4000", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"10.0.0.5, 10.0.0.9"}}, "10.0.0.5"},
		{"malformed proxy hop falls back to peer", "10.0.0.2:4000", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"198.51.100.7, garbage"}}, "10.0.0.2"},
		{"malformed spoofed entry left of client is ignored", "10.0.0.2:4000", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"<script>, 198.51.100.7"}}, "198.51.100.7"},
		{"empty xff", "10.0.0.2:4000", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {""}}, "10.0.0.2"},
		{"trailing comma", "10.0.0.2:4000", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"198.51.100.7,"}}, "10.0.0.2"},
		{"xff with port and bracketed ipv6", "10.0.0.2:4000", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"[2001:db8:1::7], 198.51.100.7:5555, 10.0.0.9"}}, "198.51.100.7"},
		{"xff bracketed ipv6", "10.0.0.2:4000", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"[2001:db8:1::7]"}}, "2001:db8:1::7"},
		{"xff ignored when another header is configured", "10.0.0.2:4000", proxies, "CF-Connecting-IP", map[string][]string{"X-Forwarded-For": {"198.51.100.7"}}, "10.0.0.2"},
		{"forwarded quoted ipv6 with port", "10.0.0.2:4000", proxies, "Forwarded", map[string][]string{"Forwarded": {`for=6.6.6.6, for="[2001:db8:cafe::17]:4711";proto=https, for=10.0.0.9`}}, "2001:db8:cafe::17"},
		{"forwarded quoted ipv4 with port", "10.0.0.2:4000", proxies, "Forwarded", map[string][]string{"Forwarded": {`proto=https;For="198.51.100.7:1234"`}}, "198.51.100.7"},
		{"forwarded unknown", "10.0.0.2:4000", proxies, "Forwarded", map[string][]string{"Forwarded": {"for=unknown"}}, "10.0.0.2"},
		{"forwarded obfuscated", "10.0.0.2:4000", proxies, "Forwarded", map[string][]string{"Forwarded": {"for=_hidden"}}, "10.0.0.2"},
		{"forwarded without for", "10.0.0.2:4000", proxies, "Forwarded", map[string][]string{"Forwarded": {"proto=https;host=example.com"}}, "10.0.0.2"},
		{"forwarded unterminated quote", "10.0.0.2:4000", proxies, "Forwarded", map[string][]string{"Forwarded": {`for="198.51.100.7`}}, "10.0.0.2"},
		{"trusted x-real-ip", "10.0.0.2:4000", proxies, "X-Real-IP", map[string][]string{"X-Real-Ip": {"198.51.100.7"}}, "198.51.100.7"},
		{"trusted cf-connecting-ip ipv6", "10.0.0.2:4000", proxies, "CF-Connecting-IP", map[string][]string{"Cf-Connecting-Ip": {"2001:db8:9::1"}}, "2001:db8:9::1"},
		{"malformed cf-connecting-ip", "10.0.0.2:4000", proxies, "CF-Connecting-IP", map[string][]string{"Cf-Connecting-Ip": {"1.2.3.4.5"}}, "10.0.0.2"},
		{"trusted ipv6 peer", "[2001:db8::2]:443", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"2001:db8:1::5"}}, "2001:db8:1::5"},
		{"untrusted ipv6 peer", "[2001:db8:ffff::2]:443", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"198.51.100.7"}}, "2001:db8:ffff::2"},
		{"ipv4-mapped trusted peer", "[::ffff:10.0.0.2]:443", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"198.51.100.7"}}, "198.51.100.7"},
		{"unparseable remote addr", "pipe", proxies, "X-Forwarded-For", map[string][]string{"X-Forwarded-For": {"198.51.100.7"}}, "pipe"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tc.remote
			for k, vs := range tc.values {
				for _, v := range vs {
					r.Header.Add(k, v)
				}
			}
			if got := resolveClientIP(r, tc.trusted, tc.header); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestClientIPMiddleware(t *testing.T) {
	s := &Server{opts: Options{TrustedProxies: prefixes("10.0.0.0/8"), ClientIPHeader: "X-Forwarded-For"}}
	var seen string
	h := s.withClientIP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Forwarded-For", "9.9.9.9")
		seen = clientIP(r)
	}))
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.2:1"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 198.51.100.7")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if seen != "198.51.100.7" {
		t.Fatalf("middleware resolved %q", seen)
	}

	bare := httptest.NewRequest(http.MethodGet, "/", nil)
	bare.RemoteAddr = "203.0.113.9:1"
	bare.Header.Set("X-Forwarded-For", "6.6.6.6")
	if got := clientIP(bare); got != "203.0.113.9" {
		t.Fatalf("clientIP without middleware trusted the header: %q", got)
	}
}

func TestTokenFailureLimiterUsesResolvedClientIP(t *testing.T) {
	s, id := newDBTestServer(t)
	h := s.Handler()
	call := func(remote, xff string) int {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		req.Header.Set("Authorization", "Bearer sy_pat_bogus-"+id)
		req.RemoteAddr = remote
		req.Header.Set("X-Forwarded-For", xff)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	for i := 0; i < 25; i++ {
		call("203.0.113.9:4000", fmt.Sprintf("10.1.%d.1", i))
	}
	if code := call("203.0.113.9:4000", "10.2.0.1"); code != http.StatusTooManyRequests {
		t.Fatalf("rotating X-Forwarded-For bypassed the limiter: got %d", code)
	}

	s.opts.TrustedProxies = prefixes("10.0.0.0/8")
	s.opts.ClientIPHeader = "X-Forwarded-For"
	for i := 0; i < 25; i++ {
		call("10.0.0.2:4000", fmt.Sprintf("10.3.%d.1, 198.51.100.7", i))
	}
	if code := call("10.0.0.2:4000", "10.4.0.1, 198.51.100.7"); code != http.StatusTooManyRequests {
		t.Fatalf("spoofed leftmost entries bypassed the limiter: got %d", code)
	}
	if code := call("10.0.0.2:4000", "198.51.100.8"); code != http.StatusUnauthorized {
		t.Fatalf("another client behind the same proxy was blocked: got %d", code)
	}
}

func TestLoginRecordsResolvedClientIP(t *testing.T) {
	ctx := context.Background()
	s, id := newDBTestServer(t)
	s.opts.TrustedProxies = prefixes("10.0.0.0/8")
	s.opts.ClientIPHeader = "X-Forwarded-For"
	user, err := s.identity.CreateUser(ctx, "ip"+id, "ip"+id+"@example.test", "", "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"login":"ip`+id+`","password":"correct-horse-battery"}`))
	req.RemoteAddr = "10.0.0.2:4000"
	req.Header.Set("X-Forwarded-For", "6.6.6.6, 198.51.100.23, 10.0.0.9")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	var auditIP, sessionIP string
	if err := s.pool.QueryRow(ctx, `SELECT host(ip) FROM audit_events WHERE actor_user_id = $1 AND action = 'user.login'`, user.ID).Scan(&auditIP); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT host(ip) FROM sessions WHERE user_id = $1`, user.ID).Scan(&sessionIP); err != nil {
		t.Fatal(err)
	}
	if auditIP != "198.51.100.23" || sessionIP != "198.51.100.23" {
		t.Fatalf("audit ip %q, session ip %q", auditIP, sessionIP)
	}
}
