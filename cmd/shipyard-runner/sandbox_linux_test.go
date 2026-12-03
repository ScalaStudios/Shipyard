package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestStepCannotReadTheRunnerProcess(t *testing.T) {
	if err := hardenProcess(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", `cat /proc/$PPID/environ >/dev/null 2>&1 && echo leak:environ; readlink /proc/$PPID/fd/2 >/dev/null 2>&1 && echo leak:fd; (ls /proc/$$/fd)`)
	cmd.Env = stepEnv(leaseJobResp{ID: "job"}, t.TempDir())
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Fields(string(out)) {
		if strings.HasPrefix(line, "leak:") || (line != "0" && line != "1" && line != "2") {
			t.Errorf("step reached the runner process: %s", line)
		}
	}
}

func TestStepUserCannotReadTheRunnerToken(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("switching to the step user needs root")
	}
	dir, err := os.MkdirTemp("", "runner-state")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tokenFile := filepath.Join(dir, "runner.token")
	if err := os.WriteFile(tokenFile, []byte("sy_runner_secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHIPYARD_WORKDIR", filepath.Join(dir, "work"))
	t.Setenv("SHIPYARD_STEP_USER", "nobody")
	ws := filepath.Join(workRoot(), "job")
	if err := os.MkdirAll(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := shareWithStepUser(ws); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var logs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Line string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		logs = append(logs, body.Line)
		mu.Unlock()
	}))
	defer srv.Close()
	st := step{ID: "s", Run: "id -u; touch made-by-step; cat " + tokenFile + "; cat /proc/$PPID/environ; kill -0 $PPID && echo signalled"}
	if _, err := execStep(context.Background(), srv.Client(), srv.URL, "tok", leaseJobResp{ID: "job"}, ws, st, nil); err == nil {
		t.Error("step that failed to read the token exited 0")
	}
	out := strings.Join(logs, "\n")
	if strings.Contains(out, "sy_runner_secret") || strings.Contains(out, "signalled") || !strings.Contains(out, "65534") {
		t.Fatalf("step user was not isolated from the runner:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(ws, "made-by-step")); err != nil {
		t.Fatalf("step user could not write its workspace: %v\n%s", err, out)
	}
}
