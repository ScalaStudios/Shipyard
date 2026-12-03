package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUploadArtifactTarsDirectory(t *testing.T) {
	var gotName string
	var files []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/artifacts") {
			return
		}
		gotName = r.URL.Query().Get("name")
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Error(err)
				return
			}
			files = append(files, h.Name)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	ws := t.TempDir()
	results := filepath.Join(ws, "out", "results")
	if err := os.MkdirAll(filepath.Join(results, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"summary.json", "nested/case.log"} {
		if err := os.WriteFile(filepath.Join(results, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	upload := func(path string) int {
		st := step{ID: "s", With: map[string]any{"name": "results", "path": path}}
		code, _ := execUploadArtifact(context.Background(), srv.Client(), srv.URL, "tok", "job", ws, st, nil)
		return code
	}

	if code := upload("out/results"); code != 0 {
		t.Fatalf("upload exit %d", code)
	}
	if gotName != "results.tar.gz" || strings.Join(files, ",") != "nested/,nested/case.log,summary.json" {
		t.Fatalf("got name %q files %v", gotName, files)
	}
	if code := upload("../outside"); code == 0 {
		t.Fatal("path escaping the workspace was accepted")
	}
}

func TestUploadArtifactStaysInsideTheWorkspace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra privileges")
	}
	uploaded := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/artifacts") {
			uploaded++
			w.WriteHeader(http.StatusCreated)
		}
	}))
	defer srv.Close()
	state := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "runner.token"), []byte("sy_runner_secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	for link, target := range map[string]string{"token": filepath.Join(state, "runner.token"), "state": state} {
		if err := os.Symlink(target, filepath.Join(ws, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"token", "state", "state/runner.token"} {
		st := step{ID: "s", With: map[string]any{"name": "loot", "path": path}}
		if code, _ := execUploadArtifact(context.Background(), srv.Client(), srv.URL, "tok", "job", ws, st, nil); code == 0 {
			t.Errorf("uploaded %q, which resolves outside the workspace", path)
		}
	}
	if uploaded != 0 {
		t.Errorf("server received %d uploads", uploaded)
	}
}
