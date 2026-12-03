package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/auth"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/githubapp"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/rbac"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/scm"
)

const (
	keyGitHubAppID            = "github_app.app_id"
	keyGitHubAppSlug          = "github_app.slug"
	keyGitHubAppKey           = "github_app.private_key"
	keyGitHubAppAPIBase       = "github_app.api_base_url"
	keyGitHubAppWebhookSecret = "github_app.webhook_secret"
	keyGitHubAppClientID      = "github_app.client_id"
	keyGitHubAppClientSecret  = "github_app.client_secret"
)

func (s *Server) githubAppConfig(ctx context.Context) githubapp.Config {
	values := s.settings.Values(ctx)
	return githubapp.Config{
		AppID:         values[keyGitHubAppID],
		Slug:          values[keyGitHubAppSlug],
		PrivateKeyPEM: values[keyGitHubAppKey],
		APIBaseURL:    values[keyGitHubAppAPIBase],
		ClientID:      values[keyGitHubAppClientID],
		ClientSecret:  values[keyGitHubAppClientSecret],
	}
}

func (s *Server) installationToken(ctx context.Context, installationID string) (string, error) {
	cfg := s.githubAppConfig(ctx)
	if !cfg.Ready() {
		return "", githubAppNotConfigured
	}
	token, _, err := githubapp.InstallationToken(ctx, cfg, installationID)
	return token, err
}

var githubAppNotConfigured = errNotConfigured("github app is not configured: add the app id and private key in settings")

type errNotConfigured string

func (e errNotConfigured) Error() string { return string(e) }

func (s *Server) handleGitHubAppStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.githubAppConfig(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"configured":         cfg.Ready(),
		"slug":               cfg.Slug,
		"app_id":             cfg.AppID,
		"has_key":            strings.TrimSpace(cfg.PrivateKeyPEM) != "",
		"client_id":          cfg.ClientID,
		"has_client_secret":  strings.TrimSpace(cfg.ClientSecret) != "",
		"callback_url":       s.apiURL(r.Context()) + "/api/v1/forge/github-app/callback",
		"webhook_url":        s.apiURL(r.Context()) + "/api/v1/webhooks/github",
		"has_webhook_secret": strings.TrimSpace(s.settings.Values(r.Context())[keyGitHubAppWebhookSecret]) != "",
	})
}

func (s *Server) handleGitHubAppInstallations(w http.ResponseWriter, r *http.Request) {
	cfg := s.githubAppConfig(r.Context())
	if !cfg.Ready() {
		writeError(w, http.StatusServiceUnavailable, githubAppNotConfigured.Error())
		return
	}
	list, err := githubapp.ListInstallations(r.Context(), cfg)
	if err != nil {
		writeError(w, http.StatusFailedDependency, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"installations": list})
}

func (s *Server) handleGitHubAppInstall(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgUpdate)
	if !ok {
		return
	}
	cfg := s.githubAppConfig(r.Context())
	if !cfg.Ready() || cfg.Slug == "" {
		writeError(w, http.StatusServiceUnavailable, "github app is not configured: add the app id, slug and private key in settings")
		return
	}
	if !cfg.OAuthReady() {
		writeError(w, http.StatusServiceUnavailable, githubapp.ErrOAuthNotConfigured.Error())
		return
	}
	session := s.sessionHash(r)
	if session == "" {
		writeError(w, http.StatusForbidden, "start the GitHub App install from a signed-in browser session")
		return
	}
	state, err := auth.NewToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if _, err := s.pool.Exec(r.Context(), `
		WITH swept AS (DELETE FROM github_app_install_states WHERE expires_at < now())
		INSERT INTO github_app_install_states (state_hash, user_id, organization_id, session_hash, expires_at)
		VALUES ($1, $2, $3, $4, now() + interval '10 minutes')
	`, auth.HashToken(state), currentUser(r).ID, org.ID, session); err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	target := githubapp.InstallURL(cfg, state)
	if r.URL.Query().Get("redirect") == "false" {
		writeJSON(w, http.StatusOK, map[string]any{"install_url": target})
		return
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func (s *Server) sessionHash(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return ""
	}
	if u, err := s.identity.UserFromSession(r.Context(), c.Value); err != nil || u.ID != currentUser(r).ID {
		return ""
	}
	return auth.HashToken(c.Value)
}

type linkInstallRequest struct {
	InstallationID string `json:"installation_id"`
}

