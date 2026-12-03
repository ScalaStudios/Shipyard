package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBlockedRanges(t *testing.T) {
	denied := []string{
		"0.0.0.0", "0.1.2.3", "10.0.0.1", "100.64.0.1", "100.127.255.254", "127.0.0.1", "127.255.255.254",
		"169.254.169.254", "169.254.0.1", "172.16.0.1", "172.31.255.255", "192.0.0.1", "192.0.2.1", "192.88.99.1",
		"192.168.1.1", "198.18.0.1", "198.19.255.255", "198.51.100.1", "203.0.113.1", "224.0.0.1",
		"239.255.255.250", "240.0.0.1", "255.255.255.255",
		"::", "::1", "fe80::1", "fe80::1%eth0", "fc00::1", "fd00:ec2::254", "ff02::1", "ff05::2",
		"::ffff:127.0.0.1", "::ffff:169.254.169.254", "::ffff:10.0.0.1", "::127.0.0.1", "::ffff:0:7f00:1",
		"64:ff9b::7f00:1", "64:ff9b::a9fe:a9fe", "64:ff9b:1::1", "2002:7f00:1::1", "2002:a9fe:a9fe::1",
		"2002:a00:1::1", "2001:db8::1", "2001::1", "2001:2::1", "100::1", "3fff::1", "5f00::1",
	}
	for _, raw := range denied {
		if !blocked(netip.MustParseAddr(raw)) {
			t.Errorf("%s should be blocked", raw)
		}
	}
	if !blocked(netip.Addr{}) {
		t.Error("invalid address should be blocked")
	}
	allowed := []string{
		"1.1.1.1", "8.8.8.8", "162.159.135.232", "100.63.255.255", "100.128.0.1", "172.32.0.1", "11.0.0.1",
		"2606:4700::1111", "2a00:1450:4001::200e", "::ffff:8.8.8.8", "64:ff9b::808:808", "2002:808:808::1",
	}
	for _, raw := range allowed {
		if blocked(netip.MustParseAddr(raw)) {
			t.Errorf("%s should be allowed", raw)
		}
	}
}

func TestCheckURLRejectsUnsafeURLs(t *testing.T) {
	p := &Policy{}
	rejected := []string{
		"http://example.com", "ftp://example.com", "file:///etc/passwd", "gopher://example.com", "//example.com",
		"https://user:pass@example.com", "https://user@example.com",
		"https://2130706433/", "https://0x7f000001/", "https://0x7f.0.0.1/", "https://0177.0.0.1/", "https://127.1/",
		"https://127.0.0.1./", "https://8.8.8.8./", "https://017700000001/", "https://0x/", "https://foo.0x10/",
		"https://%31%32%37.0.0.1/", "https://127.0.0.1/", "https://[::1]/", "https://[::ffff:127.0.0.1]/",
		"https://[::ffff:7f00:1]/", "https://169.254.169.254/latest/meta-data/", "https://[fd00:ec2::254]/",
		"https://[fe80::1%25eth0]/", "https://10.0.0.1:8443/", "https://[64:ff9b::a9fe:a9fe]/",
		"https:///path", "https://", "mailto:a@example.com",
	}
	for _, raw := range rejected {
		if err := p.CheckURL(context.Background(), raw); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: got %v, want ErrBlocked", raw, err)
		}
	}
	accepted := []string{
		"https://example.com", "https://EXAMPLE.com/path?q=1", "https://8.8.8.8/", "https://gitea.example.com:3000/api/v1",
		"https://[2606:4700::1111]/", "https://ghe.example.com/api/v3",
	}
	for _, raw := range accepted {
		if err := p.CheckURL(context.Background(), raw); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestHostAllowlistIsStrict(t *testing.T) {
	p := &Policy{Hosts: []string{"discord.com"}}
	for _, raw := range []string{"https://discord.com.evil.test/", "https://evil.test/", "https://discord.com@evil.test/", "http://discord.com/", "https://162.159.135.232/"} {
		if err := p.CheckURL(context.Background(), raw); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: got %v, want ErrBlocked", raw, err)
		}
	}
	if err := p.CheckURL(context.Background(), "https://discord.com/api/webhooks/1/x"); err != nil {
		t.Fatal(err)
	}
}

