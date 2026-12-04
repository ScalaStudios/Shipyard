package httpapi

import (
	"context"
	"fmt"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/pipeline"
)

func (s *Server) fireSchedules(ctx context.Context, now time.Time) {
	minute := now.UTC().Truncate(time.Minute)
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.project_id, p.organization_id, COALESCE(d.created_by::text, ''), d.yaml_source
		FROM pipeline_definitions d JOIN projects p ON p.id = d.project_id
		WHERE d.yaml_source LIKE '%schedule%'
	`)
	if err != nil {
		return
	}
	type due struct{ pipelineID, projectID, orgID, actor, cron, branch string }
	var fires []due
	for rows.Next() {
		var pipelineID, projectID, orgID, actor, source string
		if rows.Scan(&pipelineID, &projectID, &orgID, &actor, &source) != nil {
			continue
		}
		doc, err := pipeline.Parse(source)
		if err != nil {
			continue
		}
		schedules, _ := doc.Schedules()
		for _, sched := range schedules {
			if sched.Due(minute) {
				fires = append(fires, due{pipelineID, projectID, orgID, actor, sched.Cron, sched.Branch})
			}
		}
	}
	rows.Close()

	for _, f := range fires {
		tag, err := s.pool.Exec(ctx, `
			INSERT INTO pipeline_schedule_fires (pipeline_id, cron, fire_at) VALUES ($1,$2,$3)
			ON CONFLICT DO NOTHING
		`, f.pipelineID, f.cron, minute)
		if err != nil || tag.RowsAffected() == 0 {
			continue
		}
		run, err := s.pipelines.StartRun(ctx, f.orgID, f.projectID, f.pipelineID, f.actor, "schedule", "schedule", "refs/heads/"+f.branch, "", pipeline.Trust{ProtectedAuthority: true})
		if err != nil {
			continue
		}
		_, _ = s.pool.Exec(ctx, `UPDATE pipeline_schedule_fires SET run_id = $4 WHERE pipeline_id = $1 AND cron = $2 AND fire_at = $3`, f.pipelineID, f.cron, minute, run.ID)
		_ = s.pipelines.AdvanceRunGraph(ctx, run.ID)
		s.notifySuperseded(run)
		s.fanoutNotify(ctx, f.orgID, f.projectID, "run.started",
			fmt.Sprintf("Build started · #%d", run.Number),
			fmt.Sprintf("schedule %q triggered a run on %s", f.cron, f.branch),
			"/pipelines/runs/"+run.ID,
			run.Number, "started", run.GitRef, "", "",
		)
	}
}
