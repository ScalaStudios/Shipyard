package pipeline

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
)

type Definition struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	YAML      string    `json:"yaml_source"`
	CreatedAt time.Time `json:"created_at"`
}

type Run struct {
	ID             string     `json:"id"`
	PipelineID     string     `json:"pipeline_id"`
	ProjectID      string     `json:"project_id"`
	OrganizationID string     `json:"organization_id"`
	Number         int64      `json:"number"`
	Status         string     `json:"status"`
	TriggerType    string     `json:"trigger_type"`
	GitRef         string     `json:"git_ref"`
	GitSHA         string     `json:"git_sha"`
	ErrorMessage   string     `json:"error_message,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
	Superseded     []string   `json:"-"`
}

type OrgRun struct {
	Run
	ProjectSlug  string `json:"project_slug"`
	ProjectName  string `json:"project_name"`
	PipelineSlug string `json:"pipeline_slug"`
	PipelineName string `json:"pipeline_name"`
	TriggeredBy  string `json:"triggered_by,omitempty"`
}

type Job struct {
	ID           string     `json:"id"`
	RunID        string     `json:"run_id"`
	Name         string     `json:"name"`
	Status       string     `json:"status"`
	Needs        []string   `json:"needs"`
	RunnerLabels []string   `json:"runner_labels"`
	RunnerName   string     `json:"runner_name,omitempty"`
	ErrorMessage string     `json:"error_message,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
}

type Step struct {
	ID       string `json:"id"`
	JobID    string `json:"job_id"`
	Position int    `json:"position"`
	Name     string `json:"name"`
	Uses     string `json:"uses"`
	Run      string `json:"run_script"`
	Status   string `json:"status"`
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) UpsertDefinition(ctx context.Context, projectID, actorID, slug, yamlSource string, trust ...Trust) (Definition, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if slug == "" {
		return Definition{}, fmt.Errorf("%w: slug required", identity.ErrInvalidInput)
	}
	doc, err := Parse(yamlSource)
	if err != nil {
		return Definition{}, fmt.Errorf("%w: %v", identity.ErrInvalidInput, err)
	}
	name := strings.TrimSpace(doc.Pipeline.Name)
	if name == "" {
		name = slug
	}
	raw, _ := json.Marshal(doc)

	var d Definition
	err = s.pool.QueryRow(ctx, `
		INSERT INTO pipeline_definitions (project_id, name, slug, yaml_source, parsed, created_by, protected_editor)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6,$7)
		ON CONFLICT (project_id, slug) DO UPDATE
		SET name = EXCLUDED.name,
		    yaml_source = EXCLUDED.yaml_source,
		    parsed = EXCLUDED.parsed,
		    protected_editor = EXCLUDED.protected_editor,
		    updated_at = now()
		RETURNING id, project_id, name, slug, yaml_source, created_at
	`, projectID, name, slug, yamlSource, string(raw), actorID, len(trust) > 0 && trust[0].CanEditProtected()).
		Scan(&d.ID, &d.ProjectID, &d.Name, &d.Slug, &d.YAML, &d.CreatedAt)
	return d, err
}