func TestAdminAllowlist(t *testing.T) {
	if _, err := ParseAllowlist("10.0.0.0/8, 192.168.1.5\ngitea.internal fd00::/8\n\n"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"10.0.0.0/33", "0x7f.1", "127.1", "bad_host!", "fe80::1%eth0", "http://gitea.internal", "*.internal"} {
		if _, err := ParseAllowlist(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
	allow, _ := ParseAllowlist("10.0.0.0/8\ngitea.internal")
	p := &Policy{Allowlist: func(context.Context) Allowlist { return allow }}
	for _, raw := range []string{"http://gitea.internal", "https://gitea.internal:3000", "https://10.1.2.3", "http://10.1.2.3:3000", "https://[::ffff:10.1.2.3]/"} {
		if err := p.CheckURL(context.Background(), raw); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	for _, raw := range []string{"http://example.com", "https://192.168.1.1", "https://169.254.169.254", "https://127.0.0.1", "http://gitea.internal.evil.test"} {
		if err := p.CheckURL(context.Background(), raw); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: got %v, want ErrBlocked", raw, err)
		}
	}
}

func fakeDNS(records map[string][]string) func(context.Context, string) ([]netip.Addr, error) {
	return func(_ context.Context, host string) ([]netip.Addr, error) {
		var out []netip.Addr
		for _, raw := range records[host] {
			out = append(out, netip.MustParseAddr(raw))
		}
		if len(out) == 0 {
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
		return out, nil
	}
}

func TestDialChecksEveryResolvedAddress(t *testing.T) {
	p := &Policy{resolve: fakeDNS(map[string][]string{
		"private.test":  {"10.0.0.7"},
		"metadata.test": {"169.254.169.254"},
		"mixed.test":    {"8.8.8.8", "192.168.0.10"},
		"mapped.test":   {"::ffff:127.0.0.1"},
		"nat64.test":    {"64:ff9b::a9fe:a9fe"},
		"ula.test":      {"2606:4700::1111", "fd00:ec2::254"},
	})}
	client := p.Client(2 * time.Second)
	for _, host := range []string{"private.test", "metadata.test", "mixed.test", "mapped.test", "nat64.test", "ula.test"} {
		_, err := client.Get("https://" + host + "/")
		if !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: got %v, want ErrBlocked", host, err)
		}
	}

	srv, conns := listener(t, func(w http.ResponseWriter, r *http.Request) {})
	allow, _ := ParseAllowlist("127.0.0.1")
	local := &Policy{
		Allowlist: func(context.Context) Allowlist { return allow },
		resolve:   fakeDNS(map[string][]string{"rebind.test": {"127.0.0.1", "10.0.0.7"}}),
	}
	_, err := local.Client(2 * time.Second).Get("https://rebind.test:" + strconv.Itoa(srv.Listener.Addr().(*net.TCPAddr).Port) + "/")
	if !errors.Is(err, ErrBlocked) || conns.Load() != 0 {
		t.Fatalf("mixed answer with reachable first address: %v, %d connections", err, conns.Load())
	}
}

func listener(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var conns atomic.Int32
	srv := httptest.NewUnstartedServer(handler)
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			conns.Add(1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return srv, &conns
}

func TestRedirectToPrivateIsBlocked(t *testing.T) {
	target, hits := listener(t, func(w http.ResponseWriter, r *http.Request) {})
	targetPort := target.Listener.Addr().(*net.TCPAddr).Port
	var next string
	origin, _ := listener(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, next, http.StatusFound)
	})
	originPort := origin.Listener.Addr().(*net.TCPAddr).Port
	allow, _ := ParseAllowlist("origin.test")
	p := &Policy{
		Redirects: 5,
		Allowlist: func(context.Context) Allowlist { return allow },
		resolve:   fakeDNS(map[string][]string{"origin.test": {"127.0.0.1"}, "target.test": {"127.0.0.1"}}),
	}
	client := p.Client(2 * time.Second)
	for _, dest := range []string{
		"https://target.test:" + strconv.Itoa(targetPort) + "/",
		"http://target.test:" + strconv.Itoa(targetPort) + "/",
		"http://127.0.0.1:" + strconv.Itoa(targetPort) + "/",
		"http://169.254.169.254/latest/meta-data/",
		"http://user:pw@origin.test:" + strconv.Itoa(originPort) + "/",
	} {
		next = dest
		res, err := client.Get("http://origin.test:" + strconv.Itoa(originPort) + "/")
		if err == nil {
			res.Body.Close()
		}
		if !errors.Is(err, ErrBlocked) {
			t.Errorf("redirect to %s: got %v, want ErrBlocked", dest, err)
		}
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("blocked target received %d connections", n)
	}
}

func TestRedirectsCappedAndDisabled(t *testing.T) {
	var hits atomic.Int32
	var srv *httptest.Server
	srv, _ = listener(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, srv.URL+"/again", http.StatusFound)
	})
	allow, _ := ParseAllowlist("127.0.0.1")
	none := &Policy{Allowlist: func(context.Context) Allowlist { return allow }}
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	_, err := Do(none.Client(2*time.Second), req, "probe")
	var status *StatusError
	if !errors.As(err, &status) || status.Code != http.StatusFound || hits.Load() != 1 {
		t.Fatalf("redirect followed: %v after %d requests", err, hits.Load())
	}
	hits.Store(0)
	capped := &Policy{Redirects: 2, Allowlist: func(context.Context) Allowlist { return allow }}
	res, err := capped.Client(2 * time.Second).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound || hits.Load() != 3 {
		t.Fatalf("redirect cap not applied: %d after %d requests", res.StatusCode, hits.Load())
	}
}

