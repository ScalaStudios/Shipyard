package httpapi

import (
	"net/http"
	"strings"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/audit"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/auth"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/rbac"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/secrets"
)

type secretRequest struct {
	Name           string `json:"name"`
	Value          string `json:"value"`
	OrganizationID string `json:"organization_id"`
	ProjectID      string `json:"project_id"`
	EnvironmentID  string `json:"environment_id"`
}

func (s *Server) handleCreateSecret(w http.ResponseWriter, r *http.Request) {
	if s.secrets == nil {
		writeError(w, http.StatusServiceUnavailable, "secrets not configured")
		return
	}
	var req secretRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if req.OrganizationID == "" {
		writeError(w, http.StatusBadRequest, "organization_id required")
		return
	}
	org, _, err := s.requireOrg(r.Context(), currentUser(r).ID, req.OrganizationID, rbac.PermOrgUpdate)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if tok := currentToken(r); tok != nil && !tok.Legacy() && (req.ProjectID == "" || !tok.AllowsEnvironment(req.EnvironmentID) || (req.EnvironmentID == "" && len(tok.EnvironmentIDs) > 0)) {
		if req.ProjectID == "" {
			writeError(w, http.StatusForbidden, "personal access tokens can only write project or environment secrets")
			return
		}
		writeError(w, http.StatusForbidden, "token is not allowed to write secrets for this environment")
		return
	}
	projectID := ""
	if req.ProjectID != "" {
		project, err := s.orgs.GetProject(r.Context(), org.ID, req.ProjectID)
		if err == nil && !tokenAllowsProject(r.Context(), org.ID, project.ID) {
			err = identity.ErrNotFound
		}
		if err != nil {
			mapIdentityError(w, err)
			return
		}
		projectID = project.ID
	}
	if req.EnvironmentID != "" {
		var found int
		if err := s.pool.QueryRow(r.Context(), `
			SELECT 1 FROM environments e JOIN projects p ON p.id = e.project_id
			WHERE e.id::text = $1 AND p.organization_id = $2 AND ($3 = '' OR p.id::text = $3)
		`, req.EnvironmentID, org.ID, projectID).Scan(&found); err != nil {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
	}
	meta, err := s.secrets.Put(r.Context(), org.ID, projectID, req.EnvironmentID, currentUser(r).ID, req.Name, req.Value)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	s.recordAudit(r, "secret.created", "secret", meta.ID, org.ID, map[string]any{"name": meta.Name, "scope": meta.Scope, "project_id": projectID, "environment_id": req.EnvironmentID})
	writeJSON(w, http.StatusCreated, map[string]any{"secret": meta})
}

func (s *Server) handleListSecrets(w http.ResponseWriter, r *http.Request) {
	if s.secrets == nil {
		writeError(w, http.StatusServiceUnavailable, "secrets not configured")
		return
	}
	orgID := r.URL.Query().Get("organization_id")
	projectID := r.URL.Query().Get("project_id")
	if orgID == "" {
		writeError(w, http.StatusBadRequest, "organization_id required")
		return
	}
	org, _, err := s.requireOrg(r.Context(), currentUser(r).ID, orgID, rbac.PermOrgRead)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if tok := currentToken(r); tok != nil && !tok.Legacy() && !tok.AllProjects && (projectID == "" || !tok.AllowsProject(org.ID, projectID)) {
		writeError(w, http.StatusForbidden, "token is limited to specific projects; pass an allowed project_id")
		return
	}
	rows, err := s.pool.Query(r.Context(), `
		SELECT id, name,
			CASE
				WHEN environment_id IS NOT NULL THEN 'environment'
				WHEN project_id IS NOT NULL THEN 'project'
				ELSE 'organization'
			END AS scope
		FROM secrets
		WHERE organization_id::text = $1
		  AND ($2 = '' OR project_id::text = $2)
		ORDER BY name
		LIMIT 200
	`, org.ID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer rows.Close()
	var out []secrets.SecretMeta
	for rows.Next() {
		var m secrets.SecretMeta
		if err := rows.Scan(&m.ID, &m.Name, &m.Scope); err != nil {
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		out = append(out, m)
	}
	if out == nil {
		out = []secrets.SecretMeta{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"secrets": out})
}

func (s *Server) handleListOIDCProviders(w http.ResponseWriter, _ *http.Request) {
	if s.oidc == nil || !s.oidc.Enabled() {
		writeJSON(w, http.StatusOK, map[string]any{"providers": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"providers": s.oidc.List()})
}

func (s *Server) handleOIDCStart(w http.ResponseWriter, r *http.Request) {
	if s.oidc == nil || !s.oidc.Enabled() {
		writeError(w, http.StatusNotFound, "oidc not configured")
		return
	}
	provider := r.PathValue("provider")
	authURL, _, err := s.oidc.AuthURL(provider)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (s *Server) handleListMyIdentities(w http.ResponseWriter, r *http.Request) {
	list, err := s.identity.ListIdentities(r.Context(), currentUser(r).ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"identities": list})
}

func (s *Server) handleOIDCLinkStart(w http.ResponseWriter, r *http.Request) {
	if s.oidc == nil || !s.oidc.Enabled() {
		writeError(w, http.StatusNotFound, "oidc not configured")
		return
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		writeError(w, http.StatusForbidden, "linking an identity requires a browser session")
		return
	}
	authURL, _, err := s.oidc.AuthURLFor(r.PathValue("provider"), "link:"+auth.HashToken(c.Value))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"authorize_url": authURL})
}

func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	if s.oidc == nil || !s.oidc.Enabled() {
		writeError(w, http.StatusNotFound, "oidc not configured")
		return
	}
	provider := r.PathValue("provider")
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	tok, err := s.oidc.Exchange(r.Context(), provider, code, state)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	issuer := s.oidc.Issuer(provider)
	if sessionHash, ok := strings.CutPrefix(tok.StateData, "link:"); ok {
		s.finishOIDCLink(w, r, provider, issuer, tok.Subject, sessionHash)
		return
	}
	email := strings.TrimSpace(tok.Email)
	if email == "" {
		writeError(w, http.StatusBadRequest, "oidc token missing email")
		return
	}
	username := strings.TrimSpace(tok.Username)
	if username == "" {
		username = strings.Split(email, "@")[0]
	}
	username = provider + "-" + username
	username = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '-'
		}
	}, username)
	if len(username) > 64 {
		username = username[:64]
	}
	user, created, err := s.identity.EnsureOIDCUser(r.Context(), provider, issuer, tok.Subject, username, email, tok.Name, tok.EmailVerified)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	session, expires, err := s.identity.CreateSession(r.Context(), user.ID, s.opts.SessionTTL, clientIP(r), r.UserAgent())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.setSessionCookie(w, r, session, expires)
	meta := map[string]any{"method": "oidc", "provider": provider}
	if created {
		_ = s.audit.Record(r.Context(), audit.Event{ActorUserID: &user.ID, Action: "user.registered", ResourceType: "user", ResourceID: user.ID, IP: clientIP(r), UserAgent: r.UserAgent(), Metadata: meta})
	}
	_ = s.audit.Record(r.Context(), audit.Event{ActorUserID: &user.ID, Action: "user.login", ResourceType: "user", ResourceID: user.ID, IP: clientIP(r), UserAgent: r.UserAgent(), Metadata: meta})
	http.Redirect(w, r, s.publicURL(r.Context())+"/", http.StatusFound)
}

func (s *Server) finishOIDCLink(w http.ResponseWriter, r *http.Request, provider, issuer, subject, sessionHash string) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || auth.HashToken(c.Value) != sessionHash {
		writeError(w, http.StatusForbidden, "finish linking in the session that started it")
		return
	}
	user, err := s.identity.UserFromSession(r.Context(), c.Value)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if err := s.identity.LinkIdentity(r.Context(), user.ID, provider, issuer, subject); err != nil {
		mapIdentityError(w, err)
		return
	}
	_ = s.audit.Record(r.Context(), audit.Event{ActorUserID: &user.ID, Action: "identity.linked", ResourceType: "user", ResourceID: user.ID, IP: clientIP(r), UserAgent: r.UserAgent(), Metadata: map[string]any{"provider": provider}})
	http.Redirect(w, r, s.publicURL(r.Context())+"/account", http.StatusFound)
}
