package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallVerifiesTheDownloadedRunner(t *testing.T) {
	dir := t.TempDir()
	build := filepath.Join(dir, "built")
	cmd := exec.Command("go", "build", "-ldflags", "-X git.lunarlabs.dev/Shipyard/shipyard/internal/version.Version=v2", "-o", build, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build runner: %v\n%s", err, out)
	}
	body, err := os.ReadFile(build)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	checksum, served := hex.EncodeToString(sum[:]), "v2"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || r.URL.Query().Get("platform") != platform() {
			http.Error(w, "denied", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Checksum-Sha256", checksum)
		w.Header().Set("X-Shipyard-Version", served)
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	target := filepath.Join(dir, "shipyard-runner")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	unchanged := func() {
		t.Helper()
		if b, _ := os.ReadFile(target); string(b) != "old" {
			t.Fatal("runner replaced by a download that failed verification")
		}
	}
	u := &updater{serverURL: srv.URL, token: "tok"}

	checksum = strings.Repeat("0", 64)
	if _, err := u.install(target); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("bad checksum accepted: %v", err)
	}
	unchanged()

	checksum, served = hex.EncodeToString(sum[:]), "v3"
	if _, err := u.install(target); err == nil || !strings.Contains(err.Error(), "reports") {
		t.Fatalf("version mismatch accepted: %v", err)
	}
	unchanged()

	served = "v2"
	if got, err := u.install(target); err != nil || got != "v2" {
		t.Fatalf("install = %q, %v", got, err)
	}
	if out, err := exec.Command(target, "-version").Output(); err != nil || strings.TrimSpace(string(out)) != "v2" {
		t.Fatalf("installed runner reports %q, %v", out, err)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, ".shipyard-runner-update-*")); len(leftovers) != 0 {
		t.Fatalf("temporary files left behind: %v", leftovers)
	}
}

func TestUpdatesNeedHTTPSOrLoopback(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://shipyard.example":    true,
		"http://127.0.0.1:8080":       true,
		"http://localhost:8080":       true,
		"http://[::1]:8080":           true,
		"http://shipyard.example":     false,
		"http://shipyard-server:8080": false,
	} {
		if err := secureServer(raw); (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestRestartKeepsTheTokenOutOfTheEnvironment(t *testing.T) {
	u := &updater{token: "tok", tokenFile: filepath.Join(t.TempDir(), "missing")}
	if err := u.restart(); err == nil || !strings.Contains(err.Error(), "token") {
		t.Fatalf("restart without a token source: %v", err)
	}
}
