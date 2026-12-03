package scm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/egress"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/secrets"
)

type Connection struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organization_id"`
	ProjectID      string    `json:"project_id"`
	Provider       string    `json:"provider"`
	Name           string    `json:"name"`
	BaseURL        string    `json:"base_url"`
	RepoOwner      string    `json:"repo_owner"`
	RepoName       string    `json:"repo_name"`
	BotUsername    string    `json:"bot_username"`
	PipelineSlug   string    `json:"pipeline_slug"`
	Enabled        bool      `json:"enabled"`
	HasToken       bool      `json:"has_token"`
	HasSecret      bool      `json:"has_webhook_secret"`
	InstallationID string    `json:"installation_id,omitempty"`
	CreatedBy      string    `json:"created_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	AccessToken    string    `json:"-"`
	WebhookSecret  string    `json:"-"`
}

type Service struct {
	pool              *pgxpool.Pool
	secrets           *secrets.Box
	installationToken func(ctx context.Context, installationID string) (string, error)
}

func New(pool *pgxpool.Pool, box *secrets.Box) *Service {
	return &Service{pool: pool, secrets: box}
}

type CreateInput struct {
	OrganizationID string
	ProjectID      string
	Provider       string
	Name           string
	BaseURL        string
	RepoOwner      string
	RepoName       string
	AccessToken    string
	InstallationID string
	BotUsername    string
	WebhookSecret  string
	PipelineSlug   string
	ActorID        string
}

func (s *Service) Create(ctx context.Context, in CreateInput) (Connection, error) {
	provider := NormalizeProvider(in.Provider)
	if !ValidProvider(provider) {
		return Connection{}, fmt.Errorf("%w: unknown provider", identity.ErrInvalidInput)
	}
	name := strings.ToLower(strings.TrimSpace(in.Name))
	if name == "" {
		return Connection{}, fmt.Errorf("%w: name required", identity.ErrInvalidInput)
	}
	base := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	if base == "" {
		base = DefaultBaseURL(provider)
	}
	if base == "" {
		return Connection{}, fmt.Errorf("%w: base_url required", identity.ErrInvalidInput)
	}
	if err := egress.Forge.CheckURL(ctx, base); err != nil {
		return Connection{}, fmt.Errorf("%w: base_url %w", identity.ErrInvalidInput, err)
	}
	bot := strings.TrimSpace(in.BotUsername)
	if bot == "" {
		bot = "shipyard[bot]"
	}
	webhookSecret := strings.TrimSpace(in.WebhookSecret)
	if webhookSecret == "" {
		generated, err := randomSecret(24)
		if err != nil {
			return Connection{}, err
		}
		webhookSecret = generated
	}
	sealedToken, err := s.secrets.SealString(in.AccessToken)
	if err != nil {
		return Connection{}, err
	}
	sealedSecret, err := s.secrets.SealString(webhookSecret)
	if err != nil {
		return Connection{}, err
	}
	var c Connection
	err = s.pool.QueryRow(ctx, `
		INSERT INTO scm_connections (
			organization_id, project_id, provider, name, base_url, repo_owner, repo_name,
			access_token, bot_username, webhook_secret, pipeline_slug, created_by, installation_id
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		RETURNING id, organization_id, project_id, provider, name, base_url, repo_owner, repo_name,
		          bot_username, pipeline_slug, enabled, created_at, updated_at,
		          access_token <> '', webhook_secret <> '', COALESCE(created_by::text,'')
	`, in.OrganizationID, in.ProjectID, provider, name, base, strings.TrimSpace(in.RepoOwner),
		strings.TrimSpace(in.RepoName), sealedToken, bot, sealedSecret, strings.TrimSpace(in.PipelineSlug), nullIfEmpty(in.ActorID),
		strings.TrimSpace(in.InstallationID),
	).Scan(
		&c.ID, &c.OrganizationID, &c.ProjectID, &c.Provider, &c.Name, &c.BaseURL, &c.RepoOwner, &c.RepoName,
		&c.BotUsername, &c.PipelineSlug, &c.Enabled, &c.CreatedAt, &c.UpdatedAt, &c.HasToken, &c.HasSecret, &c.CreatedBy,
	)
	if err != nil && strings.Contains(err.Error(), "SQLSTATE 23505") {
		return Connection{}, identity.ErrConflict
	}
	if err != nil {
		return Connection{}, err
	}
	c.WebhookSecret = webhookSecret
	return c, nil
}

func (s *Service) List(ctx context.Context, projectID string) ([]Connection, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, organization_id, project_id, provider, name, base_url, repo_owner, repo_name,
		       bot_username, pipeline_slug, enabled, created_at, updated_at,
		       access_token <> '' OR installation_id <> '', webhook_secret <> '', installation_id
		FROM scm_connections WHERE project_id = $1 ORDER BY name
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Connection
	for rows.Next() {
		var c Connection
		if err := rows.Scan(
			&c.ID, &c.OrganizationID, &c.ProjectID, &c.Provider, &c.Name, &c.BaseURL, &c.RepoOwner, &c.RepoName,
			&c.BotUsername, &c.PipelineSlug, &c.Enabled, &c.CreatedAt, &c.UpdatedAt, &c.HasToken, &c.HasSecret,
			&c.InstallationID,
		); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) Get(ctx context.Context, projectID, id string) (Connection, error) {
	var c Connection
	err := s.pool.QueryRow(ctx, `
		SELECT id, organization_id, project_id, provider, name, base_url, repo_owner, repo_name,
		       access_token, webhook_secret, bot_username, pipeline_slug, enabled, created_at, updated_at,
		       access_token <> '', webhook_secret <> '', COALESCE(created_by::text,''), installation_id
		FROM scm_connections WHERE project_id = $1 AND id = $2
	`, projectID, id).Scan(
		&c.ID, &c.OrganizationID, &c.ProjectID, &c.Provider, &c.Name, &c.BaseURL, &c.RepoOwner, &c.RepoName,
		&c.AccessToken, &c.WebhookSecret, &c.BotUsername, &c.PipelineSlug, &c.Enabled, &c.CreatedAt, &c.UpdatedAt,
		&c.HasToken, &c.HasSecret, &c.CreatedBy, &c.InstallationID,
	)
	if err == pgx.ErrNoRows {
		return Connection{}, identity.ErrNotFound
	}
	if err != nil {
		return Connection{}, err
	}
	return c, s.openConnection(&c)
}

func (s *Service) GetByID(ctx context.Context, id string) (Connection, error) {
	var c Connection
	err := s.pool.QueryRow(ctx, `
		SELECT id, organization_id, project_id, provider, name, base_url, repo_owner, repo_name,
		       access_token, webhook_secret, bot_username, pipeline_slug, enabled, created_at, updated_at,
		       access_token <> '', webhook_secret <> '', COALESCE(created_by::text,''), installation_id
		FROM scm_connections WHERE id = $1
	`, id).Scan(
		&c.ID, &c.OrganizationID, &c.ProjectID, &c.Provider, &c.Name, &c.BaseURL, &c.RepoOwner, &c.RepoName,
		&c.AccessToken, &c.WebhookSecret, &c.BotUsername, &c.PipelineSlug, &c.Enabled, &c.CreatedAt, &c.UpdatedAt,
		&c.HasToken, &c.HasSecret, &c.CreatedBy, &c.InstallationID,
	)
	if err == pgx.ErrNoRows {
		return Connection{}, identity.ErrNotFound
	}
	if err != nil {
		return Connection{}, err
	}
	return c, s.openConnection(&c)
}

func (s *Service) FindForWebhook(ctx context.Context, provider, connectionID, repoOwner, repoName string) ([]Connection, error) {
	if connectionID != "" && !identity.IsUUID(connectionID) {
		return nil, nil
	}
	if connectionID == "" && (repoOwner == "" || repoName == "") {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, organization_id, project_id, provider, installation_id, webhook_secret
		FROM scm_connections
		WHERE id = $1
		   OR ($1 IS NULL AND enabled AND provider = $2 AND lower(repo_owner) = lower($3) AND lower(repo_name) = lower($4))
		ORDER BY created_at ASC LIMIT 25
	`, nullIfEmpty(connectionID), NormalizeProvider(provider), repoOwner, repoName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Connection
	for rows.Next() {
		var c Connection
		if err := rows.Scan(&c.ID, &c.OrganizationID, &c.ProjectID, &c.Provider, &c.InstallationID, &c.WebhookSecret); err != nil {
			return nil, err
		}
		c.WebhookSecret, _ = s.secrets.OpenString(c.WebhookSecret)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) RotateWebhookSecret(ctx context.Context, projectID, id string) (Connection, error) {
	if !identity.IsUUID(id) {
		return Connection{}, identity.ErrNotFound
	}
	secret, err := randomSecret(24)
	if err != nil {
		return Connection{}, err
	}
	sealed, err := s.secrets.SealString(secret)
	if err != nil {
		return Connection{}, err
	}
	c := Connection{ID: id, ProjectID: projectID, WebhookSecret: secret}
	err = s.pool.QueryRow(ctx, `
		UPDATE scm_connections SET webhook_secret = $3, updated_at = now() WHERE project_id = $1 AND id = $2
		RETURNING provider
	`, projectID, id, sealed).Scan(&c.Provider)
	if err == pgx.ErrNoRows {
		return Connection{}, identity.ErrNotFound
	}
	return c, err
}

func (s *Service) Delete(ctx context.Context, projectID, id string) error {
	ct, err := s.pool.Exec(ctx, `DELETE FROM scm_connections WHERE project_id = $1 AND id = $2`, projectID, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return identity.ErrNotFound
	}
	return nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Service) openConnection(c *Connection) error {
	secret, err := s.secrets.OpenString(c.WebhookSecret)
	if err != nil {
		return fmt.Errorf("decrypt connection %s webhook secret: %w", c.Name, err)
	}
	c.WebhookSecret = secret
	if c.InstallationID != "" {
		if s.installationToken == nil {
			return fmt.Errorf("github app is not configured on this instance")
		}
		minted, err := s.installationToken(context.Background(), c.InstallationID)
		if err != nil {
			return fmt.Errorf("mint installation token for %s: %w", c.Name, err)
		}
		c.AccessToken = minted
		c.HasToken = true
		return nil
	}
	token, err := s.secrets.OpenString(c.AccessToken)
	if err != nil {
		return fmt.Errorf("decrypt connection %s token: %w", c.Name, err)
	}
	c.AccessToken = token
	return nil
}
