package mask

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
)

func TestVariantsCoverEncodedForms(t *testing.T) {
	pat := "ghp_abcDEF123456/+xyz=="
	key := "-----BEGIN KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASC\n-----END KEY-----"
	masks := Variants([]string{pat, "", key})
	leaks := []string{
		"plain " + pat,
		"header: " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+pat)),
		"basic " + base64.StdEncoding.EncodeToString([]byte("u:"+pat)),
		"pad " + base64.StdEncoding.EncodeToString([]byte("ab:"+pat+"tail")),
		"urlsafe " + base64.URLEncoding.EncodeToString([]byte("x:"+pat)),
		"query ?token=" + url.QueryEscape(pat),
		"path /" + url.PathEscape(pat),
		"key line MIIEvQIBADANBgkqhkiG9w0BAQEFAASC",
	}
	for _, line := range leaks {
		masked := Line(line, masks)
		if !strings.Contains(masked, "***") || strings.Contains(masked, pat) || strings.Contains(masked, "MIIEvQIBADANBgkqhkiG9w0BAQEFAASC") {
			t.Errorf("not masked: %q -> %q", line, masked)
		}
	}
	if got := Line("nothing secret here", masks); got != "nothing secret here" {
		t.Errorf("empty secret must not mask everything: %q", got)
	}
}
