package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestCheckoutIgnoresHostCredentialHelper(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell credential helper")
	}
	var passwords []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/acme/app.git/info/refs" {
			return
		}
		if _, password, ok := r.BasicAuth(); ok {
			passwords = append(passwords, password)
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHIPYARD_WORKDIR", t.TempDir())
	helper := "[credential]\n\thelper = \"!f() { echo username=x-access-token; echo password=expired; }; f\"\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(helper), 0o600); err != nil {
		t.Fatal(err)
	}
	var job leaseJobResp
	if err := json.Unmarshal([]byte(`{"id":"job","repo":{"clone_url":"`+srv.URL+`/acme/app.git","username":"x-access-token","token":"leased"}}`), &job); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(askpassPath(job.ID), []byte(askpassScript), 0o700); err != nil {
		t.Fatal(err)
	}
	_, _ = execCheckout(context.Background(), srv.Client(), srv.URL, "", job, t.TempDir(), step{ID: "checkout"}, nil)
	if !slices.Equal(passwords, []string{"leased"}) {
		t.Fatalf("checkout sent %q, want only the leased token", passwords)
	}
}
