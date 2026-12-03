package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/audit"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/rbac"
)

var serviceAccountName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,38}$`)

type serviceAccount struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Username    string     `json:"username"`
	Description string     `json:"description"`
	Role        string     `json:"role"`
	CreatedAt   time.Time  `json:"created_at"`
	TokenCount  int        `json:"token_count"`
	LastUsedAt  *time.Time `json:"last_used_at"`
}

func (s *Server) loadServiceAccount(r *http.Request, orgID string) (serviceAccount, error) {
	var sa serviceAccount
	err := s.pool.QueryRow(r.Context(), `
		SELECT u.id::text, u.display_name, u.username, u.service_account_description, m.role, u.created_at
		FROM users u JOIN organization_members m ON m.user_id = u.id AND m.organization_id = u.service_account_org_id
		WHERE u.id::text = $1 AND u.service_account_org_id::text = $2
	`, r.PathValue("accountID"), orgID).Scan(&sa.ID, &sa.Name, &sa.Username, &sa.Description, &sa.Role, &sa.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return sa, identity.ErrNotFound
	}
	return sa, err
}

func (s *Server) handleListServiceAccounts(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgRead)
	if !ok {
		return
	}
	rows, err := s.pool.Query(r.Context(), `
		SELECT u.id::text, u.display_name, u.username, u.service_account_description, m.role, u.created_at,
			(SELECT count(*) FROM api_tokens t WHERE t.user_id = u.id AND t.revoked_at IS NULL AND (t.expires_at IS NULL OR t.expires_at > now())),
			(SELECT max(t.last_used_at) FROM api_tokens t WHERE t.user_id = u.id)
		FROM users u JOIN organization_members m ON m.user_id = u.id AND m.organization_id = u.service_account_org_id
		WHERE u.service_account_org_id = $1
		ORDER BY u.display_name
	`, org.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer rows.Close()
	out := []serviceAccount{}
	for rows.Next() {
		var sa serviceAccount
		if err := rows.Scan(&sa.ID, &sa.Name, &sa.Username, &sa.Description, &sa.Role, &sa.CreatedAt, &sa.TokenCount, &sa.LastUsedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		out = append(out, sa)
	}
	writeJSON(w, http.StatusOK, map[string]any{"service_accounts": out})
}

func (s *Server) handleCreateServiceAccount(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgManageMembers)
	if !ok {
		return
	}
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Role        string `json:"role"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	req.Name = strings.ToLower(strings.TrimSpace(req.Name))
	if !serviceAccountName.MatchString(req.Name) {
		writeError(w, http.StatusBadRequest, "name must be 2 to 39 lowercase letters, digits or dashes")
		return
	}
	role, ok := rbac.ParseRole(req.Role)
	if !ok || role == rbac.RoleOwner {
		writeError(w, http.StatusBadRequest, "role must be admin, maintainer, developer or viewer")
		return
	}
	if len(req.Description) > 500 {
		writeError(w, http.StatusBadRequest, "description is limited to 500 characters")
		return
	}
	actor := currentUser(r)
	username := "svc-" + org.Slug + "-" + req.Name
	if len(username) > 64 {
		username = username[:64]
	}
	tx, err := s.pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer tx.Rollback(r.Context())
	var id string
	err = tx.QueryRow(r.Context(), `
		INSERT INTO users (username, email, display_name, password_hash, service_account_org_id, service_account_description, service_account_created_by)
		VALUES ($1, $2, $3, '!service-account', $4, $5, $6)
		RETURNING id::text
	`, username, username+"@service-accounts.invalid", req.Name, org.ID, strings.TrimSpace(req.Description), actor.ID).Scan(&id)
	if err != nil {
		if strings.Contains(err.Error(), "23505") {
			writeError(w, http.StatusConflict, "a service account with this name already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if _, err := tx.Exec(r.Context(), `INSERT INTO organization_members (organization_id, user_id, role) VALUES ($1, $2, $3)`, org.ID, id, role); err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	_ = s.audit.Record(r.Context(), audit.Event{ActorUserID: &actor.ID, Action: "service_account.created", ResourceType: "service_account", ResourceID: id, OrganizationID: &org.ID, IP: clientIP(r), UserAgent: r.UserAgent(), Metadata: map[string]any{"name": req.Name, "role": role}})
	writeJSON(w, http.StatusCreated, map[string]any{"service_account": serviceAccount{ID: id, Name: req.Name, Username: username, Description: req.Description, Role: string(role), CreatedAt: time.Now().UTC()}})
}

func (s *Server) handleDeleteServiceAccount(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgManageMembers)
	if !ok {
		return
	}
	sa, err := s.loadServiceAccount(r, org.ID)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM users WHERE id::text = $1 AND service_account_org_id = $2`, sa.ID, org.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	actor := currentUser(r)
	_ = s.audit.Record(r.Context(), audit.Event{ActorUserID: &actor.ID, Action: "service_account.deleted", ResourceType: "service_account", ResourceID: sa.ID, OrganizationID: &org.ID, IP: clientIP(r), UserAgent: r.UserAgent(), Metadata: map[string]any{"name": sa.Name}})
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
}

func (s *Server) handleListServiceAccountTokens(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgManageMembers)
	if !ok {
		return
	}
	sa, err := s.loadServiceAccount(r, org.ID)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	list, err := s.identity.ListAPITokens(r.Context(), sa.ID, false)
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

func (s *Server) handleCreateServiceAccountToken(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgManageMembers)
	if !ok {
		return
	}
	sa, err := s.loadServiceAccount(r, org.ID)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	var req createTokenRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if req.Permissions == nil {
		writeError(w, http.StatusBadRequest, "permissions are required")
		return
	}
	expires, err := parseExpiry(req.ExpiresAt)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	actor := currentUser(r)
	in := identity.FineGrainedInput{
		UserID: sa.ID, CreatedBy: actor.ID, Name: req.Name, Description: req.Description,
		Permissions: *req.Permissions, OrgIDs: []string{org.ID}, ProjectIDs: dedupe(req.ProjectIDs),
		AllProjects: req.AllProjects, EnvironmentIDs: dedupe(req.EnvironmentIDs), ExpiresAt: expires,
	}
	if err := s.validateTokenScope(r.Context(), identity.User{ID: sa.ID}, &in); err != nil {
		mapIdentityError(w, err)
		return
	}
	tok, plain, err := s.identity.CreateFineGrainedToken(r.Context(), in)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	_ = s.audit.Record(r.Context(), audit.Event{ActorUserID: &actor.ID, Action: "service_account.token_created", ResourceType: "api_token", ResourceID: tok.ID, OrganizationID: &org.ID, IP: clientIP(r), UserAgent: r.UserAgent(), Metadata: map[string]any{"service_account": sa.Name, "permissions": tok.Permissions, "prefix": tok.Prefix}})
	writeJSON(w, http.StatusCreated, map[string]any{"token": plain, "prefix": tok.Prefix, "expires_at": tok.ExpiresAt, "api_token": viewToken(tok)})
}

func (s *Server) handleRevokeServiceAccountToken(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgManageMembers)
	if !ok {
		return
	}
	sa, err := s.loadServiceAccount(r, org.ID)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if err := s.identity.RevokeAPIToken(r.Context(), sa.ID, r.PathValue("tokenID"), "revoked by organization admin"); err != nil {
		mapIdentityError(w, err)
		return
	}
	actor := currentUser(r)
	_ = s.audit.Record(r.Context(), audit.Event{ActorUserID: &actor.ID, Action: "service_account.token_revoked", ResourceType: "api_token", ResourceID: r.PathValue("tokenID"), OrganizationID: &org.ID, IP: clientIP(r), UserAgent: r.UserAgent(), Metadata: map[string]any{"service_account": sa.Name}})
	writeJSON(w, http.StatusOK, map[string]any{"status": "revoked"})
}
