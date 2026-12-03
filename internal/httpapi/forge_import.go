package httpapi

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/rbac"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/scm"
)

type forgeCredentialRequest struct {
	Provider    string `json:"provider"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	BaseURL     string `json:"base_url"`
	AccessToken string `json:"access_token"`
}

type forgeImportRequest struct {
	CredentialID string          `json:"credential_id"`
	RemoteOrg    string          `json:"remote_org"`
	Repos        []importRepoRef `json:"repos"`
}

type importRepoRef struct {
	Owner string
	Name  string
}

func (ref *importRepoRef) UnmarshalJSON(b []byte) error {
	var name string
	if json.Unmarshal(b, &name) == nil {
		if owner, repo, ok := strings.Cut(name, "/"); ok {
			ref.Owner, ref.Name = owner, repo
		} else {
			ref.Name = name
		}
		return nil
	}
	var obj scm.RemoteRepo
	if err := json.Unmarshal(b, &obj); err != nil {
		return errors.New("each repo must be a name, an owner/name string, or an object with owner and name")
	}
	ref.Owner, ref.Name = obj.Owner, obj.Name
	return nil
}

func (s *Server) handleListForgeCredentials(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgRead)
	if !ok {
		return
	}
	list, err := s.scm.ListCredentials(r.Context(), org.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if list == nil {
		list = []scm.ForgeCredential{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"credentials": list})
}

func (s *Server) handleCreateForgeCredential(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgUpdate)
	if !ok {
		return
	}
	var req forgeCredentialRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	cred, err := s.scm.CreateCredential(r.Context(), scm.CreateCredentialInput{
		OrganizationID: org.ID,
		Provider:       req.Provider,
		Kind:           req.Kind,
		Name:           req.Name,
		BaseURL:        req.BaseURL,
		AccessToken:    req.AccessToken,
		ActorID:        currentUser(r).ID,
	})
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	s.recordAudit(r, "forge_credential.created", "forge_credential", cred.ID, org.ID, map[string]any{"name": cred.Name, "provider": cred.Provider, "base_url": cred.BaseURL})
	writeJSON(w, http.StatusCreated, map[string]any{"credential": cred})
}

func (s *Server) handleDeleteForgeCredential(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgUpdate)
	if !ok {
		return
	}
	installationID, err := s.scm.DeleteCredential(r.Context(), org.ID, r.PathValue("credentialID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if installationID != "" {
		s.recordAudit(r, "github_app.unlinked", "forge_credential", r.PathValue("credentialID"), org.ID, map[string]any{"installation_id": installationID})
	} else {
		s.recordAudit(r, "forge_credential.deleted", "forge_credential", r.PathValue("credentialID"), org.ID, nil)
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
}

func (s *Server) handleListRemoteOrgs(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgUpdate)
	if !ok {
		return
	}
	cred, err := s.scm.GetCredential(r.Context(), org.ID, r.PathValue("credentialID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	list, err := s.scm.ListRemoteOrgs(r.Context(), cred)
	if err != nil {
		writeError(w, http.StatusFailedDependency, err.Error())
		return
	}
	if list == nil {
		list = []scm.RemoteOrg{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"orgs": list})
}

func (s *Server) handleListRemoteRepos(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgUpdate)
	if !ok {
		return
	}
	cred, err := s.scm.GetCredential(r.Context(), org.ID, r.PathValue("credentialID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	includeArchived := q.Get("include_archived") == "true" || q.Get("include_archived") == "1"
	list, err := s.scm.ListRemoteRepos(r.Context(), cred, q.Get("org"), q.Get("q"), page, limit, includeArchived)
	if err != nil {
		writeError(w, http.StatusFailedDependency, err.Error())
		return
	}
	if list == nil {
		list = []scm.RemoteRepo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"repos": list})
}

func (s *Server) handleStartForgeImport(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgUpdate)
	if !ok {
		return
	}
	var req forgeImportRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	repos := make([]scm.RemoteRepo, 0, len(req.Repos))
	for i, ref := range req.Repos {
		owner := cmp.Or(strings.TrimSpace(ref.Owner), strings.TrimSpace(req.RemoteOrg))
		name := strings.TrimSpace(ref.Name)
		if owner == "" || name == "" {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("repos[%d]: owner and name required; pass owner/name or set remote_org", i))
			return
		}
		repos = append(repos, scm.RemoteRepo{Owner: owner, Name: name})
	}
	public := s.apiURL(r.Context())
	if public == "" {
		public = s.publicURL(r.Context())
	}
	job, err := s.scm.StartImport(r.Context(), scm.StartImportInput{
		OrganizationID: org.ID,
		CredentialID:   req.CredentialID,
		RemoteOrg:      req.RemoteOrg,
		Repos:          repos,
		PublicBaseURL:  public,
		ActorID:        currentUser(r).ID,
		Orgs:           s.orgs,
	})
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func (s *Server) handleGetForgeImport(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermOrgRead)
	if !ok {
		return
	}
	job, items, err := s.scm.GetImportJob(r.Context(), org.ID, r.PathValue("jobID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if items == nil {
		items = []scm.ImportJobItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": job, "items": items})
}
