package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/access"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/audit"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/rbac"
)

type createTokenRequest struct {
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	TTL            string    `json:"ttl"`
	Scopes         []string  `json:"scopes"`
	Permissions    *[]string `json:"permissions"`
	OrganizationID []string  `json:"organization_ids"`
	ProjectIDs     []string  `json:"project_ids"`
	AllProjects    bool      `json:"all_projects"`
	EnvironmentIDs []string  `json:"environment_ids"`
	ExpiresAt      string    `json:"expires_at"`
}

type tokenView struct {
	identity.APIToken
	Status string `json:"status"`
}

func viewToken(t identity.APIToken) tokenView {
	status := "active"
	switch {
	case t.RevokedAt != nil:
		status = "revoked"
	case t.ExpiresAt != nil && !t.ExpiresAt.After(time.Now()):
		status = "expired"
	case t.Legacy():
		status = "legacy"
	}
	return tokenView{APIToken: t, Status: status}
}

func (s *Server) tokenAudit(r *http.Request, action string, t identity.APIToken, meta map[string]any) {
	user := currentUser(r)
	if meta == nil {
		meta = map[string]any{}
	}
	meta["name"] = t.Name
	meta["prefix"] = t.Prefix
	meta["kind"] = t.Kind
	_ = s.audit.Record(r.Context(), audit.Event{ActorUserID: &user.ID, Action: action, ResourceType: "api_token", ResourceID: t.ID, IP: clientIP(r), UserAgent: r.UserAgent(), Metadata: meta})
}

