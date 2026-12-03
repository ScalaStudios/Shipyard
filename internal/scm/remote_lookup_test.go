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
