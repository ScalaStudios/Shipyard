package identity

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/auth"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrConflict       = errors.New("conflict")
	ErrUnauthorized   = errors.New("unauthorized")
	ErrInvalidInput   = errors.New("invalid input")
	ErrForbidden      = errors.New("forbidden")
)

func IsUUID(s string) bool {
	var u pgtype.UUID
	return u.Scan(s) == nil
}

const (
	ScopeRegistryRead  = "registry:read"
	ScopeRegistryWrite = "registry:write"
)

func ScopeAllows(tokenScopes []string, required string) bool {
	if len(tokenScopes) == 0 {
		return true
	}
	for _, sc := range tokenScopes {
		if sc == required {
			return true
		}
		if required == ScopeRegistryRead && sc == ScopeRegistryWrite {
			return true
		}
	}
	return false
}

func normalizeScopes(scopes []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, sc := range scopes {
		sc = strings.TrimSpace(sc)
		if sc == "" || seen[sc] {
			continue
		}
		seen[sc] = true
		out = append(out, sc)
	}
	return out
}

type User struct {
	ID          string    `json:"id"`
	Username    string    `json:"username"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	IsActive    bool      `json:"is_active"`
	IsAdmin     bool      `json:"is_admin"`
	CreatedAt   time.Time `json:"created_at"`
}

type Service struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) UserCount(ctx context.Context) (int64, error) {
	var n int64
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Service) CreateUser(ctx context.Context, username, email, displayName, password string) (User, error) {
	return s.createUser(ctx, username, email, displayName, password, true)
}

func (s *Service) createUser(ctx context.Context, username, email, displayName, password string, bootstrapAdmin bool) (User, error) {
	username = strings.TrimSpace(username)
	email = strings.TrimSpace(strings.ToLower(email))
	displayName = strings.TrimSpace(displayName)
	if username == "" || email == "" {
		return User{}, fmt.Errorf("%w: username and email are required", ErrInvalidInput)
	}
	if strings.Contains(username, "@") {
		return User{}, fmt.Errorf("%w: username cannot contain @", ErrInvalidInput)
	}
	if displayName == "" {
		displayName = username
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return User{}, err
	}

	var u User
	err = s.pool.QueryRow(ctx, `
		INSERT INTO users (username, email, display_name, password_hash, is_admin)
		VALUES ($1, $2, $3, $4, $5 AND NOT EXISTS (SELECT 1 FROM users))
		RETURNING id, username, email, display_name, is_active, is_admin, created_at
	`, username, email, displayName, hash, bootstrapAdmin).Scan(&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.IsActive, &u.IsAdmin, &u.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return User{}, ErrConflict
		}
		return User{}, err
	}
	return u, nil
}

func (s *Service) Authenticate(ctx context.Context, login, password string) (User, error) {
	login = strings.TrimSpace(login)
	var (
		u    User
		hash string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT id, username, email, display_name, is_active, is_admin, created_at, password_hash
		FROM users
		WHERE `+loginMatch(login)+` AND service_account_org_id IS NULL
	`, login).Scan(&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.IsActive, &u.IsAdmin, &u.CreatedAt, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUnauthorized
	}
	if err != nil {
		return User{}, err
	}
	if !u.IsActive {
		return User{}, ErrUnauthorized
	}
	ok, err := auth.VerifyPassword(hash, password)
	if err != nil {
		return User{}, err
	}
	if !ok {
		return User{}, ErrUnauthorized
	}
	return u, nil
}

