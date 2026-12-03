package httpapi

import (
	"context"
	"testing"
	"time"
)

func TestFireSchedulesStartsOneRunPerMinute(t *testing.T) {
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
	project, err := s.orgs.CreateProject(ctx, user.ID, org.ID, "halo", "Halo", "")
	if err != nil {
		t.Fatal(err)
	}
	def, err := s.pipelines.UpsertDefinition(ctx, project.ID, user.ID, "conformance", `
on:
  schedule:
    - cron: "17 3 * * *"
jobs:
  conformance:
    events: [schedule, manual]
    steps: [{run: "true"}]
`)
	if err != nil {
		t.Fatal(err)
	}
	countRuns := func() int {
		var n int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM pipeline_runs WHERE pipeline_id = $1`, def.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	s.fireSchedules(ctx, time.Date(2026, 12, 4, 3, 16, 30, 0, time.UTC))
	if n := countRuns(); n != 0 {
		t.Fatalf("fired outside schedule: %d runs", n)
	}
	s.fireSchedules(ctx, time.Date(2026, 12, 4, 3, 17, 5, 0, time.UTC))
	s.fireSchedules(ctx, time.Date(2026, 12, 4, 3, 17, 50, 0, time.UTC))
	if n := countRuns(); n != 1 {
		t.Fatalf("want exactly one run for the minute, got %d", n)
	}
	var event, ref, jobStatus string
	if err := s.pool.QueryRow(ctx, `
		SELECT r.event, r.git_ref, j.status FROM pipeline_runs r JOIN jobs j ON j.run_id = r.id WHERE r.pipeline_id = $1
	`, def.ID).Scan(&event, &ref, &jobStatus); err != nil {
		t.Fatal(err)
	}
	if event != "schedule" || ref != "refs/heads/main" || jobStatus != "queued" {
		t.Fatalf("got event=%s ref=%s job=%s", event, ref, jobStatus)
	}
}