func (s *Service) ListDefinitions(ctx context.Context, projectID string) ([]Definition, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, name, slug, yaml_source, created_at
		FROM pipeline_definitions WHERE project_id = $1 ORDER BY slug
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Definition
	for rows.Next() {
		var d Definition
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.Name, &d.Slug, &d.YAML, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Service) GetDefinition(ctx context.Context, projectID, pipelineID string) (Definition, error) {
	var d Definition
	err := s.pool.QueryRow(ctx, `
		SELECT id, project_id, name, slug, yaml_source, created_at
		FROM pipeline_definitions WHERE id = $1 AND project_id = $2
	`, pipelineID, projectID).Scan(&d.ID, &d.ProjectID, &d.Name, &d.Slug, &d.YAML, &d.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Definition{}, identity.ErrNotFound
	}
	return d, err
}

func (s *Service) GetDefinitionBySlug(ctx context.Context, projectID, slug string) (Definition, error) {
	var d Definition
	err := s.pool.QueryRow(ctx, `
		SELECT id, project_id, name, slug, yaml_source, created_at
		FROM pipeline_definitions WHERE project_id = $1 AND slug = $2
	`, projectID, slug).Scan(&d.ID, &d.ProjectID, &d.Name, &d.Slug, &d.YAML, &d.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Definition{}, identity.ErrNotFound
	}
	return d, err
}

func (s *Service) StartRun(ctx context.Context, orgID, projectID, pipelineID, actorID, triggerType, event, gitRef, gitSHA string, trust ...Trust) (Run, error) {
	var t Trust
	if len(trust) > 0 {
		t = trust[0]
	}
	var source string
	var protectedEditor bool
	err := s.pool.QueryRow(ctx, `
		SELECT yaml_source, protected_editor FROM pipeline_definitions WHERE id = $1 AND project_id = $2
	`, pipelineID, projectID).Scan(&source, &protectedEditor)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, identity.ErrNotFound
	}
	if err != nil {
		return Run{}, err
	}
	doc, err := Parse(source)
	if err != nil {
		return Run{}, err
	}
	if triggerType == "" {
		triggerType = "manual"
	}
	if event == "" {
		event = triggerType
	}
	event = NormalizeEvent(event)
	group := doc.ConcurrencyGroup(event, gitRef)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Run{}, err
	}
	defer tx.Rollback(ctx)

	var locked int
	if err := tx.QueryRow(ctx, `SELECT 1 FROM pipeline_definitions WHERE id = $1 FOR UPDATE`, pipelineID).Scan(&locked); err != nil {
		return Run{}, err
	}

	var number int64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(number), 0) + 1 FROM pipeline_runs WHERE pipeline_id = $1
	`, pipelineID).Scan(&number); err != nil {
		return Run{}, err
	}

	var run Run
	err = tx.QueryRow(ctx, `
		INSERT INTO pipeline_runs (
			pipeline_id, project_id, organization_id, number, status, trigger_type,
			triggered_by, git_ref, git_sha, event, queued_at,
			untrusted, protected_authorized, trigger_environment_ids, concurrency_group
		) VALUES ($1,$2,$3,$4,'queued',$5,NULLIF($6,'')::uuid,$7,$8,$9,now(),$10,$11,$12::uuid[],$13)
		RETURNING id, pipeline_id, project_id, organization_id, number, status, trigger_type, git_ref, git_sha, created_at
	`, pipelineID, projectID, orgID, number, triggerType, actorID, gitRef, gitSHA, event,
		t.Untrusted, protectedEditor && t.ProtectedAuthority && event != "pull_request", append([]string{}, t.EnvironmentIDs...), group).
		Scan(&run.ID, &run.PipelineID, &run.ProjectID, &run.OrganizationID, &run.Number, &run.Status, &run.TriggerType, &run.GitRef, &run.GitSHA, &run.CreatedAt)
	if err != nil {
		return Run{}, err
	}

	if group != "" {
		rows, err := tx.Query(ctx, `
			SELECT o.id FROM pipeline_runs o
			WHERE o.pipeline_id = $1 AND o.concurrency_group = $2 AND o.id <> $3
			  AND o.status IN ('pending','queued','running')
			  AND ($4 OR NOT EXISTS (
			      SELECT 1 FROM jobs j WHERE j.run_id = o.id AND j.status IN ('leased','running','succeeded','failed')))
			ORDER BY o.created_at
		`, pipelineID, group, run.ID, doc.Concurrency.CancelInProgress)
		if err != nil {
			return Run{}, err
		}
		older, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return Run{}, err
		}
		for _, id := range older {
			canceled, err := cancelRun(ctx, tx, projectID, id, fmt.Sprintf("superseded by run #%d", number))
			if err != nil {
				return Run{}, err
			}
			if canceled {
				run.Superseded = append(run.Superseded, id)
			}
		}
	}

	for name, job := range doc.Jobs {
		status := "queued"
		skipReason := ""
		switch {
		case !job.RunsFor(event, gitRef):
			status = "skipped"
			skipReason = "not run for this event or branch"
		case len(job.Needs) > 0:
			status = "pending"
		}
		needs := job.Needs
		if needs == nil {
			needs = []string{}
		}
		labels := job.Labels()
		if labels == nil {
			labels = []string{}
		}
		spec, err := json.Marshal(job)
		if err != nil {
			return Run{}, err
		}
		var jobID string
		err = tx.QueryRow(ctx, `
			INSERT INTO jobs (run_id, name, status, needs, runner_labels, concurrency_group, error_message, spec, queued_at, finished_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,
			        CASE WHEN $3 = 'queued' THEN now() ELSE NULL END,
			        CASE WHEN $3 = 'skipped' THEN now() ELSE NULL END)
			RETURNING id
		`, run.ID, name, status, needs, labels, job.Concurrency, skipReason, string(spec)).Scan(&jobID)
		if err != nil {
			return Run{}, err
		}
		for i, step := range job.Steps {
			stepName := step.Name
			if stepName == "" {
				if step.Run != "" {
					stepName = fmt.Sprintf("run-%d", i+1)
				} else {
					stepName = step.Uses
				}
			}
			withArgs := step.With
			if withArgs == nil {
				withArgs = map[string]any{}
			}
			withRaw, _ := json.Marshal(withArgs)
			if _, err := tx.Exec(ctx, `
				INSERT INTO job_steps (job_id, position, name, uses, run_script, with_args)
				VALUES ($1,$2,$3,$4,$5,$6::jsonb)
			`, jobID, i, stepName, step.Uses, step.Run, string(withRaw)); err != nil {
				return Run{}, err
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Run{}, err
	}
	return run, nil
}

func (s *Service) ListRuns(ctx context.Context, projectID string) ([]Run, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, pipeline_id, project_id, organization_id, number, status, trigger_type,
		       git_ref, git_sha, error_message, created_at, started_at, finished_at
		FROM pipeline_runs WHERE project_id = $1
		ORDER BY created_at DESC
		LIMIT 100
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var r Run
		if err := rows.Scan(&r.ID, &r.PipelineID, &r.ProjectID, &r.OrganizationID, &r.Number, &r.Status, &r.TriggerType,
			&r.GitRef, &r.GitSHA, &r.ErrorMessage, &r.CreatedAt, &r.StartedAt, &r.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) ListRunsForOrg(ctx context.Context, orgID string, limit int) ([]OrgRun, error) {
	if limit < 1 {
		limit = 25
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.pipeline_id, r.project_id, r.organization_id, r.number, r.status, r.trigger_type,
		       r.git_ref, r.git_sha, r.error_message, r.created_at, r.started_at, r.finished_at,
		       p.slug, p.name, COALESCE(d.slug, '')
		FROM pipeline_runs r
		JOIN projects p ON p.id = r.project_id
		LEFT JOIN pipeline_definitions d ON d.id = r.pipeline_id
		WHERE p.organization_id = $1
		ORDER BY r.created_at DESC
		LIMIT $2
	`, orgID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OrgRun
	for rows.Next() {
		var r OrgRun
		if err := rows.Scan(&r.ID, &r.PipelineID, &r.ProjectID, &r.OrganizationID, &r.Number, &r.Status, &r.TriggerType,
			&r.GitRef, &r.GitSHA, &r.ErrorMessage, &r.CreatedAt, &r.StartedAt, &r.FinishedAt,
			&r.ProjectSlug, &r.ProjectName, &r.PipelineSlug); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) GetRunForOrg(ctx context.Context, orgID, runID string) (OrgRun, error) {
	var r OrgRun
	err := s.pool.QueryRow(ctx, `
		SELECT r.id, r.pipeline_id, r.project_id, r.organization_id, r.number, r.status, r.trigger_type,
		       r.git_ref, r.git_sha, r.error_message, r.created_at, r.started_at, r.finished_at,
		       p.slug, p.name, COALESCE(d.slug, ''), COALESCE(d.name, ''), COALESCE(u.username, '')
		FROM pipeline_runs r
		JOIN projects p ON p.id = r.project_id
		LEFT JOIN pipeline_definitions d ON d.id = r.pipeline_id
		LEFT JOIN users u ON u.id = r.triggered_by
		WHERE p.organization_id = $1 AND r.id::text = $2
	`, orgID, runID).Scan(&r.ID, &r.PipelineID, &r.ProjectID, &r.OrganizationID, &r.Number, &r.Status, &r.TriggerType,
		&r.GitRef, &r.GitSHA, &r.ErrorMessage, &r.CreatedAt, &r.StartedAt, &r.FinishedAt,
		&r.ProjectSlug, &r.ProjectName, &r.PipelineSlug, &r.PipelineName, &r.TriggeredBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrgRun{}, identity.ErrNotFound
	}
	return r, err
}