func (s *Server) handleListPermissions(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	out := []access.Definition{}
	for _, d := range access.Registry {
		if d.AdminOnly && !user.IsAdmin {
			continue
		}
		out = append(out, d)
	}
	writeJSON(w, http.StatusOK, map[string]any{"permissions": out})
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	list, err := s.identity.ListAPITokens(r.Context(), currentUser(r).ID, r.URL.Query().Get("include_revoked") == "true")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	out := make([]tokenView, 0, len(list))
	for _, t := range list {
		out = append(out, viewToken(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": out})
}

func (s *Server) handleGetToken(w http.ResponseWriter, r *http.Request) {
	t, err := s.identity.GetAPIToken(r.Context(), currentUser(r).ID, r.PathValue("tokenID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": viewToken(t)})
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	var req createTokenRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	user := currentUser(r)
	if req.Permissions == nil {
		s.createLegacyToken(w, r, req)
		return
	}
	expires, err := parseExpiry(req.ExpiresAt)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in := identity.FineGrainedInput{
		UserID: user.ID, CreatedBy: user.ID, Name: req.Name, Description: req.Description,
		Permissions: *req.Permissions, OrgIDs: dedupe(req.OrganizationID), ProjectIDs: dedupe(req.ProjectIDs),
		AllProjects: req.AllProjects, EnvironmentIDs: dedupe(req.EnvironmentIDs), ExpiresAt: expires,
	}
	if err := s.validateTokenScope(r.Context(), user, &in); err != nil {
		mapIdentityError(w, err)
		return
	}
	tok, plain, err := s.identity.CreateFineGrainedToken(r.Context(), in)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	s.tokenAudit(r, "token.created", tok, map[string]any{"permissions": tok.Permissions, "organization_ids": tok.OrgIDs, "project_ids": tok.ProjectIDs, "all_projects": tok.AllProjects, "environment_ids": tok.EnvironmentIDs, "expires_at": tok.ExpiresAt})
	writeJSON(w, http.StatusCreated, map[string]any{"token": plain, "prefix": tok.Prefix, "expires_at": tok.ExpiresAt, "api_token": viewToken(tok)})
}

func (s *Server) createLegacyToken(w http.ResponseWriter, r *http.Request, req createTokenRequest) {
	user := currentUser(r)
	var ttl *time.Duration
	if req.TTL != "" {
		d, err := time.ParseDuration(req.TTL)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid ttl")
			return
		}
		ttl = &d
	}
	for _, sc := range req.Scopes {
		if sc != identity.ScopeRegistryRead && sc != identity.ScopeRegistryWrite {
			writeError(w, http.StatusBadRequest, "unknown scope: "+sc)
			return
		}
	}
	plain, prefix, expires, err := s.identity.CreateAPIToken(r.Context(), user.ID, req.Name, ttl, req.Scopes)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	_ = s.audit.Record(r.Context(), audit.Event{ActorUserID: &user.ID, Action: "token.created", ResourceType: "api_token", ResourceID: prefix, IP: clientIP(r), UserAgent: r.UserAgent(), Metadata: map[string]any{"name": req.Name, "scopes": req.Scopes, "kind": identity.TokenKindLegacy}})
	w.Header().Set("Deprecation", "true")
	writeJSON(w, http.StatusCreated, map[string]any{"token": plain, "prefix": prefix, "expires_at": expires, "scopes": req.Scopes})
}

func parseExpiry(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Now().UTC().Add(30 * 24 * time.Hour), nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("expires_at must be an RFC 3339 timestamp")
	}
	return t, nil
}

func dedupe(in []string) []string {
	out := []string{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func (s *Server) validateTokenScope(ctx context.Context, user identity.User, in *identity.FineGrainedInput) error {
	if slices.Contains(in.Permissions, string(access.InstanceAdmin)) && !user.IsAdmin {
		return fmt.Errorf("%w: only instance admins can grant instance administration", identity.ErrForbidden)
	}
	if len(in.OrgIDs) == 0 {
		return fmt.Errorf("%w: select at least one organization", identity.ErrInvalidInput)
	}
	for i, ref := range in.OrgIDs {
		org, _, err := s.requireOrg(ctx, user.ID, ref, rbac.PermOrgRead)
		if err != nil {
			return err
		}
		in.OrgIDs[i] = org.ID
	}
	if in.AllProjects {
		in.ProjectIDs = nil
	}
	for _, projectID := range in.ProjectIDs {
		var orgID string
		if err := s.pool.QueryRow(ctx, `SELECT organization_id::text FROM projects WHERE id::text = $1`, projectID).Scan(&orgID); err != nil || !slices.Contains(in.OrgIDs, orgID) {
			return fmt.Errorf("%w: project %s is not in the selected organizations", identity.ErrInvalidInput, projectID)
		}
	}
	for _, envID := range in.EnvironmentIDs {
		var projectID, orgID string
		err := s.pool.QueryRow(ctx, `SELECT p.id::text, p.organization_id::text FROM environments e JOIN projects p ON p.id = e.project_id WHERE e.id::text = $1`, envID).Scan(&projectID, &orgID)
		if err != nil || !slices.Contains(in.OrgIDs, orgID) || (!in.AllProjects && !slices.Contains(in.ProjectIDs, projectID)) {
			return fmt.Errorf("%w: environment %s is not in the selected projects", identity.ErrInvalidInput, envID)
		}
	}
	return nil
}

func (s *Server) handleUpdateToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	t, err := s.identity.UpdateAPIToken(r.Context(), currentUser(r).ID, r.PathValue("tokenID"), req.Name, req.Description)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	s.tokenAudit(r, "token.updated", t, nil)
	writeJSON(w, http.StatusOK, map[string]any{"token": viewToken(t)})
}

func (s *Server) handleRotateToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ExpiresAt string `json:"expires_at"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
			return
		}
	}
	user := currentUser(r)
	old, err := s.identity.GetAPIToken(r.Context(), user.ID, r.PathValue("tokenID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if old.RevokedAt != nil {
		writeError(w, http.StatusConflict, "token is already revoked")
		return
	}
	if old.Legacy() {
		writeError(w, http.StatusBadRequest, "legacy tokens cannot be rotated; create a fine-grained token and revoke this one")
		return
	}
	expires := time.Now().UTC().Add(old.ExpiresAt.Sub(old.CreatedAt))
	if req.ExpiresAt != "" {
		if expires, err = parseExpiry(req.ExpiresAt); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	in := identity.FineGrainedInput{
		UserID: user.ID, CreatedBy: user.ID, Name: old.Name, Description: old.Description,
		Permissions: slices.Clone(old.Permissions), OrgIDs: slices.Clone(old.OrgIDs), ProjectIDs: slices.Clone(old.ProjectIDs),
		AllProjects: old.AllProjects, EnvironmentIDs: slices.Clone(old.EnvironmentIDs), ExpiresAt: expires, RotatedFrom: old.ID,
	}
	if err := s.validateTokenScope(r.Context(), user, &in); err != nil {
		mapIdentityError(w, err)
		return
	}
	tok, plain, err := s.identity.CreateFineGrainedToken(r.Context(), in)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if err := s.identity.RevokeAPIToken(r.Context(), user.ID, old.ID, "rotated"); err != nil && !errors.Is(err, identity.ErrNotFound) {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.tokenAudit(r, "token.rotated", tok, map[string]any{"rotated_from": old.ID})
	writeJSON(w, http.StatusCreated, map[string]any{"token": plain, "prefix": tok.Prefix, "expires_at": tok.ExpiresAt, "api_token": viewToken(tok)})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	t, err := s.identity.GetAPIToken(r.Context(), user.ID, r.PathValue("tokenID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if err := s.identity.RevokeAPIToken(r.Context(), user.ID, t.ID, "revoked by owner"); err != nil {
		mapIdentityError(w, err)
		return
	}
	s.tokenAudit(r, "token.revoked", t, nil)
	writeJSON(w, http.StatusOK, map[string]any{"status": "revoked"})
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	current := ""
	if c, err := r.Cookie(sessionCookie); err == nil {
		current = c.Value
	}
	list, err := s.identity.ListSessions(r.Context(), currentUser(r).ID, current)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": list})
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if err := s.identity.RevokeSessionByID(r.Context(), user.ID, r.PathValue("sessionID")); err != nil {
		mapIdentityError(w, err)
		return
	}
	_ = s.audit.Record(r.Context(), audit.Event{ActorUserID: &user.ID, Action: "session.revoked", ResourceType: "session", ResourceID: r.PathValue("sessionID"), IP: clientIP(r), UserAgent: r.UserAgent()})
	writeJSON(w, http.StatusOK, map[string]any{"status": "revoked"})
}

type auditRow struct {
	ID           string         `json:"id"`
	OccurredAt   time.Time      `json:"occurred_at"`
	Action       string         `json:"action"`
	ResourceType string         `json:"resource_type"`
	ResourceID   string         `json:"resource_id"`
	ActorID      *string        `json:"actor_id"`
	ActorName    string         `json:"actor_name"`
	IP           string         `json:"ip"`
	UserAgent    string         `json:"user_agent"`
	Metadata     map[string]any `json:"metadata"`
}

func (s *Server) queryAudit(ctx context.Context, where string, arg string, limit int64) ([]auditRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT a.id::text, a.occurred_at, a.action, a.resource_type, a.resource_id, a.actor_user_id::text,
			COALESCE(NULLIF(u.display_name, ''), u.username, ''), COALESCE(host(a.ip), ''), a.user_agent, a.metadata
		FROM audit_events a
		LEFT JOIN users u ON u.id = a.actor_user_id
		WHERE `+where+`
		ORDER BY a.occurred_at DESC
		LIMIT $2
	`, arg, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []auditRow{}
	for rows.Next() {
		var item auditRow
		var raw []byte
		if err := rows.Scan(&item.ID, &item.OccurredAt, &item.Action, &item.ResourceType, &item.ResourceID, &item.ActorID, &item.ActorName, &item.IP, &item.UserAgent, &raw); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &item.Metadata)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Server) handleMyActivity(w http.ResponseWriter, r *http.Request) {
	list, err := s.queryAudit(r.Context(), "a.actor_user_id::text = $1", currentUser(r).ID, queryInt64(r, "limit", 100))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": list})
}

func (s *Server) handleOrgAudit(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgUpdate)
	if !ok {
		return
	}
	list, err := s.queryAudit(r.Context(), "a.organization_id::text = $1", org.ID, queryInt64(r, "limit", 100))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": list})
}
