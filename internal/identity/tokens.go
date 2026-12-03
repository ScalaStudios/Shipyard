package identity

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/access"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/auth"
)

const (
	TokenKindLegacy      = "legacy"
	TokenKindFineGrained = "fine_grained"
	patPrefix            = "sy_pat_"
	patPrefixLen         = len(patPrefix) + 8
	MaxTokenLifetime     = 366 * 24 * time.Hour
)

type APIToken struct {
	ID             string     `json:"id"`
	UserID         string     `json:"user_id"`
	Name           string     `json:"name"`
	Description    string     `json:"description"`
	Kind           string     `json:"kind"`
	Prefix         string     `json:"prefix"`
	Scopes         []string   `json:"scopes"`
	Permissions    []string   `json:"permissions"`
	OrgIDs         []string   `json:"organization_ids"`
	ProjectIDs     []string   `json:"project_ids"`
	AllProjects    bool       `json:"all_projects"`
	EnvironmentIDs []string   `json:"environment_ids"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      *time.Time `json:"expires_at"`
	LastUsedAt     *time.Time `json:"last_used_at"`
	LastUsedIP     string     `json:"last_used_ip"`
	RevokedAt      *time.Time `json:"revoked_at"`
	RotatedFrom    *string    `json:"rotated_from"`
	hash           string
}

func (t APIToken) Legacy() bool { return t.Kind == TokenKindLegacy }

func (t APIToken) Allows(p access.Permission) bool {
	return !t.Legacy() && access.Has(t.Permissions, p)
}

func (t APIToken) AllowsOrg(orgID string) bool {
	return t.Legacy() || slices.Contains(t.OrgIDs, orgID)
}

func (t APIToken) AllowsProject(orgID, projectID string) bool {
	if t.Legacy() {
		return true
	}
	if !slices.Contains(t.OrgIDs, orgID) {
		return false
	}
	return t.AllProjects || slices.Contains(t.ProjectIDs, projectID)
}

func (t APIToken) AllowsEnvironment(envID string) bool {
	return t.Legacy() || len(t.EnvironmentIDs) == 0 || slices.Contains(t.EnvironmentIDs, envID)
}

type FineGrainedInput struct {
	UserID         string
	CreatedBy      string
	Name           string
	Description    string
	Permissions    []string
	OrgIDs         []string
	ProjectIDs     []string
	AllProjects    bool
	EnvironmentIDs []string
	ExpiresAt      time.Time
	RotatedFrom    string
}

const tokenColumns = `t.id, t.user_id, t.name, t.description, t.kind, t.token_prefix, t.scopes, t.permissions,
	t.organization_ids::text[], t.project_ids::text[], t.all_projects, t.environment_ids::text[],
	t.created_at, t.expires_at, t.last_used_at, COALESCE(host(t.last_used_ip), ''), t.revoked_at, t.rotated_from::text, t.token_hash`

func scanToken(row pgx.Row) (APIToken, error) {
	var t APIToken
	err := row.Scan(&t.ID, &t.UserID, &t.Name, &t.Description, &t.Kind, &t.Prefix, &t.Scopes, &t.Permissions,
		&t.OrgIDs, &t.ProjectIDs, &t.AllProjects, &t.EnvironmentIDs,
		&t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.LastUsedIP, &t.RevokedAt, &t.RotatedFrom, &t.hash)
	return t, err
}

func (s *Service) CreateAPIToken(ctx context.Context, userID, name string, ttl *time.Duration, scopes []string) (plain string, prefix string, expiresAt *time.Time, err error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", "", nil, fmt.Errorf("%w: name is required", ErrInvalidInput)
	}
	plain, err = auth.NewToken(32)
	if err != nil {
		return "", "", nil, err
	}
	prefix = auth.TokenPrefix(plain)
	var exp any
	if ttl != nil {
		t := time.Now().UTC().Add(*ttl)
		expiresAt = &t
		exp = t
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO api_tokens (user_id, name, token_prefix, token_hash, expires_at, scopes, kind)
		VALUES ($1, $2, $3, $4, $5, $6, 'legacy')
	`, userID, name, prefix, auth.HashToken(plain), exp, normalizeScopes(scopes))
	return plain, prefix, expiresAt, err
}

