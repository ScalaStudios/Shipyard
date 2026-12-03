package releases

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
)

type Environment struct {
	ID                 string    `json:"id"`
	ProjectID          string    `json:"project_id"`
	Slug               string    `json:"slug"`
	Name               string    `json:"name"`
	DeployPipelineSlug string    `json:"deploy_pipeline_slug"`
	Protected          bool      `json:"protected"`
	AllowedRefs        []string  `json:"allowed_refs"`
	CreatedAt          time.Time `json:"created_at"`
}

const environmentColumns = `id, project_id, slug, name, deploy_pipeline_slug, protected, allowed_refs, created_at`

func scanEnvironment(row pgx.Row) (Environment, error) {
	var e Environment
	err := row.Scan(&e.ID, &e.ProjectID, &e.Slug, &e.Name, &e.DeployPipelineSlug, &e.Protected, &e.AllowedRefs, &e.CreatedAt)
	return e, err
}

type Release struct {
	ID             string    `json:"id"`
	ProjectID      string    `json:"project_id"`
	OrganizationID string    `json:"organization_id"`
	Version        string    `json:"version"`
	Title          string    `json:"title"`
	Notes          string    `json:"notes"`
	RunID          string    `json:"run_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type Deployment struct {
	ID            string     `json:"id"`
	ProjectID     string     `json:"project_id"`
	EnvironmentID string     `json:"environment_id"`
	ReleaseID     string     `json:"release_id"`
	Status        string     `json:"status"`
	RunID         string     `json:"run_id,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
}

type DeploymentChange struct {
	ProjectID      string
	OrganizationID string
	Status         string
}

type Service struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) CreateEnvironment(ctx context.Context, projectID, slug, name, deployPipelineSlug string) (Environment, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	name = strings.TrimSpace(name)
	deployPipelineSlug = strings.ToLower(strings.TrimSpace(deployPipelineSlug))
	if slug == "" || name == "" {
		return Environment{}, fmt.Errorf("%w: slug and name required", identity.ErrInvalidInput)
	}
	e, err := scanEnvironment(s.pool.QueryRow(ctx, `
		INSERT INTO environments (project_id, slug, name, deploy_pipeline_slug, protected) VALUES ($1,$2,$3,$4,$5)
		RETURNING `+environmentColumns,
		projectID, slug, name, deployPipelineSlug, slices.Contains([]string{"production", "prod", "live"}, slug)))
	if err != nil && strings.Contains(err.Error(), "SQLSTATE 23505") {
		return Environment{}, identity.ErrConflict
	}
	return e, err
}