func (s *Service) SupersededOnCommit(ctx context.Context, runID string) bool {
	var newer bool
	_ = s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pipeline_runs n JOIN pipeline_runs r ON r.id = $1
			WHERE n.project_id = r.project_id AND n.git_sha = r.git_sha AND r.git_sha <> ''
			  AND n.id <> r.id AND n.created_at > r.created_at
		)
	`, runID).Scan(&newer)
	return newer
}

func (s *Service) ClaimFinishNotification(ctx context.Context, runID string) bool {
	ct, err := s.pool.Exec(ctx, `
		UPDATE pipeline_runs SET finish_notified_at = now()
		WHERE id = $1 AND finish_notified_at IS NULL AND status IN ('succeeded','failed','canceled')
	`, runID)
	return err == nil && ct.RowsAffected() == 1
}

func (s *Service) SupersededInGroup(ctx context.Context, runID string) bool {
	var newer bool
	_ = s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pipeline_runs n JOIN pipeline_runs r ON r.id = $1
			WHERE n.pipeline_id = r.pipeline_id AND r.concurrency_group <> '' AND n.concurrency_group = r.concurrency_group
			  AND n.id <> r.id AND n.created_at > r.created_at
		)
	`, runID).Scan(&newer)
	return newer
}

func (s *Service) GetRun(ctx context.Context, projectID, runID string) (Run, error) {
	var r Run
	err := s.pool.QueryRow(ctx, `
		SELECT id, pipeline_id, project_id, organization_id, number, status, trigger_type,
		       git_ref, git_sha, error_message, created_at, started_at, finished_at
		FROM pipeline_runs WHERE id = $1 AND project_id = $2
	`, runID, projectID).Scan(&r.ID, &r.PipelineID, &r.ProjectID, &r.OrganizationID, &r.Number, &r.Status, &r.TriggerType,
		&r.GitRef, &r.GitSHA, &r.ErrorMessage, &r.CreatedAt, &r.StartedAt, &r.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, identity.ErrNotFound
	}
	return r, err
}