func (s *Service) GetUserByEmail(ctx context.Context, email string) (User, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	var u User
	err := s.pool.QueryRow(ctx, `
		SELECT id, username, email, display_name, is_active, is_admin, created_at
		FROM users WHERE lower(email) = $1
	`, email).Scan(&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.IsActive, &u.IsAdmin, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

func loginMatch(login string) string {
	if strings.Contains(login, "@") {
		return "lower(email) = lower($1)"
	}
	return "lower(username) = lower($1)"
}

func (s *Service) FindUser(ctx context.Context, orgID, login string) (User, error) {
	login = strings.TrimSpace(login)
	var u User
	err := s.pool.QueryRow(ctx, `
		SELECT id, username, email, display_name, is_active, is_admin, created_at
		FROM users
		WHERE `+loginMatch(login)+` AND (service_account_org_id IS NULL OR service_account_org_id::text = $2)
	`, login, orgID).Scan(&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.IsActive, &u.IsAdmin, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

func (s *Service) EnsureOIDCUser(ctx context.Context, provider, issuer, subject, username, email, displayName string, emailVerified bool) (User, bool, error) {
	if subject == "" {
		return User{}, false, fmt.Errorf("%w: identity provider returned no subject", ErrInvalidInput)
	}
	var (
		u          User
		identityID string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT i.id, u.id, u.username, u.email, u.display_name, u.is_active, u.is_admin, u.created_at
		FROM user_identities i
		JOIN users u ON u.id = i.user_id
		WHERE i.provider = $1 AND i.issuer IN ($2, '') AND i.subject = $3
	`, provider, issuer, subject).Scan(&identityID, &u.ID, &u.Username, &u.Email, &u.DisplayName, &u.IsActive, &u.IsAdmin, &u.CreatedAt)
	if err == nil {
		if !u.IsActive {
			return User{}, false, ErrUnauthorized
		}
		_, err = s.pool.Exec(ctx, `UPDATE user_identities SET issuer = $2 WHERE id = $1 AND issuer = ''`, identityID, issuer)
		return u, false, err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return User{}, false, err
	}

	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return User{}, false, fmt.Errorf("%w: username and email are required", ErrInvalidInput)
	}
	if !emailVerified {
		return User{}, false, fmt.Errorf("%w: your identity provider did not confirm your email address", ErrForbidden)
	}
	if _, err := s.GetUserByEmail(ctx, email); err == nil {
		return User{}, false, fmt.Errorf("%w: an account with this email already exists; sign in to it and link this provider", ErrConflict)
	} else if !errors.Is(err, ErrNotFound) {
		return User{}, false, err
	}
	password, err := auth.NewToken(24)
	if err != nil {
		return User{}, false, err
	}
	u, err = s.createUser(ctx, username, email, displayName, password, false)
	if err != nil {
		return User{}, false, err
	}
	if err := s.LinkIdentity(ctx, u.ID, provider, issuer, subject); err != nil {
		return User{}, false, err
	}
	return u, true, nil
}

type LinkedIdentity struct {
	Provider  string    `json:"provider"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Service) ListIdentities(ctx context.Context, userID string) ([]LinkedIdentity, error) {
	rows, err := s.pool.Query(ctx, `SELECT provider, created_at FROM user_identities WHERE user_id = $1 ORDER BY provider, created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LinkedIdentity{}
	for rows.Next() {
		var li LinkedIdentity
		if err := rows.Scan(&li.Provider, &li.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, li)
	}
	return out, rows.Err()
}

func (s *Service) LinkIdentity(ctx context.Context, userID, provider, issuer, subject string) error {
	if subject == "" {
		return fmt.Errorf("%w: identity provider returned no subject", ErrInvalidInput)
	}
	var owner string
	err := s.pool.QueryRow(ctx, `
		SELECT user_id::text FROM user_identities
		WHERE provider = $1 AND issuer IN ($2, '') AND subject = $3
	`, provider, issuer, subject).Scan(&owner)
	if err == nil {
		if owner != userID {
			return ErrConflict
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO user_identities (user_id, provider, issuer, subject)
		VALUES ($1, $2, $3, $4)
	`, userID, provider, issuer, subject)
	if err != nil && isUniqueViolation(err) {
		return ErrConflict
	}
	return err
}

func (s *Service) CreateSession(ctx context.Context, userID string, ttl time.Duration, ip, userAgent string) (token string, expiresAt time.Time, err error) {
	token, err = auth.NewToken(32)
	if err != nil {
		return "", time.Time{}, err
	}
	expiresAt = time.Now().UTC().Add(ttl)
	var addr any
	if a, perr := netip.ParseAddr(ip); perr == nil {
		addr = a.String()
	}
	if len(userAgent) > 400 {
		userAgent = userAgent[:400]
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO sessions (user_id, token_hash, expires_at, ip, user_agent)
		VALUES ($1, $2, $3, $4, $5)
	`, userID, auth.HashToken(token), expiresAt, addr, userAgent)
	return token, expiresAt, err
}

type Session struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
	Current   bool      `json:"current"`
}

func (s *Service) ListSessions(ctx context.Context, userID, currentToken string) ([]Session, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, created_at, expires_at, COALESCE(host(ip), ''), user_agent, token_hash = $2
		FROM sessions
		WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > now()
		ORDER BY created_at DESC
	`, userID, auth.HashToken(currentToken))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		var item Session
		if err := rows.Scan(&item.ID, &item.CreatedAt, &item.ExpiresAt, &item.IP, &item.UserAgent, &item.Current); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) RevokeSessionByID(ctx context.Context, userID, sessionID string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE id::text = $1 AND user_id = $2 AND revoked_at IS NULL`, sessionID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) UserFromSession(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, ErrUnauthorized
	}
	var u User
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.email, u.display_name, u.is_active, u.is_admin, u.created_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1
		  AND s.revoked_at IS NULL
		  AND s.expires_at > now()
		  AND u.is_active = TRUE
	`, auth.HashToken(token)).Scan(&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.IsActive, &u.IsAdmin, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUnauthorized
	}
	return u, err
}

func (s *Service) RevokeSession(ctx context.Context, token string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = now()
		WHERE token_hash = $1 AND revoked_at IS NULL
	`, auth.HashToken(token))
	return err
}

func isUniqueViolation(err error) bool {
	return strings.Contains(err.Error(), "SQLSTATE 23505")
}
