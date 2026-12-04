package httpapi

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/artifacts"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/audit"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/packages"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/rbac"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/registry"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/releases"
)

func (s *Server) handleListArtifacts(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	list, err := s.artifacts.List(r.Context(), project.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if list == nil {
		list = []artifacts.Artifact{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"artifacts": list})
}

func (s *Server) handleListOrgArtifacts(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	list, err := s.artifacts.ListForOrg(r.Context(), org.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if list == nil {
		list = []artifacts.OrgArtifact{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"artifacts": list})
}

func (s *Server) handleUploadArtifact(w http.ResponseWriter, r *http.Request) {
	org, project, ok := s.projectAccess(w, r, rbac.PermProjectUpdate)
	if !ok {
		return
	}
	name := r.URL.Query().Get("name")
	contentType := r.Header.Get("Content-Type")
	size, err := strconv.ParseInt(r.Header.Get("Content-Length"), 10, 64)
	if err != nil {
		size = -1
	}
	a, err := s.artifacts.Put(r.Context(), org.ID, project.ID, currentUser(r).ID, name, contentType, r.URL.Query().Get("job_id"), r.URL.Query().Get("run_id"), r.Body, size)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"artifact": a})
}

func (s *Server) handleRunnerUploadArtifact(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("jobID")
	orgID, projectID, runID, err := s.runners.ActiveJobScope(r.Context(), currentRunner(r).ID, jobID)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	size, err := strconv.ParseInt(r.Header.Get("Content-Length"), 10, 64)
	if err != nil {
		size = -1
	}
	a, err := s.artifacts.Put(r.Context(), orgID, projectID, "", r.URL.Query().Get("name"), r.Header.Get("Content-Type"), jobID, runID, r.Body, size)
	if errors.Is(err, identity.ErrConflict) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "unchanged"})
		return
	}
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"artifact": a})
}

func (s *Server) handleDownloadArtifact(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	rc, a, err := s.artifacts.Open(r.Context(), project.ID, r.PathValue("artifactID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", a.ContentType)
	w.Header().Set("Digest", a.Digest)
	w.Header().Set("Content-Length", strconv.FormatInt(a.SizeBytes, 10))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": a.Name}))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

type envRequest struct {
	Slug               string `json:"slug"`
	Name               string `json:"name"`
	DeployPipelineSlug string `json:"deploy_pipeline_slug"`
}

func (s *Server) handleListEnvironments(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	list, err := s.releases.ListEnvironments(r.Context(), project.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if list == nil {
		list = []releases.Environment{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"environments": list})
}

func (s *Server) handleCreateEnvironment(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectUpdate)
	if !ok {
		return
	}
	var req envRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	env, err := s.releases.CreateEnvironment(r.Context(), project.ID, req.Slug, req.Name, req.DeployPipelineSlug)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"environment": env})
}

type environmentProtectionRequest struct {
	Protected   bool     `json:"protected"`
	AllowedRefs []string `json:"allowed_refs"`
}

func (s *Server) handleSetEnvironmentProtection(w http.ResponseWriter, r *http.Request) {
	org, project, ok := s.projectAccess(w, r, rbac.PermOrgUpdate)
	if !ok {
		return
	}
	if !tokenAllowsEnvironment(r.Context(), r.PathValue("envID")) {
		writeError(w, http.StatusForbidden, "token is not allowed to manage this environment")
		return
	}
	var req environmentProtectionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	before, after, err := s.releases.SetEnvironmentProtection(r.Context(), project.ID, r.PathValue("envID"), req.Protected, req.AllowedRefs)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	s.recordAudit(r, "environment.protection_updated", "environment", after.ID, org.ID, map[string]any{
		"project_id": project.ID, "environment": after.Slug,
		"before": map[string]any{"protected": before.Protected, "allowed_refs": before.AllowedRefs},
		"after":  map[string]any{"protected": after.Protected, "allowed_refs": after.AllowedRefs},
	})
	writeJSON(w, http.StatusOK, map[string]any{"environment": after})
}

type releaseRequest struct {
	Version     string   `json:"version"`
	Title       string   `json:"title"`
	Notes       string   `json:"notes"`
	RunID       string   `json:"run_id"`
	ArtifactIDs []string `json:"artifact_ids"`
}

func (s *Server) handleListReleases(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	list, err := s.releases.ListReleases(r.Context(), project.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if list == nil {
		list = []releases.Release{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"releases": list})
}

func (s *Server) handleCreateRelease(w http.ResponseWriter, r *http.Request) {
	org, project, ok := s.projectAccess(w, r, rbac.PermProjectUpdate)
	if !ok {
		return
	}
	var req releaseRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	rel, err := s.releases.CreateRelease(r.Context(), org.ID, project.ID, currentUser(r).ID, req.Version, req.Title, req.Notes, req.RunID, req.ArtifactIDs)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"release": rel})
}

type deploymentRequest struct {
	EnvironmentID string `json:"environment_id"`
	ReleaseID     string `json:"release_id"`
}

func (s *Server) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	list, err := s.releases.ListDeployments(r.Context(), project.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if list == nil {
		list = []releases.Deployment{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"deployments": list})
}

