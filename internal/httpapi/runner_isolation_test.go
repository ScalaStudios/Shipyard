package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
)

func TestRunnerTokenLeasesOneJobAtATime(t *testing.T) {
	w := newSecretsWorld(t)
	w.manualRun(w.session(w.maint), "refs/heads/main")
	first := w.lease(w.runnerA)
	if first == nil {
		t.Fatal("no job leased")
	}
	if second := w.lease(w.runnerA); second != nil {
		t.Fatalf("runner token leased %s while it still holds %s", second.Name, first.Name)
	}
	must(w.s.runners.CompleteJob(w.ctx, first.ID, first.LeaseID, "succeeded", ""))
	if next := w.lease(w.runnerA); next == nil {
		t.Fatal("runner could not lease after completing its job")
	}
}

func TestForkPullRequestCannotReachProtectedJobs(t *testing.T) {
	w := newSecretsWorld(t)
	w.protect(w.session(w.owner), "main")
	w.pullRequest(999, "mallory/app")
	if job := w.lease(w.runnerA); job != nil {
		t.Fatalf("trusted runner leased fork pull request job %s", job.Name)
	}
	fork := w.lease(w.forkRunner)
	if fork == nil || fork.Run.Event != "pull_request" || len(fork.Secrets) != 0 {
		t.Fatalf("expected a secretless fork job on the untrusted runner, got %+v", fork)
	}
	maint := w.manualRun(w.session(w.maint), "refs/heads/main")
	if job := w.lease(w.forkRunner); job != nil {
		t.Fatalf("runner token leased %s while its fork job still runs", job.Name)
	}
	must(w.s.runners.CompleteJob(w.ctx, fork.ID, fork.LeaseID, "succeeded", ""))
	for job := w.lease(w.forkRunner); job != nil; job = w.lease(w.forkRunner) {
		if job.RunID == maint {
			t.Fatalf("untrusted runner leased trusted job %s with secrets %v", job.Name, job.Secrets)
		}
		must(w.s.runners.CompleteJob(w.ctx, job.ID, job.LeaseID, "succeeded", ""))
	}
	w.drain(maint).got(t, "prod", prodKeys)
}

func TestForkPullRequestLeaseCarriesNoCloneToken(t *testing.T) {
	w := newSecretsWorld(t)
	w.pullRequest(999, "mallory/app")
	fork := w.lease(w.forkRunner)
	if fork == nil || fork.Repo == nil || fork.Repo.CloneURL == "" {
		t.Fatalf("fork job has no repository to clone: %+v", fork)
	}
	if fork.Repo.Token != "" {
		t.Fatalf("fork pull request job received clone token %q", fork.Repo.Token)
	}
	w.push("refs/heads/main")
	trusted := w.lease(w.runnerA)
	if trusted == nil || trusted.Repo == nil || trusted.Repo.Token != "scm-token" {
		t.Fatalf("trusted push job lost its clone token: %+v", trusted)
	}
}

func TestInstanceRunnerStaysWithTheFirstOrganization(t *testing.T) {
	w := newSecretsWorld(t)
	label := "pool-" + w.id
	register := func(orgID, name string) string {
		t.Helper()
		reg, _, err := w.s.runners.CreateRegistrationToken(w.ctx, orgID, w.owner.ID, time.Hour, false)
		w.noErr(err)
		_, token, err := w.s.runners.Register(w.ctx, reg, name+w.id, []string{label}, nil, false)
		w.noErr(err)
		return token
	}
	tenantRun := func(name string) string {
		t.Helper()
		user := must(w.s.identity.CreateUser(w.ctx, name+w.id, name+w.id+"@example.test", "", "correct-horse-battery"))
		org := must(w.s.orgs.CreateOrganization(w.ctx, user.ID, name+w.id, name, ""))
		project := must(w.s.orgs.CreateProject(w.ctx, user.ID, org.ID, "tool", "Tool", ""))
		base := "/api/v1/orgs/" + org.ID + "/projects/" + project.ID
		body, _ := json.Marshal(map[string]string{"slug": "ci", "yaml": "jobs:\n  build:\n    runner: {labels: [" + label + "]}\n    steps: [{run: \"true\"}]\n"})
		rec := w.call(w.session(user), "POST", base+"/pipelines", string(body))
		var def struct{ Pipeline struct{ ID string } }
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &def) != nil {
			t.Fatalf("save %s pipeline: %d %s", name, rec.Code, rec.Body.String())
		}
		if rec := w.call(w.session(user), "POST", base+"/pipelines/"+def.Pipeline.ID+"/runs", `{"git_ref":"refs/heads/main","git_sha":"`+strings.Repeat("c", 40)+`"}`); rec.Code != http.StatusCreated {
			t.Fatalf("start %s run: %d %s", name, rec.Code, rec.Body.String())
		}
		return org.ID
	}
	shared := register("", "shared")
	tenantRun("attacker")
	first := w.lease(shared)
	if first == nil {
		t.Fatal("instance runner leased nothing")
	}
	must(w.s.runners.CompleteJob(w.ctx, first.ID, first.LeaseID, "succeeded", ""))
	victim := tenantRun("victim")
	if job := w.lease(shared); job != nil {
		t.Fatalf("instance runner that ran %s code leased %s job %s", first.Run.OrgSlug, job.Run.OrgSlug, job.Name)
	}
	if job := w.lease(register(victim, "own")); job == nil {
		t.Fatal("organization runner could not lease its own job")
	}
}

