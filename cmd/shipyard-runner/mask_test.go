package main

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
)

func TestMaskVariantsCoverEncodedForms(t *testing.T) {
	pat := "ghp_abcDEF123456/+xyz=="
	masks := maskVariants([]string{pat})
	leaks := []string{
		"plain " + pat,
		"header: " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+pat)),
		"basic " + base64.StdEncoding.EncodeToString([]byte("u:"+pat)),
		"pad " + base64.StdEncoding.EncodeToString([]byte("ab:"+pat+"tail")),
		"urlsafe " + base64.URLEncoding.EncodeToString([]byte("x:"+pat)),
		"query ?token=" + url.QueryEscape(pat),
	}
	for _, line := range leaks {
		masked := maskSecrets(line, masks)
		if !strings.Contains(masked, "***") || strings.Contains(masked, pat) {
			t.Errorf("not masked: %q -> %q", line, masked)
		}
	}
}

func TestFetchDepth(t *testing.T) {
	cases := map[string]struct {
		with map[string]any
		want int
	}{
		"default":  {nil, 1},
		"full":     {map[string]any{"fetch-depth": float64(0)}, 0},
		"fifty":    {map[string]any{"fetch-depth": float64(50)}, 50},
		"string":   {map[string]any{"fetch-depth": "0"}, 0},
		"negative": {map[string]any{"fetch-depth": float64(-3)}, 0},
	}
	for name, c := range cases {
		if got := fetchDepth(c.with); got != c.want {
			t.Errorf("%s: got %d want %d", name, got, c.want)
		}
	}
}
