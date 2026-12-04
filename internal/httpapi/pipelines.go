package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/access"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/orgs"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/pipeline"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/rbac"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/runners"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/scm"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/version"
)

type pipelineRequest struct {
	Slug string `json:"slug"`
	YAML string `json:"yaml"`
}

func (s *Server) handleListPipelines(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	list, err := s.pipelines.ListDefinitions(r.Context(), project.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if list == nil {
		list = []pipeline.Definition{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"pipelines": list})
}

func (s *Server) handleUpsertPipeline(w http.ResponseWriter, r *http.Request) {
	org, project, ok := s.projectAccess(w, r, rbac.PermProjectUpdate)
	if !ok {
		return
	}
	var req pipelineRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	def, err := s.pipelines.UpsertDefinition(r.Context(), project.ID, currentUser(r).ID, req.Slug, req.YAML, runTrust(r.Context(), org.Role))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pipeline": def})
}

type startRunRequest struct {
	GitRef string `json:"git_ref"`
	GitSHA string `json:"git_sha"`
}

var fullCommitSHA = regexp.MustCompile(`^([0-9a-fA-F]{40}|[0-9a-fA-F]{64})$`)

func (s *Server) handleStartRun(w http.ResponseWriter, r *http.Request) {
	org, project, ok := s.projectAccess(w, r, rbac.PermProjectUpdate)
	if !ok {
		return
	}
	var req startRunRequest
	_ = decodeJSON(r, &req)
	if req.GitSHA != "" && !fullCommitSHA.MatchString(req.GitSHA) {
		writeError(w, http.StatusBadRequest, "git_sha must be the full commit SHA")
		return
	}
	run, err := s.pipelines.StartRun(r.Context(), org.ID, project.ID, r.PathValue("pipelineID"), currentUser(r).ID, "manual", "", req.GitRef, req.GitSHA, runTrust(r.Context(), org.Role))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	_ = s.pipelines.AdvanceRunGraph(r.Context(), run.ID)
	s.notifySuperseded(run)
	if conn, ok := s.leaseConnection(r.Context(), project.ID, ""); ok && run.GitSHA != "" {
		runURL := fmt.Sprintf("%s/pipelines/runs/%s", s.publicURL(r.Context()), run.ID)
		_ = s.scm.AttachRunSCM(r.Context(), run.ID, conn.ID, 0, "", runURL)
		_ = scm.PostCommitStatus(r.Context(), scm.StatusInput{
			Connection: conn, GitSHA: run.GitSHA, State: "pending", TargetURL: runURL,
			Description: fmt.Sprintf("Run #%d started", run.Number),
		})
	}
	pipelineSlugOrID := r.PathValue("pipelineID")
	if def, derr := s.pipelines.GetDefinition(r.Context(), project.ID, run.PipelineID); derr == nil && def.Slug != "" {
		pipelineSlugOrID = def.Slug
	}
	s.fanoutNotify(r.Context(), org.ID, project.ID, "run.started",
		fmt.Sprintf("Build started · #%d", run.Number),
		fmt.Sprintf("%s started a run of %s", currentUser(r).Username, pipelineSlugOrID),
		"/pipelines/runs/"+run.ID,
		run.Number, "started", run.GitRef, run.GitSHA, project.Slug,
	)
	writeJSON(w, http.StatusCreated, map[string]any{"run": run})
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	list, err := s.pipelines.ListRuns(r.Context(), project.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if list == nil {
		list = []pipeline.Run{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": list})
}

func (s *Server) handleListOrgRuns(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	list, err := s.pipelines.ListRunsForOrg(r.Context(), org.ID, int(queryInt64(r, "limit", 25)))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if list == nil {
		list = []pipeline.OrgRun{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": list})
}

func (s *Server) handleGetOrgRun(w http.ResponseWriter, r *http.Request) {
	org, ok := s.orgAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	run, err := s.pipelines.GetRunForOrg(r.Context(), org.ID, r.PathValue("runID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run})
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	run, err := s.pipelines.GetRun(r.Context(), project.ID, r.PathValue("runID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	jobs, err := s.pipelines.ListJobs(r.Context(), run.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if jobs == nil {
		jobs = []pipeline.Job{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run, "jobs": jobs})
}

func (s *Server) handleCancelRun(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectUpdate)
	if !ok {
		return
	}
	if err := s.pipelines.CancelRun(r.Context(), project.ID, r.PathValue("runID")); err != nil {
		if errors.Is(err, identity.ErrConflict) {
			writeError(w, http.StatusConflict, "run already finished")
			return
		}
		mapIdentityError(w, err)
		return
	}
	go s.maybeNotifyRunFinished(r.PathValue("runID"))
	writeJSON(w, http.StatusOK, map[string]any{"status": "canceled"})
}

func (s *Server) handleListRunJobs(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	run, err := s.pipelines.GetRun(r.Context(), project.ID, r.PathValue("runID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	jobs, err := s.pipelines.ListJobs(r.Context(), run.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if jobs == nil {
		jobs = []pipeline.Job{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (s *Server) handleJobLogs(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.projectAccess(w, r, rbac.PermProjectRead)
	if !ok {
		return
	}
	after := queryInt64(r, "after", 0)
	logs, err := s.runners.ListLogs(r.Context(), project.ID, r.PathValue("jobID"), after, jobLogPageSize+1)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	hasMore := len(logs) > jobLogPageSize
	logs = logs[:min(len(logs), jobLogPageSize)]
	if len(logs) > 0 {
		after = logs[len(logs)-1]["seq"].(int64)
	}
	if r.URL.Query().Get("ansi") == "strip" {
		for _, l := range logs {
			l["line"] = stripANSI(l["line"].(string))
		}
	}
	if logs == nil {
		logs = []map[string]any{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs, "next_after": after, "has_more": hasMore})
}

const jobLogPageSize = 1000

var ansiSequence = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[ -/]*[0-~]|[\x00-\x08\x0b-\x1f\x7f]`)

func stripANSI(line string) string {
	return ansiSequence.ReplaceAllString(line, "")
}

func (s *Server) handleListRunners(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	var list []runners.Runner
	var err error
	if user.IsAdmin {
		list, err = s.runners.List(r.Context())
	} else {
		var orgIDs []string
		var memberships []orgs.Organization
		memberships, err = s.orgs.ListOrganizations(r.Context(), user.ID)
		memberships = filterOrgsForToken(r.Context(), memberships)
		if err == nil {
			for _, org := range memberships {
				orgIDs = append(orgIDs, org.ID)
			}
			list, err = s.runners.ListForOrgs(r.Context(), orgIDs)
		}
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if tok := tokenFrom(r.Context()); tok != nil && !tok.Legacy() {
		for i := range list {
			if job := list[i].CurrentJob; job != nil && (!tok.Allows(access.PipelinesRead) || !tok.AllowsProject(list[i].OrganizationID, job.ProjectID)) {
				list[i].CurrentJob = nil
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runners": list, "server_version": version.Version})
}

type regTokenRequest struct {
	OrganizationID string `json:"organization_id"`
	TTL            string `json:"ttl"`
	Untrusted      bool   `json:"untrusted"`
}

func (s *Server) handleCreateRunnerRegToken(w http.ResponseWriter, r *http.Request) {
	var req regTokenRequest
	_ = decodeJSON(r, &req)
	ttl := 1 * time.Hour
	if req.TTL != "" {
		if d, err := time.ParseDuration(req.TTL); err == nil {
			ttl = d
		}
	}
	orgID, ok := s.requireRunnerScope(w, r, req.OrganizationID)
	if !ok {
		return
	}
	token, expires, err := s.runners.CreateRegistrationToken(r.Context(), orgID, currentUser(r).ID, ttl, req.Untrusted)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	s.recordAudit(r, "runner.registration_token_created", "organization", orgID, orgID, map[string]any{"expires_at": expires, "untrusted": req.Untrusted})
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":      token,
		"expires_at": expires,
		"api_url":    s.apiBaseURL(r),
		"curl_command": fmt.Sprintf(
			"curl -fsSL %q | bash",
			s.apiBaseURL(r)+"/api/v1/runners/install.sh?token="+url.QueryEscape(token)+"&name=runner-1&labels=linux&url="+url.QueryEscape(s.apiBaseURL(r)),
		),
	})
}