func (s *Service) CreateFineGrainedToken(ctx context.Context, in FineGrainedInput) (APIToken, string, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 {
		return APIToken{}, "", fmt.Errorf("%w: name must be 1 to 120 characters", ErrInvalidInput)
	}
	if len(in.Description) > 500 {
		return APIToken{}, "", fmt.Errorf("%w: description is limited to 500 characters", ErrInvalidInput)
	}
	perms := normalizeScopes(in.Permissions)
	if len(perms) == 0 {
		return APIToken{}, "", fmt.Errorf("%w: select at least one permission", ErrInvalidInput)
	}
	for _, p := range perms {
		if !access.Known(access.Permission(p)) {
			return APIToken{}, "", fmt.Errorf("%w: unknown permission %s", ErrInvalidInput, p)
		}
	}
	if len(in.OrgIDs) == 0 {
		return APIToken{}, "", fmt.Errorf("%w: select at least one organization", ErrInvalidInput)
	}
	if !in.AllProjects && len(in.ProjectIDs) == 0 {
		return APIToken{}, "", fmt.Errorf("%w: select projects or grant all projects explicitly", ErrInvalidInput)
	}
	if in.AllProjects {
		in.ProjectIDs = nil
	}
	now := time.Now().UTC()
	if !in.ExpiresAt.After(now) {
		return APIToken{}, "", fmt.Errorf("%w: expiration must be in the future", ErrInvalidInput)
	}
	if in.ExpiresAt.Sub(now) > MaxTokenLifetime {
		return APIToken{}, "", fmt.Errorf("%w: expiration is limited to one year", ErrInvalidInput)
	}
	secret, err := auth.NewToken(32)
	if err != nil {
		return APIToken{}, "", err
	}
	plain := patPrefix + secret
	var rotated any
	if in.RotatedFrom != "" {
		rotated = in.RotatedFrom
	}
	var createdBy any
	if in.CreatedBy != "" {
		createdBy = in.CreatedBy
	}
	tok, err := scanToken(s.pool.QueryRow(ctx, `
		INSERT INTO api_tokens AS t (user_id, name, description, kind, token_prefix, token_hash, permissions,
			organization_ids, project_ids, all_projects, environment_ids, expires_at, rotated_from, created_by)
		VALUES ($1, $2, $3, 'fine_grained', $4, $5, $6, $7::uuid[], $8::uuid[], $9, $10::uuid[], $11, $12, $13)
		RETURNING `+tokenColumns,
		in.UserID, in.Name, strings.TrimSpace(in.Description), plain[:patPrefixLen], auth.HashToken(plain), perms,
		nonNil(in.OrgIDs), nonNil(in.ProjectIDs), in.AllProjects, nonNil(in.EnvironmentIDs), in.ExpiresAt.UTC(), rotated, createdBy))
	if err != nil {
		if isUniqueViolation(err) {
			return APIToken{}, "", ErrConflict
		}
		return APIToken{}, "", err
	}
	return tok, plain, nil
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func (s *Service) ResolveAPIToken(ctx context.Context, plain, ip string) (User, APIToken, error) {
	if len(plain) < 16 {
		return User{}, APIToken{}, ErrUnauthorized
	}
	prefixes := []string{auth.TokenPrefix(plain)}
	if strings.HasPrefix(plain, patPrefix) && len(plain) > patPrefixLen {
		prefixes = []string{plain[:patPrefixLen]}
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+tokenColumns+`, u.id, u.username, u.email, u.display_name, u.is_active, u.is_admin, u.created_at
		FROM api_tokens t
		JOIN users u ON u.id = t.user_id
		WHERE t.token_prefix = ANY($1)
		  AND t.revoked_at IS NULL
		  AND (t.expires_at IS NULL OR t.expires_at > now())
		  AND u.is_active = TRUE
	`, prefixes)
	if err != nil {
		return User{}, APIToken{}, err
	}
	defer rows.Close()
	want := []byte(auth.HashToken(plain))
	var (
		match User
		tok   APIToken
		found bool
	)
	for rows.Next() {
		var t APIToken
		var u User
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &t.Description, &t.Kind, &t.Prefix, &t.Scopes, &t.Permissions,
			&t.OrgIDs, &t.ProjectIDs, &t.AllProjects, &t.EnvironmentIDs,
			&t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.LastUsedIP, &t.RevokedAt, &t.RotatedFrom, &t.hash,
			&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.IsActive, &u.IsAdmin, &u.CreatedAt); err != nil {
			return User{}, APIToken{}, err
		}
		if subtle.ConstantTimeCompare([]byte(t.hash), want) == 1 && !found {
			match, tok, found = u, t, true
		}
	}
	if err := rows.Err(); err != nil {
		return User{}, APIToken{}, err
	}
	if !found {
		return User{}, APIToken{}, ErrUnauthorized
	}
	var addr any
	if a, err := netip.ParseAddr(ip); err == nil {
		addr = a.String()
	}
	_, _ = s.pool.Exec(ctx, `UPDATE api_tokens SET last_used_at = now(), last_used_ip = COALESCE($2::inet, last_used_ip) WHERE id = $1`, tok.ID, addr)
	return match, tok, nil
}

func (s *Service) UserFromAPIToken(ctx context.Context, plain string) (User, []string, error) {
	u, t, err := s.ResolveAPIToken(ctx, plain, "")
	if err != nil {
		return User{}, nil, err
	}
	if t.Legacy() {
		return u, t.Scopes, nil
	}
	return u, t.Permissions, nil
}

func (s *Service) ListAPITokens(ctx context.Context, userID string, includeRevoked bool) ([]APIToken, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+tokenColumns+`
		FROM api_tokens t
		WHERE t.user_id = $1 AND ($2 OR t.revoked_at IS NULL)
		ORDER BY t.revoked_at IS NOT NULL, t.created_at DESC
	`, userID, includeRevoked)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIToken{}
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Service) GetAPIToken(ctx context.Context, userID, tokenID string) (APIToken, error) {
	t, err := scanToken(s.pool.QueryRow(ctx, `SELECT `+tokenColumns+` FROM api_tokens t WHERE t.id::text = $1 AND t.user_id = $2`, tokenID, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return APIToken{}, ErrNotFound
	}
	return t, err
}

func (s *Service) UpdateAPIToken(ctx context.Context, userID, tokenID, name, description string) (APIToken, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 120 || len(description) > 500 {
		return APIToken{}, fmt.Errorf("%w: name must be 1 to 120 characters and description at most 500", ErrInvalidInput)
	}
	t, err := scanToken(s.pool.QueryRow(ctx, `
		UPDATE api_tokens AS t SET name = $3, description = $4
		WHERE t.id::text = $1 AND t.user_id = $2 AND t.revoked_at IS NULL
		RETURNING `+tokenColumns, tokenID, userID, name, strings.TrimSpace(description)))
	if errors.Is(err, pgx.ErrNoRows) {
		return APIToken{}, ErrNotFound
	}
	return t, err
}

func (s *Service) RevokeAPIToken(ctx context.Context, userID, tokenID, reason string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE api_tokens SET revoked_at = now(), revoked_reason = $3
		WHERE id::text = $1 AND user_id = $2 AND revoked_at IS NULL
	`, tokenID, userID, reason)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
