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