func TestRunnerRegistrationTokenTTLIsCapped(t *testing.T) {
	w := newSecretsWorld(t)
	for _, c := range []struct {
		path, ttl string
		want      int
	}{
		{"/api/v1/runners/registration-tokens", "720h", http.StatusBadRequest},
		{"/api/v1/runners/registration-tokens", "-1h", http.StatusBadRequest},
		{"/api/v1/runners/registration-tokens", "24h", http.StatusCreated},
		{"/api/v1/runners/install-token", "8760h", http.StatusBadRequest},
		{"/api/v1/runners/install-token", "2h", http.StatusCreated},
	} {
		rec := w.call(w.session(w.owner), "POST", c.path, `{"organization_id":"`+w.org.ID+`","ttl":"`+c.ttl+`"}`)
		if rec.Code != c.want {
			t.Errorf("%s ttl %s: got %d %s, want %d", c.path, c.ttl, rec.Code, rec.Body.String(), c.want)
		}
	}
	var longest time.Duration
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT COALESCE(max(expires_at - created_at), '0') FROM runner_registration_tokens WHERE organization_id = $1`, w.org.ID).Scan(&longest))
	if longest > 24*time.Hour+time.Minute {
		t.Errorf("a registration token lives %s", longest)
	}
}

func TestRunnerRegistrationCannotTakeOverAName(t *testing.T) {
	w := newSecretsWorld(t)
	name := "build-" + w.id
	register := func(replace bool) (int, string) {
		t.Helper()
		reg, _, err := w.s.runners.CreateRegistrationToken(w.ctx, w.org.ID, w.owner.ID, time.Hour, false)
		w.noErr(err)
		body, _ := json.Marshal(map[string]any{"token": reg, "name": name, "replace": replace})
		rec := w.call("", "POST", "/api/v1/runner/register", string(body))
		var out struct {
			RunnerToken string `json:"runner_token"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out.RunnerToken
	}
	code, original := register(false)
	if code != http.StatusCreated || original == "" {
		t.Fatalf("first registration: %d", code)
	}
	if code, _ := register(false); code != http.StatusConflict {
		t.Errorf("registering a taken name: got %d, want 409", code)
	}
	if code, _ := register(true); code != http.StatusConflict {
		t.Errorf("replacing an online runner: got %d, want 409", code)
	}
	if _, err := w.s.runners.RunnerFromToken(w.ctx, original); err != nil {
		t.Fatalf("original runner lost its token: %v", err)
	}
	must(w.s.pool.Exec(w.ctx, `UPDATE runners SET last_heartbeat_at = now() - interval '10 minutes' WHERE name = $1`, name))
	code, replaced := register(true)
	if code != http.StatusCreated || replaced == "" {
		t.Fatalf("replacing an offline runner: %d", code)
	}
	if _, err := w.s.runners.RunnerFromToken(w.ctx, original); err != identity.ErrUnauthorized {
		t.Errorf("replaced runner token still works: %v", err)
	}
}
