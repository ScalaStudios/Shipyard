package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestArtifactUploadRejectsForeignRunAndJob(t *testing.T) {
	w := newAuthzWorld(t)
	owner := w.session(w.owner)
	def := must(w.s.pipelines.UpsertDefinition(w.ctx, w.pA2.ID, w.owner.ID, "ci", "jobs:\n  build:\n    steps: [{run: \"true\"}]\n"))
	sibling := must(w.s.pipelines.StartRun(w.ctx, w.orgA.ID, w.pA2.ID, def.ID, w.owner.ID, "manual", "", "", ""))
	siblingJobs := must(w.s.pipelines.ListJobs(w.ctx, sibling.ID))
	upload := "/api/v1/orgs/" + w.orgA.ID + "/projects/" + w.pA.ID + "/artifacts?name=out.txt"
	missing := "00000000-0000-4000-8000-000000000000"

	notFound := w.call(owner, "POST", upload+"&run_id="+missing, "x")
	if notFound.Code != http.StatusNotFound {
		t.Fatalf("nonexistent run: got %d %s", notFound.Code, notFound.Body.String())
	}
	for name, query := range map[string]string{
		"other org run":            "&run_id=" + w.b["run"],
		"other org job":            "&job_id=" + w.b["job"],
		"sibling project run":      "&run_id=" + sibling.ID,
		"sibling project job":      "&job_id=" + siblingJobs[0].ID,
		"own run with foreign job": "&run_id=" + w.a["run"] + "&job_id=" + w.b["job"],
		"foreign run with own job": "&run_id=" + w.b["run"] + "&job_id=" + w.a["job"],
		"nonexistent job":          "&job_id=" + missing,
		"malformed run id":         "&run_id=not-a-uuid",
		"malformed job id":         "&job_id=1'--",
		"own run with sibling job": "&run_id=" + w.a["run"] + "&job_id=" + siblingJobs[0].ID,
		"sibling run with own job": "&run_id=" + sibling.ID + "&job_id=" + w.a["job"],
		"other org run and job":    "&run_id=" + w.b["run"] + "&job_id=" + w.b["job"],
	} {
		rec := w.call(owner, "POST", upload+query, "x")
		if rec.Code != notFound.Code || rec.Body.String() != notFound.Body.String() {
			t.Errorf("%s: got %d %q, want %d %q", name, rec.Code, rec.Body.String(), notFound.Code, notFound.Body.String())
		}
	}
	var linked int
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FROM artifacts WHERE project_id = $1 AND name = 'out.txt'`, w.pA.ID).Scan(&linked))
	if linked != 0 {
		t.Fatalf("rejected uploads created %d artifacts", linked)
	}

	rec := w.call(owner, "POST", upload+"&job_id="+w.a["job"], "x")
	var out struct {
		Artifact struct {
			RunID string `json:"run_id"`
			JobID string `json:"job_id"`
		} `json:"artifact"`
	}
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("own job upload: got %d %s", rec.Code, rec.Body.String())
	}
	if out.Artifact.RunID != w.a["run"] || out.Artifact.JobID != w.a["job"] {
		t.Fatalf("own job upload linked to %+v", out.Artifact)
	}
}

func TestRunnerArtifactUploadRequiresLeasedJob(t *testing.T) {
	w := newAuthzWorld(t)
	regToken, _, err := w.s.runners.CreateRegistrationToken(w.ctx, w.orgA.ID, w.owner.ID, time.Hour, false)
	w.noErr(err)
	runner, token, err := w.s.runners.Register(w.ctx, regToken, "iso-runner", nil, nil, false)
	w.noErr(err)
	send := func(jobID string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/v1/runner/jobs/"+jobID+"/artifacts?name=r.txt", strings.NewReader("x"))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, req)
		return rec
	}

	missing := send("00000000-0000-4000-8000-000000000000")
	if missing.Code != http.StatusForbidden {
		t.Fatalf("nonexistent job: got %d %s", missing.Code, missing.Body.String())
	}
	for name, jobID := range map[string]string{"other org job": w.b["job"], "own org job not leased": w.a["job"], "malformed": "not-a-uuid"} {
		rec := send(jobID)
		if rec.Code != missing.Code || rec.Body.String() != missing.Body.String() {
			t.Errorf("%s: got %d %q, want %d %q", name, rec.Code, rec.Body.String(), missing.Code, missing.Body.String())
		}
	}

	must(w.s.pool.Exec(w.ctx, `UPDATE jobs SET runner_id = $1, status = 'leased' WHERE id = $2`, runner.ID, w.a["job"]))
	if rec := send(w.a["job"]); rec.Code != http.StatusCreated {
		t.Fatalf("leased job upload: got %d %s", rec.Code, rec.Body.String())
	}
	must(w.s.pool.Exec(w.ctx, `UPDATE jobs SET status = 'succeeded' WHERE id = $1`, w.a["job"]))
	if rec := send(w.a["job"]); rec.Code != missing.Code || rec.Body.String() != missing.Body.String() {
		t.Fatalf("finished job upload: got %d %s", rec.Code, rec.Body.String())
	}
}

func TestArtifactReadsAreProjectScoped(t *testing.T) {
	w := newAuthzWorld(t)
	owner := w.session(w.owner)
	PA := "/api/v1/orgs/" + w.orgA.ID + "/projects/" + w.pA.ID
	PA2 := "/api/v1/orgs/" + w.orgA.ID + "/projects/" + w.pA2.ID

	missing := w.call(owner, "GET", PA+"/artifacts/00000000-0000-4000-8000-000000000000/download", "")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("nonexistent artifact: got %d %s", missing.Code, missing.Body.String())
	}
	for name, path := range map[string]string{
		"other org artifact":       PA + "/artifacts/" + w.b["artifact"] + "/download",
		"sibling project artifact": PA2 + "/artifacts/" + w.a["artifact"] + "/download",
		"malformed artifact id":    PA + "/artifacts/not-a-uuid/download",
	} {
		rec := w.call(owner, "GET", path, "")
		if rec.Code != missing.Code || rec.Body.String() != missing.Body.String() {
			t.Errorf("%s: got %d %q, want %d %q", name, rec.Code, rec.Body.String(), missing.Code, missing.Body.String())
		}
	}
	if rec := w.call(owner, "GET", PA+"/artifacts/"+w.a["artifact"]+"/download", ""); rec.Code != http.StatusOK || rec.Body.String() != "alpha" {
		t.Fatalf("own artifact download: got %d %q", rec.Code, rec.Body.String())
	}

	rec := w.call(owner, "GET", PA2+"/artifacts", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), w.a["artifact"]) || strings.Contains(rec.Body.String(), w.b["artifact"]) {
		t.Fatalf("sibling project list leaks artifacts: %d %s", rec.Code, rec.Body.String())
	}
	rec = w.call(owner, "GET", "/api/v1/orgs/"+w.orgA.ID+"/registry/artifacts", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), w.a["artifact"]) || strings.Contains(rec.Body.String(), w.b["artifact"]) {
		t.Fatalf("org artifact list: %d %s", rec.Code, rec.Body.String())
	}
}
