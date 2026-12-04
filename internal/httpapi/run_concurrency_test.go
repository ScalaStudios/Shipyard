package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/pipeline"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/scm"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/settings"
)

func TestConcurrencyCancelsOlderRunsInGroup(t *testing.T) {
	ctx := context.Background()
	s, id := newDBTestServer(t)
	user, err := s.identity.CreateUser(ctx, "u"+id, id+"@example.test", "", "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	org, err := s.orgs.CreateOrganization(ctx, user.ID, "org"+id, "Org", "")
	if err != nil {
		t.Fatal(err)
	}
	project, err := s.orgs.CreateProject(ctx, user.ID, org.ID, "obsidian", "Obsidian", "")
	if err != nil {
		t.Fatal(err)
	}
	status := func(runID string) (st, msg string) {
		if err := s.pool.QueryRow(ctx, `SELECT status, error_message FROM pipeline_runs WHERE id = $1`, runID).Scan(&st, &msg); err != nil {
			t.Fatal(err)
		}
		return
	}
	start := func(defID, ref string) pipeline.Run {
		run, err := s.pipelines.StartRun(ctx, org.ID, project.ID, defID, user.ID, "webhook", "push", ref, strings.Repeat("a", 40))
		if err != nil {
			t.Fatal(err)
		}
		return run
	}

	cancelling, err := s.pipelines.UpsertDefinition(ctx, project.ID, user.ID, "ci",
		"concurrency:\n  cancel-in-progress: true\njobs:\n  a:\n    steps: [{run: \"true\"}]\n")
	if err != nil {
		t.Fatal(err)
	}
	first := start(cancelling.ID, "refs/heads/main")
	other := start(cancelling.ID, "refs/heads/feature")
	if _, err := s.pool.Exec(ctx, `UPDATE jobs SET status = 'running' WHERE run_id = $1`, first.ID); err != nil {
		t.Fatal(err)
	}
	second := start(cancelling.ID, "refs/heads/main")
	if len(second.Superseded) != 1 || second.Superseded[0] != first.ID {
		t.Fatalf("superseded = %v, want [%s]", second.Superseded, first.ID)
	}
	if st, msg := status(first.ID); st != "canceled" || msg != "superseded by run #3" {
		t.Fatalf("older run on the same ref: %s %q", st, msg)
	}
	if st, _ := status(other.ID); st != "queued" {
		t.Fatalf("run on another ref was touched: %s", st)
	}
	var activeJobs int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE run_id = $1 AND status <> 'canceled'`, first.ID).Scan(&activeJobs); err != nil || activeJobs != 0 {
		t.Fatalf("jobs of the superseded run still active: %d %v", activeJobs, err)
	}

	queueing, err := s.pipelines.UpsertDefinition(ctx, project.ID, user.ID, "nightly",
		"concurrency: nightly\njobs:\n  a:\n    steps: [{run: \"true\"}]\n")
	if err != nil {
		t.Fatal(err)
	}
	running := start(queueing.ID, "refs/heads/main")
	if _, err := s.pool.Exec(ctx, `UPDATE jobs SET status = 'running' WHERE run_id = $1`, running.ID); err != nil {
		t.Fatal(err)
	}
	waiting := start(queueing.ID, "refs/heads/main")
	latest := start(queueing.ID, "refs/heads/dev")
	if st, _ := status(running.ID); st != "queued" {
		t.Fatalf("started run canceled without cancel-in-progress: %s", st)
	}
	if st, _ := status(waiting.ID); st != "canceled" {
		t.Fatalf("waiting run in the same group not replaced: %s", st)
	}
	if len(latest.Superseded) != 1 {
		t.Fatalf("latest superseded = %v", latest.Superseded)
	}

	plain, err := s.pipelines.UpsertDefinition(ctx, project.ID, user.ID, "plain", "jobs:\n  a:\n    steps: [{run: \"true\"}]\n")
	if err != nil {
		t.Fatal(err)
	}
	p1 := start(plain.ID, "refs/heads/main")
	if p2 := start(plain.ID, "refs/heads/main"); len(p2.Superseded) != 0 {
		t.Fatalf("pipeline without concurrency canceled %v", p2.Superseded)
	}
	if st, _ := status(p1.ID); st != "queued" {
		t.Fatalf("pipeline without concurrency: %s", st)
	}
}

func TestRunFinishedNotifiesOnceAndSupersededIsNeutral(t *testing.T) {
	ctx := context.Background()
	s, id := newDBTestServer(t)
	if err := s.settings.Set(ctx, settings.KeyEgressAllow, "127.0.0.1", false, ""); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var states, comments []string
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var body struct{ State, Description, Body string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			switch {
			case strings.Contains(r.URL.Path, "/statuses/"):
				states = append(states, body.State+":"+body.Description)
			case strings.HasSuffix(r.URL.Path, "/comments"):
				comments = append(comments, r.URL.Path)
			}
			mu.Unlock()
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1}`))
	}))
	defer forge.Close()

	user, err := s.identity.CreateUser(ctx, "u"+id, id+"@example.test", "", "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	org, err := s.orgs.CreateOrganization(ctx, user.ID, "org"+id, "Org", "")
	if err != nil {
		t.Fatal(err)
	}
	project, err := s.orgs.CreateProject(ctx, user.ID, org.ID, "portal", "Portal", "")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := s.scm.Create(ctx, scm.CreateInput{
		OrganizationID: org.ID, ProjectID: project.ID, Provider: "github", Name: "portal",
		BaseURL: forge.URL, RepoOwner: "scala", RepoName: "portal", AccessToken: "pat", WebhookSecret: "s", ActorID: user.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	def, err := s.pipelines.UpsertDefinition(ctx, project.ID, user.ID, "ci",
		"concurrency:\n  cancel-in-progress: true\njobs:\n  a:\n    steps: [{run: \"true\"}]\n")
	if err != nil {
		t.Fatal(err)
	}
	start := func(sha string) pipeline.Run {
		run, err := s.pipelines.StartRun(ctx, org.ID, project.ID, def.ID, user.ID, "webhook", "pull_request", "feature", strings.Repeat(sha, 40))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.scm.AttachRunSCM(ctx, run.ID, conn.ID, 7, "", ""); err != nil {
			t.Fatal(err)
		}
		return run
	}
	reset := func() (string, int) {
		mu.Lock()
		defer mu.Unlock()
		got, n := strings.Join(states, ","), len(comments)
		states, comments = nil, nil
		return got, n
	}

	lone := start("b")
	if err := s.pipelines.CancelRun(ctx, project.ID, lone.ID); err != nil {
		t.Fatal(err)
	}
	s.maybeNotifyRunFinished(lone.ID)
	s.maybeNotifyRunFinished(lone.ID)
	if got, n := reset(); got != "error:Run #1 canceled" || n != 1 {
		t.Fatalf("canceled run notified %q with %d comments, want one status and one comment", got, n)
	}

	older := start("c")
	newer := start("d")
	if len(newer.Superseded) != 1 || newer.Superseded[0] != older.ID {
		t.Fatalf("superseded = %v", newer.Superseded)
	}
	s.maybeNotifyRunFinished(older.ID)
	if got, n := reset(); got != "pending:Run #2 superseded by a newer run" || n != 0 {
		t.Fatalf("superseded run posted %q with %d comments", got, n)
	}
}
