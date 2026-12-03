package egress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
)

var ErrBlocked = errors.New("destination blocked by outbound policy")

var (
	global6   = netip.MustParsePrefix("2000::/3")
	nat64     = netip.MustParsePrefix("64:ff9b::/96")
	sixToFour = netip.MustParsePrefix("2002::/16")
	reserved  = prefixes(
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		"2001::/23", "2001:db8::/32", "3fff::/20",
	)
)

func prefixes(cidrs ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(cidrs))
	for i, c := range cidrs {
		out[i] = netip.MustParsePrefix(c)
	}
	return out
}

func blocked(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	b := ip.As16()
	switch {
	case !ip.IsValid():
		return true
	case nat64.Contains(ip):
		return blocked(netip.AddrFrom4([4]byte(b[12:16])))
	case sixToFour.Contains(ip):
		return blocked(netip.AddrFrom4([4]byte(b[2:6])))
	case ip.Is6() && !global6.Contains(ip):
		return true
	}
	return slices.ContainsFunc(reserved, func(p netip.Prefix) bool { return p.Contains(ip) })
}

type Allowlist struct {
	prefixes []netip.Prefix
	hosts    []string
}

func ParseAllowlist(raw string) (Allowlist, error) {
	var a Allowlist
	for _, entry := range strings.FieldsFunc(strings.ToLower(raw), func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		if p, err := netip.ParsePrefix(entry); err == nil {
			a.prefixes = append(a.prefixes, p.Masked())
		} else if ip, err := netip.ParseAddr(entry); err == nil && ip.Zone() == "" {
			a.prefixes = append(a.prefixes, netip.PrefixFrom(ip, ip.BitLen()))
		} else if !numeric(entry) && strings.Trim(entry, "abcdefghijklmnopqrstuvwxyz0123456789-.") == "" {
			a.hosts = append(a.hosts, entry)
		} else {
			return Allowlist{}, fmt.Errorf("invalid entry %q: use a CIDR, an IP address or a hostname", entry)
		}
	}
	return a, nil
}

func (a Allowlist) covers(host string, ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	return slices.Contains(a.hosts, host) || slices.ContainsFunc(a.prefixes, func(p netip.Prefix) bool { return p.Contains(ip) })
}

func numeric(host string) bool {
	host = strings.TrimSuffix(host, ".")
	last := host[strings.LastIndexByte(host, '.')+1:]
	if hex, ok := strings.CutPrefix(last, "0x"); ok {
		return strings.Trim(hex, "0123456789abcdef") == ""
	}
	return last != "" && strings.Trim(last, "0123456789") == ""
}

var source atomic.Pointer[func(context.Context) string]

func SetAllowlistSource(fn func(context.Context) string) {
	source.Store(&fn)
}

func instanceAllowlist(ctx context.Context) Allowlist {
	fn := source.Load()
	if fn == nil {
		return Allowlist{}
	}
	a, err := ParseAllowlist((*fn)(ctx))
	if err != nil {
		return Allowlist{}
	}
	return a
}

var Forge = &Policy{Redirects: 5, Allowlist: instanceAllowlist}

type Policy struct {
	Hosts     []string
	Redirects int
	Allowlist func(context.Context) Allowlist
	resolve   func(ctx context.Context, host string) ([]netip.Addr, error)

	once      sync.Once
	transport http.RoundTripper
}

func (p *Policy) Client(timeout time.Duration) *http.Client {
	p.once.Do(func() {
		p.transport = guard{p, &http.Transport{
			DialContext:         p.dial,
			ForceAttemptHTTP2:   true,
			TLSHandshakeTimeout: 10 * time.Second,
			IdleConnTimeout:     90 * time.Second,
		}}
	})
	return &http.Client{Timeout: timeout, Transport: p.transport, CheckRedirect: p.checkRedirect}
}

func (p *Policy) checkRedirect(_ *http.Request, via []*http.Request) error {
	if len(via) > p.Redirects {
		return http.ErrUseLastResponse
	}
	return nil
}

func (p *Policy) allowlist(ctx context.Context) Allowlist {
	if p.Allowlist == nil {
		return Allowlist{}
	}
	return p.Allowlist(ctx)
}

func (p *Policy) CheckURL(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: invalid url", ErrBlocked)
	}
	return p.check(ctx, u)
}

func (p *Policy) check(ctx context.Context, u *url.URL) error {
	host := strings.ToLower(u.Hostname())
	ip, ipErr := netip.ParseAddr(host)
	allow := p.allowlist(ctx)
	switch {
	case u.User != nil:
		return fmt.Errorf("%w: credentials in url", ErrBlocked)
	case host == "" || u.Opaque != "":
		return fmt.Errorf("%w: missing host", ErrBlocked)
	case len(p.Hosts) > 0 && !slices.Contains(p.Hosts, host):
		return fmt.Errorf("%w: host %s is not allowed", ErrBlocked, host)
	case ipErr != nil && numeric(host):
		return fmt.Errorf("%w: non-canonical numeric host", ErrBlocked)
	case ipErr == nil && blocked(ip) && !allow.covers(host, ip):
		return fmt.Errorf("%w: %s is a private or reserved address", ErrBlocked, host)
	case u.Scheme == "https", u.Scheme == "http" && allow.covers(host, ip):
		return nil
	}
	return fmt.Errorf("%w: scheme must be https", ErrBlocked)
}

func (p *Policy) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip}, nil
	}
	if p.resolve != nil {
		return p.resolve(ctx, host)
	}
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

func (p *Policy) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	host = strings.ToLower(host)
	allow := p.allowlist(ctx)
	permit := func(ip netip.Addr) error {
		if blocked(ip) && !allow.covers(host, ip) {
			return fmt.Errorf("%w: %s resolves to a private or reserved address", ErrBlocked, host)
		}
		return nil
	}
	ips, err := p.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if err := permit(ip); err != nil {
			return nil, err
		}
	}
	d := net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return fmt.Errorf("%w: unparseable address", ErrBlocked)
		}
		return permit(ap.Addr())
	}}
	err = fmt.Errorf("no addresses for %s", host)
	for _, ip := range ips {
		var conn net.Conn
		if conn, err = d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port)); err == nil {
			return conn, nil
		}
	}
	return nil, err
}

type guard struct {
	p    *Policy
	next http.RoundTripper
}

func (g guard) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := g.p.check(req.Context(), req.URL); err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	return g.next.RoundTrip(req)
}

type StatusError struct {
	Label string
	Code  int
	Body  string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s: remote returned HTTP %d", e.Label, e.Code)
}

func Do(client *http.Client, req *http.Request, label string) ([]byte, error) {
	res, err := client.Do(req)
	if err != nil {
		var uerr *url.Error
		if errors.As(err, &uerr) {
			err = uerr.Err
		}
		slog.Warn("outbound request failed", "label", label, "host", req.URL.Host, "error", err)
		if errors.Is(err, ErrBlocked) {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		return nil, fmt.Errorf("%s: request failed", label)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		slog.Warn("outbound request rejected", "label", label, "host", req.URL.Host, "status", res.StatusCode, "body", string(body[:min(len(body), 512)]))
		return nil, &StatusError{Label: label, Code: res.StatusCode, Body: string(body)}
	}
	return body, nil
}