func (s *Server) handleGitHubAppLink(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgUpdate)
	if !ok {
		return
	}
	var req linkInstallRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	installationID := strings.TrimSpace(req.InstallationID)
	if _, err := strconv.ParseInt(installationID, 10, 64); err != nil {
		writeError(w, http.StatusBadRequest, "installation_id must be numeric")
		return
	}
	if !currentUser(r).IsAdmin {
		s.auditInstallRejected(r, org.ID, installationID, "not_instance_admin")
		writeError(w, http.StatusForbidden, "linking an installation by id is limited to instance admins; install the GitHub App from Shipyard instead")
		return
	}
	if _, _, err := githubapp.InstallationToken(r.Context(), s.githubAppConfig(r.Context()), installationID); err != nil {
		writeError(w, http.StatusFailedDependency, err.Error())
		return
	}
	cred, previous, err := s.scm.LinkInstallation(r.Context(), org.ID, installationID, currentUser(r).ID, true)
	if errors.Is(err, scm.ErrInstallationClaimed) {
		s.auditInstallRejected(r, org.ID, installationID, "linked_elsewhere")
		writeError(w, http.StatusConflict, "installation is already linked to another organization; unlink it there first")
		return
	}
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if len(previous) > 0 {
		for _, affected := range append([]string{org.ID}, previous...) {
			s.recordAudit(r, "github_app.ownership_changed", "forge_credential", cred.ID, affected, map[string]any{"installation_id": installationID, "from_organization_ids": previous, "to_organization_id": org.ID})
		}
	}
	s.recordAudit(r, "github_app.linked", "forge_credential", cred.ID, org.ID, map[string]any{"installation_id": installationID, "method": "instance_admin"})
	writeJSON(w, http.StatusOK, map[string]any{"credential": cred})
}

func (s *Server) auditInstallRejected(r *http.Request, orgID, installationID, reason string) {
	if len(installationID) > 32 {
		installationID = installationID[:32]
	}
	s.recordAudit(r, "github_app.link_rejected", "github_app_installation", installationID, orgID, map[string]any{"installation_id": installationID, "reason": reason})
}

func (s *Server) rejectInstallCallback(w http.ResponseWriter, r *http.Request, orgID, installationID, reason, message string) {
	s.auditInstallRejected(r, orgID, installationID, reason)
	s.redirectImport(w, r, "", message)
}

func (s *Server) handleGitHubAppCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	installationID := strings.TrimSpace(q.Get("installation_id"))
	if q.Get("state") == "" {
		s.rejectInstallCallback(w, r, "", installationID, "missing_state", "start the GitHub App install from Shipyard")
		return
	}
	userID := currentUser(r).ID
	var orgID string
	err := s.pool.QueryRow(r.Context(), `
		UPDATE github_app_install_states SET used_at = now()
		WHERE state_hash = $1 AND user_id = $2 AND session_hash = $3 AND used_at IS NULL AND expires_at > now()
		RETURNING organization_id
	`, auth.HashToken(q.Get("state")), userID, s.sessionHash(r)).Scan(&orgID)
	if errors.Is(err, pgx.ErrNoRows) {
		s.rejectInstallCallback(w, r, "", installationID, "invalid_state", "the install link is invalid, expired or already used; start the GitHub App install from Shipyard again")
		return
	}
	if err != nil {
		s.redirectImport(w, r, "", "internal error")
		return
	}
	if _, _, err := s.requireOrg(r.Context(), userID, orgID, rbac.PermOrgUpdate); err != nil {
		s.rejectInstallCallback(w, r, orgID, installationID, "not_org_admin_in_shipyard", "not allowed to add credentials to this organization")
		return
	}
	id, err := strconv.ParseInt(installationID, 10, 64)
	if err != nil || id <= 0 {
		s.rejectInstallCallback(w, r, orgID, installationID, "invalid_installation_id", "github did not return a valid installation id")
		return
	}
	if q.Get("code") == "" {
		s.rejectInstallCallback(w, r, orgID, installationID, "missing_code", "github did not return an authorization code; an instance admin must enable \"Request user authorization (OAuth) during installation\" on the GitHub App")
		return
	}
	installer, err := githubapp.VerifyInstaller(r.Context(), s.githubAppConfig(r.Context()), q.Get("code"), id)
	var rejection githubapp.Rejection
	if errors.As(err, &rejection) {
		s.rejectInstallCallback(w, r, orgID, installationID, string(rejection), "your GitHub account cannot manage this installation ("+string(rejection)+")")
		return
	}
	if err != nil {
		s.rejectInstallCallback(w, r, orgID, installationID, "verification_failed", err.Error())
		return
	}
	cred, _, err := s.scm.LinkInstallation(r.Context(), orgID, installationID, userID, false)
	if errors.Is(err, scm.ErrInstallationClaimed) {
		s.rejectInstallCallback(w, r, orgID, installationID, "linked_elsewhere", "installation is already linked to another organization")
		return
	}
	if err != nil {
		s.redirectImport(w, r, "", "could not link the installation")
		return
	}
	s.recordAudit(r, "github_app.linked", "forge_credential", cred.ID, orgID, map[string]any{
		"installation_id": installationID, "method": "verified_install",
		"github_user": installer.UserLogin, "github_account": installer.Account, "github_account_type": installer.AccountType,
	})
	s.redirectImport(w, r, cred.ID, "")
}