func (s *Service) ListJobs(ctx context.Context, runID string) ([]Job, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT j.id, j.run_id, j.name, j.status, j.needs, j.runner_labels, COALESCE(rn.name, ''), j.error_message, j.created_at, j.started_at, j.finished_at
		FROM jobs j LEFT JOIN runners rn ON rn.id = j.runner_id
		WHERE j.run_id = $1 ORDER BY j.name
	`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.ID, &j.RunID, &j.Name, &j.Status, &j.Needs, &j.RunnerLabels, &j.RunnerName, &j.ErrorMessage, &j.CreatedAt, &j.StartedAt, &j.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Service) ListSteps(ctx context.Context, jobID string) ([]Step, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, job_id, position, name, uses, run_script, status
		FROM job_steps WHERE job_id = $1 ORDER BY position
	`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Step
	for rows.Next() {
		var st Step
		if err := rows.Scan(&st.ID, &st.JobID, &st.Position, &st.Name, &st.Uses, &st.Run, &st.Status); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Service) CancelRun(ctx context.Context, projectID, runID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	canceled, err := cancelRun(ctx, tx, projectID, runID, "")
	if err != nil {
		return err
	}
	if !canceled {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pipeline_runs WHERE id = $1 AND project_id = $2)`, runID, projectID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return identity.ErrConflict
		}
		return identity.ErrNotFound
	}
	return tx.Commit(ctx)
}

func cancelRun(ctx context.Context, tx pgx.Tx, projectID, runID, reason string) (bool, error) {
	ct, err := tx.Exec(ctx, `
		UPDATE pipeline_runs
		SET status = 'canceled', finished_at = now(), error_message = $3
		WHERE id = $1 AND project_id = $2 AND status IN ('pending','queued','running')
	`, runID, projectID, reason)
	if err != nil || ct.RowsAffected() == 0 {
		return false, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE runners SET status = CASE WHEN drained THEN 'draining' ELSE 'idle' END
		WHERE status = 'busy' AND id IN (SELECT runner_id FROM jobs WHERE run_id = $1 AND runner_id IS NOT NULL AND status IN ('leased','running'))
	`, runID); err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `
		UPDATE jobs
		SET status = 'canceled', finished_at = now()
		WHERE run_id = $1 AND status IN ('pending','queued','leased','running')
	`, runID)
	return err == nil, err
}

