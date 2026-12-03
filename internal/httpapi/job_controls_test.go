package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/pipeline"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/runners"
)

const deployPipeline = `
jobs:
  build:
    steps: [{run: "true"}]
  deploy:
    needs: [build]
    branches: [main]
    events: [push]
    secrets: [DEPLOY_KEY]
    concurrency: production
    environment: production
    timeout_minutes: 5
    steps: [{run: "true"}]
`

func TestJobFiltersSecretsAndConcurrency(t *testing.T) {
	ctx := context.Background()
	s, id := newDBTestServer(t)
	h := s.Handler()

	user, err := s.identity.CreateUser(ctx, "u"+id, id+"@example.test", "", "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	org, err := s.orgs.CreateOrganization(ctx, user.ID, "org"+id, "Org", "")
	if err != nil {
		t.Fatal(err)
	}
	project, err := s.orgs.CreateProject(ctx, user.ID, org.ID, "bot", "Bot", "")
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"DEPLOY_KEY": "ssh-key", "OTHER": "other"} {
		if _, err := s.secrets.Put(ctx, org.ID, project.ID, "", user.ID, name, value); err != nil {
			t.Fatal(err)
		}
	}
	var envID string
	if err := s.pool.QueryRow(ctx, `INSERT INTO environments (project_id, slug, name) VALUES ($1,'production','Production') RETURNING id`, project.ID).Scan(&envID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.secrets.Put(ctx, org.ID, project.ID, envID, user.ID, "DEPLOY_KEY", "prod-ssh-key"); err != nil {
		t.Fatal(err)
	}
	def, err := s.pipelines.UpsertDefinition(ctx, project.ID, user.ID, "ci", deployPipeline)
	if err != nil {
		t.Fatal(err)
	}
	regToken, _, err := s.runners.CreateRegistrationToken(ctx, org.ID, user.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	_, runnerToken, err := s.runners.Register(ctx, regToken, "r"+id, []string{"linux"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	lease := func() *runners.LeaseJob {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/runner/jobs/lease", strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+runnerToken)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusNoContent {
			return nil
		}
		var out struct{ Job runners.LeaseJob }
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("lease: %d %s", rec.Code, rec.Body.String())
		}
		return &out.Job
	}
	finish := func(job *runners.LeaseJob) {
		t.Helper()
		if _, err := s.runners.CompleteJob(ctx, job.ID, job.LeaseID, "succeeded", ""); err != nil {
			t.Fatal(err)
		}
		if err := s.pipelines.AdvanceRunGraph(ctx, job.RunID); err != nil {
			t.Fatal(err)
		}
	}
	start := func(event, ref string) pipeline.Run {
		t.Helper()
		run, err := s.pipelines.StartRun(ctx, org.ID, project.ID, def.ID, user.ID, "webhook", event, ref, strings.Repeat("a", 40))
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	jobStatus := func(runID, name string) string {
		t.Helper()
		var status string
		if err := s.pool.QueryRow(ctx, `SELECT status FROM jobs WHERE run_id = $1 AND name = $2`, runID, name).Scan(&status); err != nil {
			t.Fatal(err)
		}
		return status
	}

	pr := start("pull_request", "refs/heads/feature")
	if got := jobStatus(pr.ID, "deploy"); got != "skipped" {
		t.Fatalf("pull_request deploy: got %s, want skipped", got)
	}
	prBuild := lease()
	if prBuild == nil || prBuild.Name != "build" {
		t.Fatalf("expected pr build lease, got %+v", prBuild)
	}
	if len(prBuild.Secrets) != 0 {
		t.Fatalf("pull_request job without a secrets list got secrets: %v", prBuild.Secrets)
	}
	finish(prBuild)

	older := start("push", "refs/heads/main")
	newer := start("push", "refs/heads/main")
	pushBuild := lease()
	if pushBuild.Secrets["DEPLOY_KEY"] != "ssh-key" || pushBuild.Secrets["OTHER"] != "other" {
		t.Fatalf("push job without a secrets list should get project secrets: %v", pushBuild.Secrets)
	}
	finish(pushBuild)
	finish(lease())

	deploy := lease()
	if deploy == nil || deploy.Name != "deploy" || deploy.RunID != older.ID {
		t.Fatalf("expected older deploy first, got %+v", deploy)
	}
	if len(deploy.Secrets) != 1 || deploy.Secrets["DEPLOY_KEY"] != "prod-ssh-key" {
		t.Fatalf("deploy secrets not limited to allowlist: %v", deploy.Secrets)
	}
	if deploy.Timeout != 5 || deploy.Run.Event != "push" {
		t.Fatalf("lease missing timeout or event: %+v %+v", deploy, deploy.Run)
	}
	if blocked := lease(); blocked != nil {
		t.Fatalf("newer deploy leased while older is running: %+v", blocked)
	}
	post := func(path, contentType, body string) int {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+runnerToken)
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := post("/api/v1/runner/jobs/"+deploy.ID+"/artifacts?name=results.tar.gz", "application/gzip", "payload"); code != http.StatusCreated {
		t.Fatalf("artifact upload: got %d", code)
	}
	artifacts, err := s.artifacts.List(ctx, project.ID)
	if err != nil || len(artifacts) != 1 || artifacts[0].RunID != older.ID || artifacts[0].JobID != deploy.ID {
		t.Fatalf("artifact not linked to job: %+v %v", artifacts, err)
	}
	if code := post("/api/v1/runner/heartbeat", "application/json", `{"labels":["linux","Docker"]}`); code != http.StatusOK {
		t.Fatalf("heartbeat: got %d", code)
	}
	var labels []string
	if err := s.pool.QueryRow(ctx, `SELECT labels FROM runners WHERE name = $1`, "r"+id).Scan(&labels); err != nil || strings.Join(labels, ",") != "linux,docker" {
		t.Fatalf("heartbeat labels not stored: %v %v", labels, err)
	}

	finish(deploy)
	if code := post("/api/v1/runner/jobs/"+deploy.ID+"/artifacts?name=late", "text/plain", "x"); code != http.StatusForbidden {
		t.Fatalf("upload after completion: got %d, want 403", code)
	}
	next := lease()
	if next == nil || next.RunID != newer.ID {
		t.Fatalf("expected newer deploy after older finished, got %+v", next)
	}
}