func (s *Server) handleCreateDeployment(w http.ResponseWriter, r *http.Request) {
	org, project, ok := s.projectAccess(w, r, rbac.PermProjectUpdate)
	if !ok {
		return
	}
	var req deploymentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if !tokenAllowsEnvironment(r.Context(), req.EnvironmentID) {
		writeError(w, http.StatusForbidden, "token is not allowed to deploy to this environment")
		return
	}
	trust := runTrust(r.Context(), org.Role)
	dep, slug, err := s.releases.CreateDeployment(r.Context(), project.ID, req.EnvironmentID, req.ReleaseID, currentUser(r).ID, trust.ProtectedAuthority)
	if errors.Is(err, identity.ErrForbidden) {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	s.recordAudit(r, "deployment.created", "deployment", dep.ID, org.ID, map[string]any{"project_id": project.ID, "environment_id": dep.EnvironmentID, "release_id": dep.ReleaseID})
	if slug == "" {
		writeJSON(w, http.StatusCreated, map[string]any{"deployment": dep})
		return
	}
	def, err := s.pipelines.GetDefinitionBySlug(r.Context(), project.ID, slug)
	if err != nil {
		writeError(w, http.StatusBadRequest, "environment deploy pipeline not found")
		return
	}
	var gitRef, gitSHA string
	_ = s.pool.QueryRow(r.Context(), `
		SELECT src.git_ref, src.git_sha FROM releases rel JOIN pipeline_runs src ON src.id = rel.run_id
		WHERE rel.id = $1 AND rel.project_id = $2 AND src.event <> 'pull_request' AND src.scm_pr_number = 0
	`, dep.ReleaseID, project.ID).Scan(&gitRef, &gitSHA)
	run, err := s.pipelines.StartRun(r.Context(), org.ID, project.ID, def.ID, currentUser(r).ID, "deployment", "", gitRef, gitSHA, trust)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	_ = s.pipelines.AdvanceRunGraph(r.Context(), run.ID)
	s.notifySuperseded(run)
	if err := s.releases.AttachDeploymentRun(r.Context(), dep.ID, run.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	dep.RunID = run.ID
	dep.Status = "running"
	writeJSON(w, http.StatusCreated, map[string]any{"deployment": dep})
}

type packageRepoRequest struct {
	Name   string `json:"name"`
	Format string `json:"format"`
}

func (s *Server) handleListPackageRepos(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	list, err := s.packages.ListRepositories(r.Context(), project.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if list == nil {
		list = []packages.Repository{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"repositories": list})
}

func (s *Server) handleListOrgPackageRepos(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	list, err := s.packages.ListRepositoriesForOrg(r.Context(), org.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if list == nil {
		list = []packages.OrgRepository{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"repositories": list})
}

func (s *Server) handleCreatePackageRepo(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectUpdate)
	if !ok {
		return
	}
	var req packageRepoRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	repo, err := s.packages.CreateRepository(r.Context(), project.ID, req.Name, req.Format)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"repository": repo})
}

func (s *Server) handleUpdatePackageRepo(w http.ResponseWriter, r *http.Request) {
	org, project, ok := s.projectAccess(w, r, rbac.PermOrgUpdate)
	if !ok {
		return
	}
	var req struct {
		Public          *bool     `json:"public"`
		AllowedPackages *[]string `json:"allowed_packages"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	repo, err := s.packages.GetRepository(r.Context(), project.ID, r.PathValue("repoID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if req.AllowedPackages != nil {
		if repo, err = s.packages.SetRepositoryAllowedPackages(r.Context(), project.ID, repo.ID, *req.AllowedPackages); err != nil {
			mapIdentityError(w, err)
			return
		}
	}
	if req.Public != nil {
		if repo, err = s.packages.SetRepositoryPublic(r.Context(), project.ID, repo.ID, *req.Public); err != nil {
			mapIdentityError(w, err)
			return
		}
	}
	user := currentUser(r)
	_ = s.audit.Record(r.Context(), audit.Event{ActorUserID: &user.ID, Action: "package_repository.visibility_changed", ResourceType: "package_repository", ResourceID: repo.ID, OrganizationID: &org.ID, ProjectID: &project.ID, IP: clientIP(r), UserAgent: r.UserAgent(), Metadata: map[string]any{"public": repo.Public, "allowed_packages": repo.AllowedPackages}})
	writeJSON(w, http.StatusOK, map[string]any{"repository": repo})
}

func (s *Server) handleListPackageVersions(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	repo, err := s.packages.GetRepository(r.Context(), project.ID, r.PathValue("repoID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	list, err := s.packages.ListVersions(r.Context(), repo.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if list == nil {
		list = []packages.Version{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": list})
}

func (s *Server) handlePublishPackage(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectUpdate)
	if !ok {
		return
	}
	repo, err := s.packages.GetRepository(r.Context(), project.ID, r.PathValue("repoID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	name := r.URL.Query().Get("name")
	version := r.URL.Query().Get("version")
	size, err := strconv.ParseInt(r.Header.Get("Content-Length"), 10, 64)
	if err != nil {
		size = -1
	}
	v, err := s.packages.Publish(r.Context(), repo.ID, name, version, "", r.Body, size, nil)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"version": v})
}

func (s *Server) handleListOCIRepos(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	list, err := s.registry.ListRepositories(r.Context(), project.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repositories": list})
}

func (s *Server) handleListOrgOCIRepos(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	list, err := s.registry.ListRepositoriesForOrg(r.Context(), org.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if list == nil {
		list = []registry.OrgRepository{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"repositories": list})
}

func (s *Server) handlePutOCIManifest(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectUpdate)
	if !ok {
		return
	}
	repo, err := s.registry.EnsureRepository(r.Context(), project.ID, r.PathValue("name"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	raw, err := readBodyLimited(r, 8<<20)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	m, err := s.registry.PutManifest(r.Context(), repo.ID, r.Header.Get("Content-Type"), r.PathValue("tag"), raw)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"manifest": m})
}

func (s *Server) handleListOCITags(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	repo, err := s.registry.GetRepository(r.Context(), project.ID, r.PathValue("name"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	tags, err := s.registry.ListTags(r.Context(), repo.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if tags == nil {
		tags = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": tags})
}
