package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/audit"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/githubapp"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/pipeline"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/runners"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/scm"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/secrets/mask"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/version"
)

type runnerRegisterRequest struct {
	Token        string   `json:"token"`
	Name         string   `json:"name"`
	Labels       []string `json:"labels"`
	Capabilities []string `json:"capabilities"`
	Replace      bool     `json:"replace"`
}

func (s *Server) handleRunnerRegister(w http.ResponseWriter, r *http.Request) {
	var req runnerRegisterRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	runner, token, err := s.runners.Register(r.Context(), req.Token, req.Name, req.Labels, req.Capabilities, req.Replace)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"runner": runner, "runner_token": token})
}

func (s *Server) handleDeleteRunner(w http.ResponseWriter, r *http.Request) {
	if err := s.runners.Delete(r.Context(), r.PathValue("runnerID")); err != nil {
		mapIdentityError(w, err)
		return
	}
	s.recordAudit(r, "runner.deleted", "runner", r.PathValue("runnerID"), "", nil)
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
}

func (s *Server) handleRunnerHeartbeat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Labels   []string `json:"labels"`
		Version  string   `json:"version"`
		Platform string   `json:"platform"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
			return
		}
	}
	if len(req.Version) > 64 || len(req.Platform) > 32 || req.Platform != "" && !platformPattern.MatchString(req.Platform) {
		writeError(w, http.StatusBadRequest, "invalid version or platform")
		return
	}
	action, err := s.runners.Heartbeat(r.Context(), currentRunner(r).ID, req.Labels, req.Version, req.Platform)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "server_version": version.Version, "action": action})
}

var platformPattern = regexp.MustCompile(`^[a-z0-9]+-[a-z0-9]+$`)

var runnerPlatforms = map[string]bool{
	"linux-amd64": true, "linux-arm64": true, "darwin-amd64": true, "darwin-arm64": true, "windows-amd64": true,
}

var runnerChecksums sync.Map

func (s *Server) handleRunnerBinary(w http.ResponseWriter, r *http.Request) {
	platform := r.URL.Query().Get("platform")
	if !runnerPlatforms[platform] {
		writeError(w, http.StatusBadRequest, "unsupported platform")
		return
	}
	name := "shipyard-runner-" + platform
	if strings.HasPrefix(platform, "windows-") {
		name += ".exe"
	}
	path := filepath.Join(s.opts.RunnerBinaryDir, name)
	f, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "no runner build for this platform")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	key := path + "@" + info.ModTime().String()
	sum, ok := runnerChecksums.Load(key)
	if !ok {
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		sum, _ = runnerChecksums.LoadOrStore(key, hex.EncodeToString(h.Sum(nil)))
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Shipyard-Version", version.Version)
	w.Header().Set("X-Checksum-Sha256", sum.(string))
	http.ServeContent(w, r, name, info.ModTime(), f)
}

func (s *Server) handleRunnerAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	runner, err := s.runners.Get(r.Context(), r.PathValue("runnerID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if _, ok := s.requireRunnerScope(w, r, runner.OrganizationID); !ok {
		return
	}
	switch req.Action {
	case runners.ActionUpdate, runners.ActionRestart:
		err = s.runners.RequestAction(r.Context(), runner.ID, req.Action)
	case "drain", "resume":
		err = s.runners.SetDrained(r.Context(), runner.ID, req.Action == "drain")
	default:
		writeError(w, http.StatusBadRequest, "action must be update, restart, drain or resume")
		return
	}
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	s.recordAudit(r, "runner."+req.Action, "runner", runner.ID, runner.OrganizationID, map[string]any{"name": runner.Name})
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) handleRunnerLease(w http.ResponseWriter, r *http.Request) {
	for {
		job, err := s.runners.LeaseNextJob(r.Context(), currentRunner(r), 2*time.Minute)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		if job == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		denied := s.fillLeaseContext(r, job)
		if denied == "" {
			writeJSON(w, http.StatusOK, map[string]any{"job": job})
			return
		}
		if _, err := s.runners.CompleteJob(r.Context(), job.ID, job.LeaseID, "failed", denied); err != nil {
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		_ = s.pipelines.AdvanceRunGraph(r.Context(), job.RunID)
		go s.maybeNotifyRunFinished(job.RunID)
	}
}

func (s *Server) fillLeaseContext(r *http.Request, job *runners.LeaseJob) string {
	ctx := r.Context()
	var run runners.LeaseRun
	var orgID, projectID, connectionID string
	var policy pipeline.RunPolicy
	var spec pipeline.JobSpec
	if err := s.pool.QueryRow(ctx, `
		SELECT r.organization_id, r.project_id, r.number, r.event, r.scm_pr_number, r.scm_pr_base_sha, r.scm_pr_title, r.git_ref, r.git_sha,
		       COALESCE(r.scm_connection_id::text,''), p.slug, o.slug,
		       r.trigger_type, r.untrusted, r.protected_authorized, r.trigger_environment_ids::text[], j.spec
		FROM jobs j
		JOIN pipeline_runs r ON r.id = j.run_id
		JOIN projects p ON p.id = r.project_id
		JOIN organizations o ON o.id = r.organization_id
		WHERE j.id = $1
	`, job.ID).Scan(&orgID, &projectID, &run.Number, &run.Event, &run.PRNumber, &run.PRBaseSHA, &run.PRTitle, &run.GitRef, &run.GitSHA,
		&connectionID, &run.ProjectSlug, &run.OrgSlug,
		&policy.TriggerType, &policy.Untrusted, &policy.ProtectedAuthorized, &policy.EnvironmentIDs, &spec); err != nil {
		return "job context could not be loaded"
	}
	run.ID = job.RunID
	job.Run = &run
	policy.Event, policy.GitRef = run.Event, run.GitRef
	if len(spec.Env) > 0 {
		job.Env = spec.Env
	}
	job.Timeout = spec.TimeoutMinutes

	if denied := s.releaseJobSecrets(r, job, orgID, projectID, spec, policy); denied != "" {
		return denied
	}

	conn, ok := s.leaseConnection(ctx, projectID, connectionID)
	if !ok {
		return ""
	}
	cloneURL := scm.CloneURL(conn)
	if cloneURL == "" {
		return ""
	}
	job.Repo = &runners.LeaseRepo{
		CloneURL: cloneURL,
		Username: scm.GitUsername(conn.Provider),
	}
	if !policy.Untrusted {
		job.Repo.Token = conn.AccessToken
	}
	if conn.InstallationID != "" {
		if token, _, err := githubapp.ReadOnlyRepoToken(ctx, s.githubAppConfig(ctx), conn.InstallationID, conn.RepoName); err == nil {
			job.Repo.Token = token
			job.Repo.ShareWithSteps = true
		}
	}
	return ""
}

func (s *Server) releaseJobSecrets(r *http.Request, job *runners.LeaseJob, orgID, projectID string, spec pipeline.JobSpec, policy pipeline.RunPolicy) string {
	ctx := r.Context()
	record := func(action string, meta map[string]any) {
		meta["run_id"], meta["job"], meta["runner_id"], meta["environment"] = job.RunID, job.Name, currentRunner(r).ID, spec.Environment
		_ = s.audit.Record(ctx, audit.Event{Action: action, ResourceType: "job", ResourceID: job.ID, OrganizationID: &orgID, ProjectID: &projectID, IP: clientIP(r), Metadata: meta})
	}
	envID := ""
	if spec.Environment != "" {
		var env pipeline.Protection
		err := s.pool.QueryRow(ctx, `
			SELECT id, protected, allowed_refs FROM environments WHERE project_id = $1 AND slug = $2
		`, projectID, spec.Environment).Scan(&envID, &env.Protected, &env.AllowedRefs)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return "environment could not be checked"
		default:
			if denied := policy.EnvironmentDenied(envID, spec.Environment, env); denied != "" {
				record("environment.denied", map[string]any{"reason": denied})
				return denied
			}
		}
	}
	if s.secrets == nil || spec.Secrets == nil || policy.Untrusted {
		return ""
	}
	values, ids, err := s.secrets.Release(ctx, orgID, projectID, envID, *spec.Secrets)
	if err != nil {
		return "secrets could not be resolved"
	}
	if len(ids) == 0 {
		return ""
	}
	if _, err := s.pool.Exec(ctx, `UPDATE jobs SET secret_ids = $2::uuid[] WHERE id = $1`, job.ID, ids); err != nil {
		return "secrets could not be recorded"
	}
	job.Secrets = values
	record("secrets.released", map[string]any{"names": slices.Sorted(maps.Keys(values))})
	return ""
}

func (s *Server) leaseConnection(ctx context.Context, projectID, connectionID string) (scm.Connection, bool) {
	if connectionID != "" {
		conn, err := s.scm.GetByID(ctx, connectionID)
		if err != nil {
			return scm.Connection{}, false
		}
		return conn, true
	}
	list, err := s.scm.List(ctx, projectID)
	if err != nil {
		return scm.Connection{}, false
	}
	for _, c := range list {
		if !c.Enabled {
			continue
		}
		conn, err := s.scm.Get(ctx, projectID, c.ID)
		if err != nil {
			return scm.Connection{}, false
		}
		return conn, true
	}
	return scm.Connection{}, false
}

type leaseBody struct {
	LeaseID string `json:"lease_id"`
}

func (s *Server) handleRunnerStartJob(w http.ResponseWriter, r *http.Request) {
	var req leaseBody
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if err := s.runners.MarkJobRunning(r.Context(), r.PathValue("jobID"), req.LeaseID); err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "running"})
}

func (s *Server) handleRunnerRenewLease(w http.ResponseWriter, r *http.Request) {
	var req leaseBody
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	status, err := s.runners.RenewLease(r.Context(), currentRunner(r).ID, r.PathValue("jobID"), req.LeaseID, 2*time.Minute)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status})
}

type completeJobRequest struct {
	LeaseID string `json:"lease_id"`
	Status  string `json:"status"`
	Error   string `json:"error"`
}

func (s *Server) handleRunnerCompleteJob(w http.ResponseWriter, r *http.Request) {
	var req completeJobRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	runID, err := s.runners.CompleteJob(r.Context(), r.PathValue("jobID"), req.LeaseID, req.Status, req.Error)
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	_ = s.pipelines.AdvanceRunGraph(r.Context(), runID)
	go s.maybeNotifyRunFinished(runID)
	writeJSON(w, http.StatusOK, map[string]any{"status": req.Status})
}

type appendLogRequest struct {
	LeaseID string `json:"lease_id"`
	StepID  string `json:"step_id"`
	Stream  string `json:"stream"`
	Line    string `json:"line"`
}

func (s *Server) handleRunnerAppendLog(w http.ResponseWriter, r *http.Request) {
	var req appendLogRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	line := req.Line
	if s.secrets != nil {
		values, err := s.secrets.JobValues(r.Context(), r.PathValue("jobID"))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		line = mask.Line(line, mask.Variants(values))
	}
	if err := s.runners.AppendLog(r.Context(), currentRunner(r).ID, r.PathValue("jobID"), req.StepID, req.Stream, line); err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "ok"})
}

type stepStatusRequest struct {
	Status   string `json:"status"`
	ExitCode *int   `json:"exit_code"`
}

func (s *Server) handleRunnerStepStatus(w http.ResponseWriter, r *http.Request) {
	var req stepStatusRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if err := s.runners.UpdateStepStatus(r.Context(), currentRunner(r).ID, r.PathValue("stepID"), req.Status, req.ExitCode); err != nil {
		mapIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": req.Status})
}

func (s *Server) handleRunnerJobSteps(w http.ResponseWriter, r *http.Request) {
	steps, err := s.runners.GetJobSteps(r.Context(), currentRunner(r).ID, r.PathValue("jobID"))
	if err != nil {
		mapIdentityError(w, err)
		return
	}
	if steps == nil {
		steps = []runners.Step{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"steps": steps})
}