func (s *Service) ListEnvironments(ctx context.Context, projectID string) ([]Environment, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+environmentColumns+` FROM environments WHERE project_id = $1 ORDER BY slug`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Environment
	for rows.Next() {
		e, err := scanEnvironment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Service) SetEnvironmentProtection(ctx context.Context, projectID, envID string, protected bool, allowedRefs []string) (before, after Environment, err error) {
	refs := []string{}
	for _, ref := range allowedRefs {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		if _, err := path.Match(ref, ""); err != nil {
			return Environment{}, Environment{}, fmt.Errorf("%w: invalid allowed ref pattern %q", identity.ErrInvalidInput, ref)
		}
		refs = append(refs, ref)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Environment{}, Environment{}, err
	}
	defer tx.Rollback(ctx)
	before, err = scanEnvironment(tx.QueryRow(ctx, `SELECT `+environmentColumns+` FROM environments WHERE id::text = $1 AND project_id = $2 FOR UPDATE`, envID, projectID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Environment{}, Environment{}, identity.ErrNotFound
	}
	if err != nil {
		return Environment{}, Environment{}, err
	}
	after, err = scanEnvironment(tx.QueryRow(ctx, `
		UPDATE environments SET protected = $2, allowed_refs = $3 WHERE id = $1
		RETURNING `+environmentColumns, before.ID, protected, refs))
	if err != nil {
		return Environment{}, Environment{}, err
	}
	return before, after, tx.Commit(ctx)
}

func (s *Service) CreateRelease(ctx context.Context, orgID, projectID, actorID, version, title, notes, runID string, artifactIDs []string) (Release, error) {
	version = strings.TrimSpace(version)
	if version == "" {
		return Release{}, fmt.Errorf("%w: version required", identity.ErrInvalidInput)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Release{}, err
	}
	defer tx.Rollback(ctx)

	if runID != "" {
		var found int
		if err := tx.QueryRow(ctx, `
			SELECT 1 FROM pipeline_runs WHERE id::text = $1 AND project_id = $2
		`, runID, projectID).Scan(&found); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return Release{}, fmt.Errorf("%w: run not found", identity.ErrInvalidInput)
			}
			return Release{}, err
		}
	}
	if len(artifactIDs) > 0 {
		var count int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM artifacts WHERE id::text = ANY($1) AND project_id = $2
		`, artifactIDs, projectID).Scan(&count); err != nil {
			return Release{}, err
		}
		if count != len(artifactIDs) {
			return Release{}, fmt.Errorf("%w: artifact not found", identity.ErrInvalidInput)
		}
	}

	var rel Release
	err = tx.QueryRow(ctx, `
		INSERT INTO releases (project_id, organization_id, version, title, notes, run_id, created_by)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7)
		RETURNING id, project_id, organization_id, version, title, notes, COALESCE(run_id::text,''), created_at
	`, projectID, orgID, version, title, notes, runID, actorID).
		Scan(&rel.ID, &rel.ProjectID, &rel.OrganizationID, &rel.Version, &rel.Title, &rel.Notes, &rel.RunID, &rel.CreatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "SQLSTATE 23505") {
			return Release{}, identity.ErrConflict
		}
		return Release{}, err
	}
	for _, artifactID := range artifactIDs {
		if _, err := tx.Exec(ctx, `
			INSERT INTO release_artifacts (release_id, artifact_id) VALUES ($1,$2)
		`, rel.ID, artifactID); err != nil {
			return Release{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Release{}, err
	}
	return rel, nil
}

func (s *Service) ListReleases(ctx context.Context, projectID string) ([]Release, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, organization_id, version, title, notes, COALESCE(run_id::text,''), created_at
		FROM releases WHERE project_id = $1 ORDER BY created_at DESC LIMIT 100
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Release
	for rows.Next() {
		var r Release
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.OrganizationID, &r.Version, &r.Title, &r.Notes, &r.RunID, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) CreateDeployment(ctx context.Context, projectID, envID, releaseID, actorID string, protectedAuthority bool) (Deployment, string, error) {
	var deploySlug string
	var protected bool
	if err := s.pool.QueryRow(ctx, `
		SELECT deploy_pipeline_slug, protected FROM environments WHERE id::text = $1 AND project_id = $2
	`, envID, projectID).Scan(&deploySlug, &protected); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Deployment{}, "", fmt.Errorf("%w: environment not found", identity.ErrInvalidInput)
		}
		return Deployment{}, "", err
	}
	var authorizedSource bool
	if err := s.pool.QueryRow(ctx, `
		SELECT rel.run_id IS NULL OR COALESCE(src.protected_authorized AND
		       (cardinality(src.trigger_environment_ids) = 0 OR $3::uuid = ANY(src.trigger_environment_ids)), false)
		FROM releases rel LEFT JOIN pipeline_runs src ON src.id = rel.run_id AND src.project_id = rel.project_id
		WHERE rel.id::text = $1 AND rel.project_id = $2
	`, releaseID, projectID, envID).Scan(&authorizedSource); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Deployment{}, "", fmt.Errorf("%w: release not found", identity.ErrInvalidInput)
		}
		return Deployment{}, "", err
	}
	if protected && !protectedAuthority {
		return Deployment{}, "", fmt.Errorf("%w: environment is protected: deploying to it requires a role allowed to deploy", identity.ErrForbidden)
	}
	if protected && !authorizedSource {
		return Deployment{}, "", fmt.Errorf("%w: environment is protected: the release was not built by a run with authority over it", identity.ErrForbidden)
	}
	var d Deployment
	if deploySlug == "" {
		err := s.pool.QueryRow(ctx, `
			INSERT INTO deployments (project_id, environment_id, release_id, status, created_by, finished_at)
			VALUES ($1,$2,$3,'succeeded',$4,now())
			RETURNING id, project_id, environment_id, release_id, status, COALESCE(run_id::text,''), created_at, finished_at
		`, projectID, envID, releaseID, actorID).
			Scan(&d.ID, &d.ProjectID, &d.EnvironmentID, &d.ReleaseID, &d.Status, &d.RunID, &d.CreatedAt, &d.FinishedAt)
		return d, "", err
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO deployments (project_id, environment_id, release_id, status, created_by)
		VALUES ($1,$2,$3,'pending',$4)
		RETURNING id, project_id, environment_id, release_id, status, COALESCE(run_id::text,''), created_at, finished_at
	`, projectID, envID, releaseID, actorID).
		Scan(&d.ID, &d.ProjectID, &d.EnvironmentID, &d.ReleaseID, &d.Status, &d.RunID, &d.CreatedAt, &d.FinishedAt)
	if err != nil {
		return Deployment{}, "", err
	}
	return d, deploySlug, nil
}

func (s *Service) AttachDeploymentRun(ctx context.Context, deploymentID, runID string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE deployments SET run_id = $2, status = 'running' WHERE id = $1 AND status = 'pending'
	`, deploymentID, runID)
	return err
}

func (s *Service) SyncDeploymentStatuses(ctx context.Context) ([]DeploymentChange, error) {
	rows, err := s.pool.Query(ctx, `
		UPDATE deployments d SET
			status = CASE r.status WHEN 'succeeded' THEN 'succeeded' ELSE 'failed' END,
			finished_at = now()
		FROM pipeline_runs r
		JOIN projects p ON p.id = r.project_id
		WHERE d.run_id = r.id
		  AND d.status IN ('pending','running')
		  AND r.status IN ('succeeded','failed','canceled')
		RETURNING d.project_id::text, p.organization_id::text, d.status
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeploymentChange
	for rows.Next() {
		var c DeploymentChange
		if err := rows.Scan(&c.ProjectID, &c.OrganizationID, &c.Status); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) ListDeployments(ctx context.Context, projectID string) ([]Deployment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, environment_id, release_id, status, COALESCE(run_id::text,''), created_at, finished_at
		FROM deployments WHERE project_id = $1 ORDER BY created_at DESC LIMIT 100
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Deployment
	for rows.Next() {
		var d Deployment
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.EnvironmentID, &d.ReleaseID, &d.Status, &d.RunID, &d.CreatedAt, &d.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Service) GetRelease(ctx context.Context, projectID, releaseID string) (Release, error) {
	var r Release
	err := s.pool.QueryRow(ctx, `
		SELECT id, project_id, organization_id, version, title, notes, COALESCE(run_id::text,''), created_at
		FROM releases WHERE id = $1 AND project_id = $2
	`, releaseID, projectID).Scan(&r.ID, &r.ProjectID, &r.OrganizationID, &r.Version, &r.Title, &r.Notes, &r.RunID, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Release{}, identity.ErrNotFound
	}
	return r, err
}