func TestLoopbackRequiresAllowlistAndNoProxy(t *testing.T) {
	srv, _ := listener(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	if _, err := (&Policy{}).Client(2 * time.Second).Get(srv.URL); !errors.Is(err, ErrBlocked) {
		t.Fatalf("loopback without allowlist: got %v", err)
	}
	allow, _ := ParseAllowlist("127.0.0.0/8")
	p := &Policy{Allowlist: func(context.Context) Allowlist { return allow }}
	res, err := p.Client(2 * time.Second).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if p.transport.(guard).next.(*http.Transport).Proxy != nil {
		t.Fatal("policy transport must not use a proxy")
	}
}

func TestDoHidesRemoteBodies(t *testing.T) {
	srv, _ := listener(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"internal-detail-canary"}`))
	})
	allow, _ := ParseAllowlist("127.0.0.1")
	client := (&Policy{Allowlist: func(context.Context) Allowlist { return allow }}).Client(2 * time.Second)
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/token-in-path-canary", nil)
	_, err := Do(client, req, "forge api")
	if err == nil || strings.Contains(err.Error(), "canary") || err.Error() != "forge api: remote returned HTTP 401" {
		t.Fatalf("got %v", err)
	}
	req, _ = http.NewRequest(http.MethodGet, "https://127.0.0.1:1/token-in-path-canary", nil)
	_, err = Do((&Policy{}).Client(time.Second), req, "forge api")
	if !errors.Is(err, ErrBlocked) || strings.Contains(err.Error(), "canary") {
		t.Fatalf("got %v", err)
	}
	refused := (&Policy{Allowlist: func(context.Context) Allowlist { return allow }}).Client(time.Second)
	req, _ = http.NewRequest(http.MethodGet, "http://127.0.0.1:1/token-in-path-canary", nil)
	if _, err = Do(refused, req, "forge api"); err == nil || err.Error() != "forge api: request failed" {
		t.Fatalf("got %v", err)
	}
}
