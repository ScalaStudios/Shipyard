package httpapi

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/access"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/orgs"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/pipeline"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/rbac"
)

const tokenKey ctxKey = 4

var errTooManyAttempts = errors.New("too many failed token attempts")

func withPrincipal(ctx context.Context, user identity.User, tok *identity.APIToken) context.Context {
	ctx = context.WithValue(ctx, userKey, user)
	if tok != nil {
		ctx = context.WithValue(ctx, tokenKey, *tok)
	}
	return ctx
}

func tokenFrom(ctx context.Context) *identity.APIToken {
	tok, ok := ctx.Value(tokenKey).(identity.APIToken)
	if !ok {
		return nil
	}
	return &tok
}

func currentToken(r interface{ Context() context.Context }) *identity.APIToken {
	return tokenFrom(r.Context())
}

func tokenScopes(tok *identity.APIToken) []string {
	if tok == nil {
		return nil
	}
	if tok.Legacy() {
		return tok.Scopes
	}
	return tok.Permissions
}

func (s *Server) tokenAllowsOrgRef(ctx context.Context, tok *identity.APIToken, ref string) bool {
	if tok == nil || tok.Legacy() {
		return true
	}
	ref = strings.ToLower(strings.TrimSpace(ref))
	var id string
	if err := s.pool.QueryRow(ctx, `SELECT id::text FROM organizations WHERE id::text = $1 OR slug = $1`, ref).Scan(&id); err != nil {
		return false
	}
	return tok.AllowsOrg(id)
}

func (s *Server) requireOrg(ctx context.Context, userID, orgRef string, perm rbac.Permission) (orgs.Organization, rbac.Role, error) {
	org, role, err := s.orgs.Require(ctx, userID, orgRef, perm)
	if err != nil {
		return org, role, err
	}
	if tok := tokenFrom(ctx); tok != nil && !tok.AllowsOrg(org.ID) {
		return orgs.Organization{}, "", identity.ErrNotFound
	}
	return org, role, nil
}

func (s *Server) requireProjectBySlug(ctx context.Context, userID, orgSlug, projectSlug string, perm rbac.Permission) (orgs.Organization, orgs.Project, error) {
	org, project, err := s.orgs.RequireBySlug(ctx, userID, orgSlug, projectSlug, perm)
	if err != nil {
		return org, project, err
	}
	if tok := tokenFrom(ctx); tok != nil && !tok.AllowsProject(org.ID, project.ID) {
		return orgs.Organization{}, orgs.Project{}, identity.ErrNotFound
	}
	return org, project, nil
}

func tokenAllowsProject(ctx context.Context, orgID, projectID string) bool {
	tok := tokenFrom(ctx)
	return tok == nil || tok.AllowsProject(orgID, projectID)
}

func tokenAllowsEnvironment(ctx context.Context, envID string) bool {
	tok := tokenFrom(ctx)
	return tok == nil || tok.AllowsEnvironment(envID)
}

func runTrust(ctx context.Context, role string) pipeline.Trust {
	tok := tokenFrom(ctx)
	if tok == nil || tok.Legacy() {
		return pipeline.Trust{ProtectedAuthority: rbac.Can(rbac.Role(role), rbac.PermEnvironmentDeploy)}
	}
	return pipeline.Trust{
		ProtectedAuthority: rbac.Can(rbac.Role(role), rbac.PermEnvironmentDeploy) && tok.Allows(access.DeploymentsWrite),
		EnvironmentIDs:     tok.EnvironmentIDs,
	}
}

func filterOrgsForToken(ctx context.Context, list []orgs.Organization) []orgs.Organization {
	tok := tokenFrom(ctx)
	if tok == nil || tok.Legacy() {
		return list
	}
	out := list[:0:0]
	for _, o := range list {
		if tok.AllowsOrg(o.ID) {
			out = append(out, o)
		}
	}
	return out
}

func filterProjectsForToken(ctx context.Context, orgID string, list []orgs.Project) []orgs.Project {
	tok := tokenFrom(ctx)
	if tok == nil || tok.Legacy() {
		return list
	}
	out := list[:0:0]
	for _, p := range list {
		if tok.AllowsProject(orgID, p.ID) {
			out = append(out, p)
		}
	}
	return out
}

type failureLimiter struct {
	mu     sync.Mutex
	window time.Duration
	limit  int
	hits   map[string][]time.Time
}

func newFailureLimiter(limit int, window time.Duration) *failureLimiter {
	return &failureLimiter{limit: limit, window: window, hits: map[string][]time.Time{}}
}

func (l *failureLimiter) recent(key string, now time.Time) []time.Time {
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.hits, key)
		return nil
	}
	l.hits[key] = kept
	return kept
}

func (l *failureLimiter) blocked(key string) bool {
	return l.wait(key) > 0
}

func (l *failureLimiter) wait(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	hits := l.recent(key, now)
	if len(hits) < l.limit {
		return 0
	}
	return l.window - now.Sub(hits[len(hits)-l.limit])
}

func (l *failureLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.hits[key] = append(l.recent(key, now), now)
	if len(l.hits) > 10000 {
		for k := range l.hits {
			l.recent(k, now)
		}
	}
}
