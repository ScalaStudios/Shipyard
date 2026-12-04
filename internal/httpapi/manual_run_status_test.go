package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/scm"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/settings"
)

func TestManualRunPostsCommitStatus(t *testing.T) {
	ctx := context.Background()
	s, id := newDBTestServer(t)
	if err := s.settings.Set(ctx, settings.KeyEgressAllow, "127.0.0.1", false, ""); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var states []string
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sha := strings.Repeat("d", 40)
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/repos/scala/portal/statuses/"+sha) {
			var body struct{ State string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			states = append(states, body.State)
			mu.Unlock()
		}
		w.WriteHeader(http.StatusCreated)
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
	if _, err := s.scm.Create(ctx, scm.CreateInput{
		OrganizationID: org.ID, ProjectID: project.ID, Provider: "github", Name: "portal",
		BaseURL: forge.URL, RepoOwner: "scala", RepoName: "portal", AccessToken: "pat", WebhookSecret: "s", ActorID: user.ID,
	}); err != nil {
		t.Fatal(err)
	}
	def, err := s.pipelines.UpsertDefinition(ctx, project.ID, user.ID, "ci", "jobs:\n  a:\n    steps: [{run: \"true\"}]\n")
	if err != nil {
		t.Fatal(err)
	}
	token, _, _, err := s.identity.CreateAPIToken(ctx, user.ID, "t", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	body := `{"git_ref":"refs/heads/ci/shipyard","git_sha":"` + strings.Repeat("d", 40) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/orgs/"+org.ID+"/projects/"+project.ID+"/pipelines/"+def.ID+"/runs", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start run: %d %s", rec.Code, rec.Body.String())
	}
	var out struct{ Run struct{ ID string } }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)

	info, err := s.scm.GetRunSCM(ctx, out.Run.ID)
	if err != nil || info.ConnectionID == "" {
		t.Fatalf("manual run not linked to the connection: %+v %v", info, err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE pipeline_runs SET status = 'succeeded' WHERE id = $1`, out.Run.ID); err != nil {
		t.Fatal(err)
	}
	s.maybeNotifyRunFinished(out.Run.ID)

	mu.Lock()
	got := strings.Join(states, ",")
	states = nil
	mu.Unlock()
	if got != "pending,success" {
		t.Fatalf("commit statuses posted: %v", got)
	}

	start := func() string {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/orgs/"+org.ID+"/projects/"+project.ID+"/pipelines/"+def.ID+"/runs", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		var run struct{ Run struct{ ID string } }
		if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &run) != nil {
			t.Fatalf("start run: %d %s", rec.Code, rec.Body.String())
		}
		return run.Run.ID
	}
	cancel := func(id string) []string {
		if _, err := s.pool.Exec(ctx, `UPDATE pipeline_runs SET status = 'canceled' WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		states = nil
		mu.Unlock()
		s.maybeNotifyRunFinished(id)
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), states...)
	}

	older := start()
	newer := start()
	if posted := cancel(older); len(posted) != 0 {
		t.Fatalf("superseded canceled run posted %v over the newer run's status", posted)
	}
	if posted := cancel(newer); strings.Join(posted, ",") != "error" {
		t.Fatalf("latest canceled run posted %v, want error", posted)
	}

	short := httptest.NewRequest(http.MethodPost, "/api/v1/orgs/"+org.ID+"/projects/"+project.ID+"/pipelines/"+def.ID+"/runs", strings.NewReader(`{"git_ref":"refs/heads/ci/shipyard","git_sha":"ddddddd"}`))
	short.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, short)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("short git_sha: %d %s, want 400", rec.Code, rec.Body.String())
	}

	for id, want := range map[string]int{newer: http.StatusConflict, "00000000-0000-0000-0000-000000000000": http.StatusNotFound} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/orgs/"+org.ID+"/projects/"+project.ID+"/runs/"+id+"/cancel", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("cancel %s: %d %s, want %d", id, rec.Code, rec.Body.String(), want)
		}
	}
}
