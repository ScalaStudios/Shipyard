package scm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetRemoteRepoReadsForgeMetadata(t *testing.T) {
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
