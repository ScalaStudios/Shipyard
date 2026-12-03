package identity

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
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
	username = strings.TrimSpace(username)
	email = strings.TrimSpace(strings.ToLower(email))
	displayName = strings.TrimSpace(displayName)
	if username == "" || email == "" {
		return User{}, fmt.Errorf("%w: username and email are required", ErrInvalidInput)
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
		VALUES ($1, $2, $3, $4, NOT EXISTS (SELECT 1 FROM users))
		RETURNING id, username, email, display_name, is_active, is_admin, created_at
	`, username, email, displayName, hash).Scan(&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.IsActive, &u.IsAdmin, &u.CreatedAt)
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
		WHERE (lower(username) = lower($1) OR lower(email) = lower($1)) AND service_account_org_id IS NULL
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

func (s *Service) FindUser(ctx context.Context, login string) (User, error) {
	login = strings.TrimSpace(login)
	var u User
	err := s.pool.QueryRow(ctx, `
		SELECT id, username, email, display_name, is_active, is_admin, created_at
		FROM users
		WHERE lower(username) = lower($1) OR lower(email) = lower($1)
	`, login).Scan(&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.IsActive, &u.IsAdmin, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

func (s *Service) EnsureOIDCUser(ctx context.Context, provider, subject, username, email, displayName string, emailVerified bool) (User, error) {
	if subject != "" {
		var u User
		err := s.pool.QueryRow(ctx, `
			SELECT u.id, u.username, u.email, u.display_name, u.is_active, u.is_admin, u.created_at
			FROM user_identities i
			JOIN users u ON u.id = i.user_id
			WHERE i.provider = $1 AND i.subject = $2 AND u.is_active
		`, provider, subject).Scan(&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.IsActive, &u.IsAdmin, &u.CreatedAt)
		if err == nil {
			return u, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return User{}, err
		}
	}

	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return User{}, fmt.Errorf("%w: username and email are required", ErrInvalidInput)
	}

	if existing, err := s.GetUserByEmail(ctx, email); err == nil {
		if !emailVerified {
			return User{}, fmt.Errorf("%w: this email is already registered; sign in with your password or a verified provider", ErrForbidden)
		}
		if subject != "" {
			if err := s.linkIdentity(ctx, existing.ID, provider, subject); err != nil {
				return User{}, err
			}
		}
		return existing, nil
	} else if !errors.Is(err, ErrNotFound) {
		return User{}, err
	}

	if !emailVerified {
		return User{}, fmt.Errorf("%w: your identity provider did not confirm your email address", ErrForbidden)
	}
	password, err := auth.NewToken(24)
	if err != nil {
		return User{}, err
	}
	u, err := s.CreateUser(ctx, username, email, displayName, password)
	if err != nil {
		return User{}, err
	}
	if subject != "" {
		if err := s.linkIdentity(ctx, u.ID, provider, subject); err != nil {
			return User{}, err
		}
	}
	return u, nil
}

func (s *Service) linkIdentity(ctx context.Context, userID, provider, subject string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO user_identities (user_id, provider, subject)
		VALUES ($1, $2, $3)
		ON CONFLICT (provider, subject) DO NOTHING
	`, userID, provider, subject)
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
