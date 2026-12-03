package config

import (
	"net/netip"
	"reflect"
	"testing"
)

func TestTrustedProxies(t *testing.T) {
	t.Setenv("SHIPYARD_DATABASE_URL", "postgres://test")

	t.Setenv("SHIPYARD_TRUSTED_PROXIES", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.TrustedProxies) != 0 || cfg.ClientIPHeader != "X-Forwarded-For" {
		t.Fatalf("defaults: %v %q", cfg.TrustedProxies, cfg.ClientIPHeader)
	}

	t.Setenv("SHIPYARD_TRUSTED_PROXIES", " 10.244.0.0/24, 192.0.2.7 ,,2001:db8::1, 2001:db8:1::/48, 172.16.5.9/12 ")
	t.Setenv("SHIPYARD_CLIENT_IP_HEADER", " CF-Connecting-IP ")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("10.244.0.0/24"),
		netip.MustParsePrefix("192.0.2.7/32"),
		netip.MustParsePrefix("2001:db8::1/128"),
		netip.MustParsePrefix("2001:db8:1::/48"),
		netip.MustParsePrefix("172.16.0.0/12"),
	}
	if !reflect.DeepEqual(cfg.TrustedProxies, want) {
		t.Fatalf("got %v want %v", cfg.TrustedProxies, want)
	}
	if cfg.ClientIPHeader != "CF-Connecting-IP" {
		t.Fatalf("header %q", cfg.ClientIPHeader)
	}

	for _, bad := range []string{"10.0.0.0/33", "not-an-ip", "10.0.0.1, 300.1.1.1", "fe80::1%eth0", "*"} {
		t.Setenv("SHIPYARD_TRUSTED_PROXIES", bad)
		if _, err := Load(); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}
