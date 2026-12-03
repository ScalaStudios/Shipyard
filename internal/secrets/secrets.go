package secrets

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
)

type Box struct {
	pool *pgxpool.Pool
	gcm  cipher.AEAD
}

func New(pool *pgxpool.Pool, keyB64 string) (*Box, error) {
	if keyB64 == "" {
		keyB64 = os.Getenv("SHIPYARD_SECRETS_KEY")
	}
	if keyB64 == "" {
		return nil, fmt.Errorf("SHIPYARD_SECRETS_KEY is required for secrets")
	}
	raw, err := base64.StdEncoding.DecodeString(keyB64)
	if err != nil || len(raw) != 32 {
		return nil, fmt.Errorf("SHIPYARD_SECRETS_KEY must be base64-encoded 32 bytes")
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{pool: pool, gcm: gcm}, nil
}

const sealPrefix = "enc:v1:"

var ErrNotConfigured = errors.New("secrets encryption is not configured: set SHIPYARD_SECRETS_KEY")

func (b *Box) SealString(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if b == nil {
		return "", ErrNotConfigured
	}
	nonce := make([]byte, b.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := b.gcm.Seal(nonce, nonce, []byte(plain), nil)
	return sealPrefix + base64.StdEncoding.EncodeToString(ct), nil
}

func (b *Box) OpenString(stored string) (string, error) {
	if !strings.HasPrefix(stored, sealPrefix) {
		return stored, nil
	}
	if b == nil {
		return "", ErrNotConfigured
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, sealPrefix))
	if err != nil {
		return "", err
	}
	if len(raw) < b.gcm.NonceSize() {
		return "", errors.New("sealed value is truncated")
	}
	nonce := raw[:b.gcm.NonceSize()]
	plain, err := b.gcm.Open(nil, nonce, raw[b.gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

type SecretMeta struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Scope  string `json:"scope"`
}

func (b *Box) Put(ctx context.Context, orgID, projectID, envID, actorID, name, value string) (SecretMeta, error) {
	name = strings.TrimSpace(name)
	if name == "" || value == "" {
		return SecretMeta{}, fmt.Errorf("%w: name and value required", identity.ErrInvalidInput)
	}
	nonce := make([]byte, b.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return SecretMeta{}, err
	}
	ct := b.gcm.Seal(nil, nonce, []byte(value), nil)
	var id string
	err := b.pool.QueryRow(ctx, `
		INSERT INTO secrets (organization_id, project_id, environment_id, name, ciphertext, nonce, created_by)
		VALUES (NULLIF($1,'')::uuid,
		        COALESCE(NULLIF($2,'')::uuid, (SELECT project_id FROM environments WHERE id = NULLIF($3,'')::uuid)),
		        NULLIF($3,'')::uuid, $4, $5, $6, $7)
		RETURNING id
	`, orgID, projectID, envID, name, ct, nonce, actorID).Scan(&id)
	if err != nil {
		if strings.Contains(err.Error(), "SQLSTATE 23505") {
			return SecretMeta{}, identity.ErrConflict
		}
		return SecretMeta{}, err
	}
	return SecretMeta{ID: id, Name: name, Scope: scopeOf(orgID, projectID, envID)}, nil
}

func (b *Box) GetValue(ctx context.Context, secretID string) (string, error) {
	var ct, nonce []byte
	err := b.pool.QueryRow(ctx, `SELECT ciphertext, nonce FROM secrets WHERE id = $1`, secretID).Scan(&ct, &nonce)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", identity.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	pt, err := b.gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

func (b *Box) Release(ctx context.Context, orgID, projectID, environmentID string, declared []string) (map[string]string, []string, error) {
	if len(declared) == 0 {
		return nil, nil, nil
	}
	rows, err := b.pool.Query(ctx, `
		SELECT id, name, ciphertext, nonce FROM secrets
		WHERE organization_id = $1::uuid
		  AND (scope = 'organization'
		       OR (scope = 'project' AND project_id = $2::uuid)
		       OR (scope = 'environment' AND project_id = $2::uuid AND environment_id = NULLIF($3,'')::uuid))
		ORDER BY CASE scope WHEN 'organization' THEN 0 WHEN 'project' THEN 1 ELSE 2 END
	`, orgID, projectID, environmentID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	values := map[string]string{}
	ids := map[string]string{}
	for rows.Next() {
		var id, name string
		var ct, nonce []byte
		if err := rows.Scan(&id, &name, &ct, &nonce); err != nil {
			return nil, nil, err
		}
		envName := EnvName(name)
		if !slices.ContainsFunc(declared, func(d string) bool {
			return strings.EqualFold(d, name) || strings.EqualFold(d, envName)
		}) {
			continue
		}
		pt, err := b.gcm.Open(nil, nonce, ct, nil)
		if err != nil {
			return nil, nil, err
		}
		values[envName] = string(pt)
		ids[envName] = id
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return values, slices.Sorted(maps.Values(ids)), nil
}

func (b *Box) JobValues(ctx context.Context, jobID string) ([]string, error) {
	rows, err := b.pool.Query(ctx, `
		SELECT s.ciphertext, s.nonce FROM jobs j JOIN secrets s ON s.id = ANY(j.secret_ids)
		WHERE j.id::text = $1
	`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var ct, nonce []byte
		if err := rows.Scan(&ct, &nonce); err != nil {
			return nil, err
		}
		pt, err := b.gcm.Open(nil, nonce, ct, nil)
		if err != nil {
			return nil, err
		}
		out = append(out, string(pt))
	}
	return out, rows.Err()
}

func EnvName(secretName string) string {
	up := strings.ToUpper(strings.TrimSpace(secretName))
	var b strings.Builder
	for _, r := range up {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	name := b.String()
	if name == "" {
		return "SHIPYARD_SECRET"
	}
	if name[0] >= '0' && name[0] <= '9' {
		return "S_" + name
	}
	return name
}

func scopeOf(orgID, projectID, envID string) string {
	switch {
	case envID != "":
		return "environment"
	case projectID != "":
		return "project"
	default:
		return "organization"
	}
}
