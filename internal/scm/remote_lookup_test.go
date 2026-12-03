package scm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/egress"
)

func TestGetRemoteRepoReadsForgeMetadata(t *testing.T) {
	egress.SetAllowlistSource(func(context.Context) string { return "127.0.0.1" })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/scalastudios/obsidian" || r.Header.Get("Authorization") != "Bearer tok" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"name":"Obsidian","full_name":"ScalaStudios/Obsidian","private":true,"default_branch":"main","owner":{"login":"ScalaStudios"}}`))
	}))
	defer srv.Close()
	cred := ForgeCredential{Provider: "forgejo", BaseURL: srv.URL, AccessToken: "tok"}
	repo, err := (&Service{}).GetRemoteRepo(context.Background(), cred, "scalastudios", "obsidian")
	if err != nil {
		t.Fatal(err)
	}
	if repo.Owner != "ScalaStudios" || repo.Name != "Obsidian" || !repo.Private || repo.DefaultBranch != "main" {
		t.Fatalf("unexpected repo %+v", repo)
	}
	if _, err := (&Service{}).GetRemoteRepo(context.Background(), cred, "scalastudios", "missing"); err == nil {
		t.Fatal("expected error for inaccessible repo")
	}
}

func TestForgeAPIBaseGitHub(t *testing.T) {
	cases := map[string]string{
		"":                                       "https://api.github.com",
		"https://github.com":                     "https://api.github.com",
		"https://api.github.com":                 "https://api.github.com",
		"https://api.github.com/":                "https://api.github.com",
		"https://api.github.com/api/v3/user/org": "https://api.github.com",
		"https://github.com/SPNFamily":           "https://api.github.com",
		"https://ghe.example.com/api/v3/user":    "https://ghe.example.com/api/v3",
		"https://ghe.example.com":                "https://ghe.example.com/api/v3",
		"https://ghe.example.com/api/v3":         "https://ghe.example.com/api/v3",
	}
	for in, want := range cases {
		if got := forgeAPIBase(ForgeCredential{Provider: "github", BaseURL: in}); got != want {
			t.Errorf("forgeAPIBase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRefPointsToAsksTheForge(t *testing.T) {
	egress.SetAllowlistSource(func(context.Context) string { return "127.0.0.1" })
	commit, tagObject := strings.Repeat("c", 40), strings.Repeat("a", 40)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer tok":
			http.NotFound(w, r)
		case r.URL.Path == "/api/v3/repos/acme/app/git/matching-refs/heads/release/1":
			_, _ = w.Write([]byte(`[{"ref":"refs/heads/release/1-old","object":{"sha":"` + strings.Repeat("9", 40) + `","type":"commit"}},{"ref":"refs/heads/release/1","object":{"sha":"` + commit + `","type":"commit"}}]`))
		case r.URL.Path == "/api/v3/repos/acme/app/git/matching-refs/tags/v1":
			_, _ = w.Write([]byte(`[{"ref":"refs/tags/v1","object":{"sha":"` + tagObject + `","type":"tag"}}]`))
		case r.URL.Path == "/api/v3/repos/acme/app/git/tags/"+tagObject:
			_, _ = w.Write([]byte(`{"object":{"sha":"` + commit + `","type":"commit"}}`))
		case r.URL.EscapedPath() == "/api/v4/projects/acme%2Fapp/repository/branches/main":
			_, _ = w.Write([]byte(`{"commit":{"id":"` + commit + `"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	github := Connection{Provider: "github", BaseURL: srv.URL, RepoOwner: "acme", RepoName: "app", AccessToken: "tok"}
	gitlab := Connection{Provider: "gitlab", BaseURL: srv.URL, RepoOwner: "acme", RepoName: "app", AccessToken: "tok"}
	for _, c := range []struct {
		conn     Connection
		ref, sha string
		want     bool
	}{
		{github, "refs/heads/release/1", commit, true},
		{github, "refs/heads/release/1", strings.Repeat("9", 40), false},
		{github, "refs/tags/v1", tagObject, true},
		{github, "refs/tags/v1", commit, true},
		{github, "refs/tags/v1", strings.Repeat("9", 40), false},
		{github, "refs/heads/missing", commit, false},
		{github, "refs/heads/../tags/v1", tagObject, false},
		{gitlab, "refs/heads/main", commit, true},
		{gitlab, "refs/heads/main", tagObject, false},
		{Connection{Provider: "github", BaseURL: srv.URL, RepoOwner: "acme", RepoName: "app"}, "refs/heads/release/1", commit, false},
	} {
		if got, _ := RefPointsTo(context.Background(), c.conn, c.ref, c.sha); got != c.want {
			t.Errorf("%s %s %s: got %v, want %v", c.conn.Provider, c.ref, c.sha[:4], got, c.want)
		}
	}
}
