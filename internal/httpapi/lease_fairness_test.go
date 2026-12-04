package httpapi

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestLeaseAlternatesBetweenProjects(t *testing.T) {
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
	start := func(slug string, runs int) string {
		project, err := s.orgs.CreateProject(ctx, user.ID, org.ID, slug, slug, "")
		if err != nil {
			t.Fatal(err)
		}
		def, err := s.pipelines.UpsertDefinition(ctx, project.ID, user.ID, "ci", "jobs:\n  a:\n    steps: [{run: \"true\"}]\n  b:\n    steps: [{run: \"true\"}]\n")
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < runs; i++ {
			if _, err := s.pipelines.StartRun(ctx, org.ID, project.ID, def.ID, user.ID, "manual", "manual", "refs/heads/main", strings.Repeat("a", 40)); err != nil {
				t.Fatal(err)
			}
		}
		return project.ID
	}
	busy := start("busy", 3)
	quiet := start("quiet", 1)

	reg, _, err := s.runners.CreateRegistrationToken(ctx, org.ID, user.ID, time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	runner, _, err := s.runners.Register(ctx, reg, "r"+id, []string{"linux"}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for i := 0; i < 4; i++ {
		job, err := s.runners.LeaseNextJob(ctx, runner, time.Minute)
		if err != nil || job == nil {
			t.Fatalf("lease %d: %v %v", i, job, err)
		}
		var projectID string
		if err := s.pool.QueryRow(ctx, `SELECT r.project_id::text FROM jobs j JOIN pipeline_runs r ON r.id = j.run_id WHERE j.id = $1`, job.ID).Scan(&projectID); err != nil {
			t.Fatal(err)
		}
		order = append(order, map[string]string{busy: "busy", quiet: "quiet"}[projectID])
		if _, err := s.runners.CompleteJob(ctx, job.ID, job.LeaseID, "succeeded", ""); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(order, ","); got != "busy,quiet,busy,quiet" {
		t.Fatalf("lease order %s, want busy,quiet,busy,quiet", got)
	}
}

func TestLeaseFinishesOlderRunsFirst(t *testing.T) {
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
	project, err := s.orgs.CreateProject(ctx, user.ID, org.ID, "p", "p", "")
	if err != nil {
		t.Fatal(err)
	}
	def, err := s.pipelines.UpsertDefinition(ctx, project.ID, user.ID, "ci", "jobs:\n  build:\n    steps: [{run: \"true\"}]\n  gate:\n    needs: [build]\n    steps: [{run: \"true\"}]\n")
	if err != nil {
		t.Fatal(err)
	}
	var runs []string
	for i := 0; i < 2; i++ {
		run, err := s.pipelines.StartRun(ctx, org.ID, project.ID, def.ID, user.ID, "manual", "manual", "refs/heads/main", strings.Repeat("a", 40))
		if err != nil {
			t.Fatal(err)
		}
		runs = append(runs, run.ID)
	}
	reg, _, err := s.runners.CreateRegistrationToken(ctx, org.ID, user.ID, time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	runner, _, err := s.runners.Register(ctx, reg, "r"+id, []string{"linux"}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for i := 0; i < 3; i++ {
		job, err := s.runners.LeaseNextJob(ctx, runner, time.Minute)
		if err != nil || job == nil {
			t.Fatalf("lease %d: %v %v", i, job, err)
		}
		run := map[string]string{runs[0]: "first", runs[1]: "second"}[job.RunID]
		order = append(order, run+"."+job.Name)
		if _, err := s.runners.CompleteJob(ctx, job.ID, job.LeaseID, "succeeded", ""); err != nil {
			t.Fatal(err)
		}
		if err := s.pipelines.AdvanceRunGraph(ctx, job.RunID); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(order, ","); got != "first.build,first.gate,second.build" {
		t.Fatalf("lease order %s, want first.build,first.gate,second.build", got)
	}
}