func (s *Service) AdvanceRunGraph(ctx context.Context, runID string) error {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, status, needs FROM jobs WHERE run_id = $1
	`, runID)
	if err != nil {
		return err
	}
	defer rows.Close()

	type jobRow struct {
		id, name, status string
		needs            []string
	}
	byName := map[string]jobRow{}
	var list []jobRow
	for rows.Next() {
		var j jobRow
		if err := rows.Scan(&j.id, &j.name, &j.status, &j.needs); err != nil {
			return err
		}
		byName[j.name] = j
		list = append(list, j)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for _, j := range list {
		if j.status != "pending" {
			continue
		}
		ready := true
		skipReason := ""
		for _, need := range j.needs {
			dep := byName[need]
			switch dep.status {
			case "succeeded":
			case "skipped":
				skipReason = cmp.Or(skipReason, "dependency skipped")
				ready = false
			case "failed", "canceled":
				skipReason = "dependency failed"
				ready = false
			default:
				ready = false
			}
		}
		if skipReason != "" {
			if _, err := s.pool.Exec(ctx, `
				UPDATE jobs SET status = 'skipped', finished_at = now(), error_message = $2
				WHERE id = $1 AND status = 'pending'
			`, j.id, skipReason); err != nil {
				return err
			}
			continue
		}
		if ready {
			if _, err := s.pool.Exec(ctx, `
				UPDATE jobs SET status = 'queued', queued_at = now()
				WHERE id = $1 AND status = 'pending'
			`, j.id); err != nil {
				return err
			}
		}
	}

	var active, failed, canceled int
	if err := s.pool.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE status IN ('pending','queued','leased','running')),
			count(*) FILTER (WHERE status = 'failed'),
			count(*) FILTER (WHERE status = 'canceled')
		FROM jobs WHERE run_id = $1
	`, runID).Scan(&active, &failed, &canceled); err != nil {
		return err
	}

	switch {
	case active > 0:
		_, err = s.pool.Exec(ctx, `
			UPDATE pipeline_runs
			SET status = 'running', started_at = COALESCE(started_at, now())
			WHERE id = $1 AND status IN ('queued','running')
		`, runID)
	case failed > 0:
		_, err = s.pool.Exec(ctx, `
			UPDATE pipeline_runs SET status = 'failed', finished_at = now()
			WHERE id = $1 AND status IN ('queued','running')
		`, runID)
	case canceled > 0:
		_, err = s.pool.Exec(ctx, `
			UPDATE pipeline_runs SET status = 'canceled', finished_at = now()
			WHERE id = $1 AND status IN ('queued','running')
		`, runID)
	default:
		_, err = s.pool.Exec(ctx, `
			UPDATE pipeline_runs SET status = 'succeeded', finished_at = now()
			WHERE id = $1 AND status IN ('queued','running')
		`, runID)
	}
	return err
}
