package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/runners"
)

func TestRunnerManagement(t *testing.T) {
	w := newSecretsWorld(t)
	owner := w.session(w.owner)
	beat := func(body string) (string, string) {
		t.Helper()
		rec := w.call(w.runnerA, "POST", "/api/v1/runner/heartbeat", body)
		var raw map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &raw)
		if rec.Code != http.StatusOK {
			t.Fatalf("heartbeat: %d %s", rec.Code, rec.Body.String())
		}
		return raw["server_version"], raw["action"]
	}
	runner := func() runners.Runner {
		t.Helper()
		var out struct{ Runners []runners.Runner }
		w.noErr(json.Unmarshal(w.call(owner, "GET", "/api/v1/runners", "").Body.Bytes(), &out))
		for _, r := range out.Runners {
			if r.Name == "runner-a"+w.id {
				return r
			}
		}
		t.Fatal("runner-a not listed")
		return runners.Runner{}
	}
	act := func(cred, action string) int {
		t.Helper()
		return w.call(cred, "POST", "/api/v1/runners/"+runner().ID+"/actions", `{"action":"`+action+`"}`).Code
	}

	if v, a := beat(`{"labels":["linux"],"version":"v1","platform":"linux-amd64"}`); v != "dev" || a != "" {
		t.Fatalf("heartbeat reply server_version=%q action=%q", v, a)
	}
	if r := runner(); r.Version != "v1" || r.Platform != "linux-amd64" {
		t.Fatalf("listed version=%q platform=%q", r.Version, r.Platform)
	}
	if rec := w.call(w.runnerA, "POST", "/api/v1/runner/heartbeat", `{"version":"v1","platform":"../../etc"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown platform accepted: %d", rec.Code)
	}

	for _, u := range []string{w.session(w.dev), w.session(w.maint), w.session(w.victim)} {
		if code := act(u, "update"); code == http.StatusOK {
			t.Fatal("a user without org.update managed the runner")
		}
	}
	if code := act(owner, "explode"); code != http.StatusBadRequest {
		t.Fatalf("unknown action: %d", code)
	}

	if code := act(owner, "restart"); code != http.StatusOK {
		t.Fatalf("restart: %d", code)
	}
	if _, a := beat(`{"labels":["linux"]}`); a != "" {
		t.Fatalf("runner without version support was sent %q", a)
	}
	if _, a := beat(`{"labels":["linux"],"version":"v1","platform":"linux-amd64"}`); a != "restart" {
		t.Fatalf("restart not delivered: %q", a)
	}
	if code := act(owner, "update"); code != http.StatusOK {
		t.Fatalf("update: %d", code)
	}
	if r := runner(); r.RequestedAction != "update" {
		t.Fatalf("requested action not listed: %q", r.RequestedAction)
	}
	if _, a := beat(`{"version":"v1","platform":"linux-amd64"}`); a != "update" {
		t.Fatalf("update not delivered: %q", a)
	}
	if _, a := beat(`{"version":"v1","platform":"linux-amd64"}`); a != "" {
		t.Fatalf("action delivered twice: %q", a)
	}
	if n := w.auditCount("runner.update", w.owner.ID); n != 1 {
		t.Fatalf("runner.update audit rows = %d", n)
	}

	if code := act(owner, "drain"); code != http.StatusOK {
		t.Fatalf("drain: %d", code)
	}
	w.manualRun(w.session(w.maint), "refs/heads/main")
	if job := w.lease(w.runnerA); job != nil {
		t.Fatalf("drained runner leased %s", job.Name)
	}
	if code := act(owner, "resume"); code != http.StatusOK {
		t.Fatalf("resume: %d", code)
	}
	job := w.lease(w.runnerA)
	if job == nil {
		t.Fatal("resumed runner leased nothing")
	}
	if r := runner(); r.CurrentJob == nil || r.CurrentJob.ID != job.ID || r.CurrentJob.Name != job.Name || r.Drained {
		t.Fatalf("current job %+v, drained %v", r.CurrentJob, r.Drained)
	}
}

func TestRunnerBinaryDownload(t *testing.T) {
	w := newSecretsWorld(t)
	dir := t.TempDir()
	w.noErr(os.WriteFile(filepath.Join(dir, "shipyard-runner-linux-amd64"), []byte("runner-bytes"), 0o755))
	w.noErr(os.WriteFile(filepath.Join(dir, "secret"), []byte("nope"), 0o600))
	w.s.opts.RunnerBinaryDir = dir

	rec := w.call(w.runnerA, "GET", "/api/v1/runner/binary?platform=linux-amd64", "")
	sum := sha256.Sum256([]byte("runner-bytes"))
	if rec.Code != http.StatusOK || rec.Body.String() != "runner-bytes" || rec.Header().Get("X-Checksum-Sha256") != hex.EncodeToString(sum[:]) || rec.Header().Get("X-Shipyard-Version") == "" {
		t.Fatalf("download: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	for name, c := range map[string]struct{ cred, platform string }{
		"traversal":     {w.runnerA, "../secret"},
		"unknown":       {w.runnerA, "plan9-386"},
		"missing build": {w.runnerA, "darwin-arm64"},
		"user session":  {w.session(w.owner), "linux-amd64"},
		"anonymous":     {"", "linux-amd64"},
	} {
		rec := w.call(c.cred, "GET", "/api/v1/runner/binary?platform="+c.platform, "")
		if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), "nope") {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

func TestRunnerCurrentJobFollowsTokenScope(t *testing.T) {
	w := newSecretsWorld(t)
	w.manualRun(w.session(w.maint), "refs/heads/main")
	if w.lease(w.runnerA) == nil {
		t.Fatal("no job leased")
	}
	var siblingID string
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT id::text FROM projects WHERE organization_id = $1 AND slug = 'sibling'`, w.org.ID).Scan(&siblingID))
	current := func(cred string) *runners.RunnerJob {
		t.Helper()
		var out struct{ Runners []runners.Runner }
		rec := w.call(cred, "GET", "/api/v1/runners", "")
		w.noErr(json.Unmarshal(rec.Body.Bytes(), &out))
		for _, r := range out.Runners {
			if r.Name == "runner-a"+w.id {
				return r.CurrentJob
			}
		}
		t.Fatalf("runner-a not listed: %s", rec.Body.String())
		return nil
	}
	if current(w.token(w.owner, []string{"runners:read", "pipelines:read"}, []string{w.org.ID}, []string{w.project.ID}, nil)) == nil {
		t.Fatal("token scoped to the job's project cannot see the job")
	}
	if job := current(w.token(w.owner, []string{"runners:read", "pipelines:read"}, []string{w.org.ID}, []string{siblingID}, nil)); job != nil {
		t.Fatalf("token scoped to another project sees %+v", job)
	}
	if job := current(w.token(w.owner, []string{"runners:read"}, []string{w.org.ID}, nil, nil)); job != nil {
		t.Fatalf("token without pipelines:read sees %+v", job)
	}
	if code := w.call(w.token(w.owner, []string{"runners:read"}, []string{w.org.ID}, nil, nil), "POST", "/api/v1/runners/x/actions", `{"action":"drain"}`).Code; code != http.StatusForbidden {
		t.Fatalf("runners:read token managed a runner: %d", code)
	}
}
