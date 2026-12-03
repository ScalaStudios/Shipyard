package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/oidc"
)

func TestForgeCredentialName(t *testing.T) {
	valid := regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

	cases := []struct {
		provider string
		username string
		email    string
		want     string
	}{
		{"forgejo", "Luna", "", "forgejo-luna"},
		{"github", "ohemilyy", "", "github-ohemilyy"},
		{"forgejo", "some.user_name", "", "forgejo-some-user-name"},
		{"github", "", "dev@example.com", "github-dev"},
		{"forgejo", "", "", "forgejo-user"},
		{"github", "--weird--", "", "github-weird"},
	}
	for _, tc := range cases {
		got := forgeCredentialName(tc.provider, tc.username, tc.email)
		if got != tc.want {
			t.Errorf("forgeCredentialName(%q,%q,%q) = %q, want %q", tc.provider, tc.username, tc.email, got, tc.want)
		}
		if !valid.MatchString(got) {
			t.Errorf("name %q violates forge_credentials_name_format", got)
		}
	}

	long := forgeCredentialName("forgejo", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "")
	if !valid.MatchString(long) {
		t.Errorf("long name %q violates forge_credentials_name_format", long)
	}
}

func TestForgeOAuthStartIsPostOnlyAndSessionBound(t *testing.T) {
	w := newAuthzWorld(t)
	forge := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/login/oauth/access_token") {
			_, _ = rw.Write([]byte(`{"access_token":"victim-forge-token"}`))
			return
		}
		_, _ = rw.Write([]byte(`{"login":"victim","email":"victim@forge.test"}`))
	}))
	defer forge.Close()
	w.s.forgeOAuth.SetProviders([]oidc.ProviderConfig{{Name: "gitea", Kind: oidc.KindGitea, Issuer: forge.URL, ClientID: "c", ClientSecret: "s", RedirectURL: "http://shipyard.test/cb"}})
	startPath := "/api/v1/orgs/" + w.orgB.ID + "/forge/oauth/gitea/start"
	session := w.session(w.victim)

	if rec := w.call(session, "GET", startPath, ""); rec.Code == http.StatusFound || rec.Code == http.StatusOK {
		t.Fatalf("GET start is still served: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	start := func() string {
		rec := w.call(session, "POST", startPath, "")
		var out struct {
			AuthorizeURL string `json:"authorize_url"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("POST start: %d %s", rec.Code, rec.Body.String())
		}
		return must(url.Parse(out.AuthorizeURL)).Query().Get("state")
	}
	callback := func(cred, state string) string {
		return w.call(cred, "GET", "/api/v1/forge/oauth/gitea/callback?code=x&state="+url.QueryEscape(state), "").Header().Get("Location")
	}
	stored := func() int {
		var n int
		w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FROM forge_credentials WHERE organization_id = $1 AND kind = 'oauth_user'`, w.orgB.ID).Scan(&n))
		return n
	}

	if loc := callback(w.session(w.victim), start()); !strings.Contains(loc, "error=") || stored() != 0 {
		t.Fatalf("callback in another session of the same user stored a credential: %s", loc)
	}
	if loc := callback(session, start()); !strings.Contains(loc, "credential_id=") || stored() != 1 {
		t.Fatalf("callback in the starting session: %s", loc)
	}
}
