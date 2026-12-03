package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/orgs"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/rbac"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/runners"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/scm"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/settings"
)

const secretsPipeline = `
jobs:
  build:
    secrets: [ORG_TOKEN, BUILD_KEY, SIBLING_KEY, VICTIM_KEY]
    steps: [{run: "true"}]
  plain:
    steps: [{run: "true"}]
  staging:
    environment: staging
    secrets: [DEPLOY_KEY]
    steps: [{run: "true"}]
  prod:
    environment: production
    secrets: [deploy_key, BUILD_KEY]
    steps: [{run: "true"}]
`

type secretsWorld struct {
	*authzWorld
	org                orgs.Organization
	project            orgs.Project
	pipelineID         string
	prodID, stagingID  string
	runnerA, runnerB   string
	forkRunner         string
	connectionID, hook string
	base               string
	forge              string
	heads              sync.Map
}

type leaseOutcome struct {
	secrets map[string]map[string]string
	failed  map[string]string
}

func newSecretsWorld(t *testing.T) *secretsWorld {
	t.Helper()
	s, id := newDBTestServer(t)
	w := &secretsWorld{authzWorld: &authzWorld{t: t, ctx: t.Context(), s: s, h: s.Handler(), id: id}}
	ctx := w.ctx
	user := func(name string) identity.User {
		return must(s.identity.CreateUser(ctx, name+id, name+id+"@example.test", "", "correct-horse-battery"))
	}
	w.owner, w.maint, w.dev, w.victim = user("sowner"), user("smaint"), user("sdev"), user("svictim")
	w.org = must(s.orgs.CreateOrganization(ctx, w.owner.ID, "sec-a"+id, "A", ""))
	other := must(s.orgs.CreateOrganization(ctx, w.victim.ID, "sec-b"+id, "B", ""))
	w.noErr(s.orgs.AddMember(ctx, w.org.ID, w.maint.ID, rbac.RoleMaintainer))
	w.noErr(s.orgs.AddMember(ctx, w.org.ID, w.dev.ID, rbac.RoleDeveloper))
	w.project = must(s.orgs.CreateProject(ctx, w.owner.ID, w.org.ID, "app", "App", ""))
	sibling := must(s.orgs.CreateProject(ctx, w.owner.ID, w.org.ID, "sibling", "Sibling", ""))
	victim := must(s.orgs.CreateProject(ctx, w.victim.ID, other.ID, "victim", "Victim", ""))
	w.base = "/api/v1/orgs/" + w.org.ID + "/projects/" + w.project.ID

	prod := must(s.releases.CreateEnvironment(ctx, w.project.ID, "production", "Production", "ci"))
	staging := must(s.releases.CreateEnvironment(ctx, w.project.ID, "staging", "Staging", ""))
	siblingProd := must(s.releases.CreateEnvironment(ctx, sibling.ID, "production", "Production", ""))
	w.prodID, w.stagingID = prod.ID, staging.ID
	for _, sec := range []struct{ org, project, env, name, value string }{
		{w.org.ID, "", "", "ORG_TOKEN", "org-a-token-SVAL"},
		{w.org.ID, w.project.ID, "", "BUILD_KEY", "app-build-key-SVAL"},
		{w.org.ID, w.project.ID, staging.ID, "DEPLOY_KEY", "staging-deploy-key-SVAL"},
		{w.org.ID, w.project.ID, prod.ID, "DEPLOY_KEY", "prod/deploy+key&SVAL=1"},
		{w.org.ID, sibling.ID, "", "SIBLING_KEY", "sibling-key-SVAL"},
		{w.org.ID, sibling.ID, siblingProd.ID, "DEPLOY_KEY", "sibling-prod-deploy-SVAL"},
		{other.ID, "", "", "ORG_TOKEN", "org-b-token-SVAL"},
		{other.ID, victim.ID, "", "VICTIM_KEY", "victim-key-SVAL"},
	} {
		must(s.secrets.Put(ctx, sec.org, sec.project, sec.env, w.owner.ID, sec.name, sec.value))
	}

	w.savePipeline(w.session(w.owner))
	w.runnerA = w.registerRunner(w.org.ID, "runner-a", false)
	w.runnerB = w.registerRunner(other.ID, "runner-b", false)
	w.forkRunner = w.registerRunner(w.org.ID, "runner-fork", true)
	w.hook = "hook-secret-" + id
	w.noErr(s.settings.Set(ctx, settings.KeyEgressAllow, "127.0.0.1", false, ""))
	forge := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		ref, ok := strings.CutPrefix(r.URL.Path, "/api/v1/repos/acme/app/git/")
		sha, found := w.heads.Load(ref)
		if !ok || !found || r.Header.Get("Authorization") != "Bearer scm-token" {
			http.NotFound(rw, r)
			return
		}
		fmt.Fprintf(rw, `[{"ref":%q,"object":{"sha":%q,"type":"commit"}}]`, ref, sha)
	}))
	t.Cleanup(forge.Close)
	w.forge = forge.URL
	conn := must(s.scm.Create(ctx, scm.CreateInput{OrganizationID: w.org.ID, ProjectID: w.project.ID, Provider: "gitea", Name: "origin", BaseURL: w.forge, RepoOwner: "acme", RepoName: "app", AccessToken: "scm-token", WebhookSecret: w.hook, ActorID: w.owner.ID}))
	w.connectionID = conn.ID
	return w
}

func (w *secretsWorld) savePipeline(cred string) {
	w.t.Helper()
	body, _ := json.Marshal(map[string]string{"slug": "ci", "yaml": secretsPipeline})
	rec := w.call(cred, "POST", w.base+"/pipelines", string(body))
	var out struct{ Pipeline struct{ ID string } }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		w.t.Fatalf("save pipeline: %d %s", rec.Code, rec.Body.String())
	}
	w.pipelineID = out.Pipeline.ID
}

func (w *secretsWorld) registerRunner(orgID, name string, untrusted bool) string {
	w.t.Helper()
	reg, _, err := w.s.runners.CreateRegistrationToken(w.ctx, orgID, w.owner.ID, time.Hour, untrusted)
	w.noErr(err)
	_, token, err := w.s.runners.Register(w.ctx, reg, name+w.id, []string{"linux"}, nil, false)
	w.noErr(err)
	return token
}

func (w *secretsWorld) manualRun(cred, ref string) string {
	w.t.Helper()
	rec := w.call(cred, "POST", w.base+"/pipelines/"+w.pipelineID+"/runs", `{"git_ref":"`+ref+`","git_sha":"`+strings.Repeat("b", 40)+`"}`)
	var out struct{ Run struct{ ID string } }
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		w.t.Fatalf("start run: %d %s", rec.Code, rec.Body.String())
	}
	return out.Run.ID
}

func (w *secretsWorld) webhook(event, payload string) string {
	w.t.Helper()
	mac := hmac.New(sha256.New, []byte(w.hook))
	mac.Write([]byte(payload))
	req := httptest.NewRequest("POST", "/api/v1/webhooks/gitea?connection_id="+w.connectionID, strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Gitea-Event", event)
	req.Header.Set("X-Gitea-Delivery", fmt.Sprintf("delivery-%d", webhookSeq.Add(1)))
	req.Header.Set("X-Gitea-Signature", hex.EncodeToString(mac.Sum(nil)))
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, req)
	var out struct {
		RunID string `json:"run_id"`
	}
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.RunID == "" {
		w.t.Fatalf("webhook %s: %d %s", event, rec.Code, rec.Body.String())
	}
	return out.RunID
}

var webhookSeq atomic.Int64

func (w *secretsWorld) push(ref string) string {
	sha := fmt.Sprintf("%040x", webhookSeq.Add(1))
	w.heads.Store(ref, sha)
	return w.pushSHA(ref, sha)
}

func (w *secretsWorld) pushSHA(ref, sha string) string {
	return w.webhook("push", fmt.Sprintf(`{"ref":%q,"after":%q,"repository":{"name":"app","owner":{"login":"acme"}}}`, ref, sha))
}

func (w *secretsWorld) pullRequest(headRepoID int, headRepo string) string {
	return w.webhook("pull_request", fmt.Sprintf(`{"action":"opened","number":7,"pull_request":{"number":7,"title":"change",
		"head":{"ref":"main","sha":%q,"repo":{"id":%d,"full_name":%q}},
		"base":{"ref":"main","sha":%q,"repo":{"id":1,"full_name":"acme/app"}}},
		"repository":{"name":"app","owner":{"login":"acme"}}}`, strings.Repeat("d", 40), headRepoID, headRepo, strings.Repeat("e", 40)))
}

func (w *secretsWorld) lease(runnerToken string) *runners.LeaseJob {
	w.t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/runner/jobs/lease", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+runnerToken)
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, req)
	if rec.Code == http.StatusNoContent {
		return nil
	}
	var out struct{ Job runners.LeaseJob }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		w.t.Fatalf("lease: %d %s", rec.Code, rec.Body.String())
	}
	return &out.Job
}

func (w *secretsWorld) drain(runID string) leaseOutcome {
	w.t.Helper()
	out := leaseOutcome{secrets: map[string]map[string]string{}, failed: map[string]string{}}
	for _, runner := range []string{w.runnerA, w.forkRunner} {
		for job := w.lease(runner); job != nil; job = w.lease(runner) {
			if job.RunID != runID {
				w.t.Fatalf("leased job %s of run %s while draining %s", job.Name, job.RunID, runID)
			}
			out.secrets[job.Name] = job.Secrets
			must(w.s.runners.CompleteJob(w.ctx, job.ID, job.LeaseID, "succeeded", ""))
		}
	}
	rows, err := w.s.pool.Query(w.ctx, `SELECT name, error_message FROM jobs WHERE run_id = $1 AND status = 'failed'`, runID)
	w.noErr(err)
	defer rows.Close()
	for rows.Next() {
		var name, msg string
		w.noErr(rows.Scan(&name, &msg))
		out.failed[name] = msg
	}
	return out
}

func (o leaseOutcome) got(t *testing.T, job string, want map[string]string) {
	t.Helper()
	if msg, failed := o.failed[job]; failed {
		t.Errorf("%s: failed (%s), want secrets %v", job, msg, want)
		return
	}
	got := o.secrets[job]
	if len(got) != len(want) {
		t.Errorf("%s: got secrets %v, want %v", job, got, want)
		return
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got secrets %v, want %v", job, got, want)
			return
		}
	}
}

func (o leaseOutcome) denied(t *testing.T, job, reason string) {
	t.Helper()
	if leaked := o.secrets[job]; len(leaked) > 0 {
		t.Errorf("%s: must not run with secrets, got %v", job, leaked)
	}
	if msg := o.failed[job]; !strings.Contains(msg, reason) {
		t.Errorf("%s: want failure mentioning %q, got %q", job, reason, msg)
	}
}

var (
	appSecrets  = map[string]string{"ORG_TOKEN": "org-a-token-SVAL", "BUILD_KEY": "app-build-key-SVAL"}
	stagingKeys = map[string]string{"DEPLOY_KEY": "staging-deploy-key-SVAL"}
	prodKeys    = map[string]string{"DEPLOY_KEY": "prod/deploy+key&SVAL=1", "BUILD_KEY": "app-build-key-SVAL"}
)

func (w *secretsWorld) protect(cred string, refs ...string) int {
	w.t.Helper()
	body, _ := json.Marshal(map[string]any{"protected": true, "allowed_refs": refs})
	return w.call(cred, "PUT", w.base+"/environments/"+w.prodID+"/protection", string(body)).Code
}

func TestPipelineSecretsDeveloperCannotReachProtectedEnvironment(t *testing.T) {
	w := newSecretsWorld(t)
	o := w.drain(w.manualRun(w.session(w.dev), "refs/heads/main"))
	o.got(t, "build", appSecrets)
	o.got(t, "plain", nil)
	o.got(t, "staging", stagingKeys)
	o.denied(t, "prod", "protected")

	o = w.drain(w.manualRun(w.session(w.maint), "refs/heads/main"))
	o.got(t, "prod", prodKeys)
	o.got(t, "build", appSecrets)

	var released, denied int
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FILTER (WHERE action = 'secrets.released'), count(*) FILTER (WHERE action = 'environment.denied')
		FROM audit_events WHERE organization_id = $1`, w.org.ID).Scan(&released, &denied))
	if released == 0 || denied == 0 {
		t.Errorf("audit: released=%d denied=%d", released, denied)
	}
	var leaked int
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FROM audit_events WHERE organization_id = $1 AND metadata::text LIKE '%SVAL%'`, w.org.ID).Scan(&leaked))
	if leaked != 0 {
		t.Errorf("audit metadata contains secret values")
	}
}

func TestPipelineSecretsTokenRestrictions(t *testing.T) {
	w := newSecretsWorld(t)
	runOnly := w.token(w.maint, []string{"pipelines:run"}, []string{w.org.ID}, nil, nil)
	o := w.drain(w.manualRun(runOnly, "refs/heads/main"))
	o.got(t, "staging", stagingKeys)
	o.denied(t, "prod", "protected")

	stagingOnly := w.token(w.maint, []string{"pipelines:run", "deployments:write"}, []string{w.org.ID}, nil, []string{w.stagingID})
	o = w.drain(w.manualRun(stagingOnly, "refs/heads/main"))
	o.got(t, "staging", stagingKeys)
	o.got(t, "build", appSecrets)
	o.denied(t, "prod", "token")

	prodOnly := w.token(w.maint, []string{"pipelines:run", "deployments:write"}, []string{w.org.ID}, nil, []string{w.prodID})
	o = w.drain(w.manualRun(prodOnly, "refs/heads/main"))
	o.got(t, "prod", prodKeys)
	o.denied(t, "staging", "token")

	devToken := w.token(w.dev, []string{"pipelines:run", "deployments:write"}, []string{w.org.ID}, nil, nil)
	o = w.drain(w.manualRun(devToken, "refs/heads/main"))
	o.denied(t, "prod", "protected")
}

func TestPipelineSecretsAllowedRefsUseTheRealTrigger(t *testing.T) {
	w := newSecretsWorld(t)
	if code := w.protect(w.session(w.maint), "main"); code != http.StatusForbidden {
		t.Errorf("maintainer changed environment protection: %d", code)
	}
	if code := w.protect(w.session(w.owner), "main"); code != http.StatusOK {
		t.Fatalf("owner set protection: %d", code)
	}
	if n := w.auditCount("environment.protection_updated", w.owner.ID); n != 1 {
		t.Errorf("protection change audited %d times", n)
	}

	o := w.drain(w.push("refs/heads/feature"))
	o.got(t, "build", appSecrets)
	o.got(t, "staging", stagingKeys)
	o.denied(t, "prod", "allowed refs")

	o = w.drain(w.push("refs/heads/main"))
	o.got(t, "prod", prodKeys)

	o = w.drain(w.manualRun(w.session(w.maint), "refs/heads/feature"))
	o.denied(t, "prod", "allowed refs")

	o = w.drain(w.push("refs/tags/v1.0.0"))
	o.denied(t, "prod", "allowed refs")
}

func TestPipelineSecretsPullRequests(t *testing.T) {
	w := newSecretsWorld(t)
	w.protect(w.session(w.owner), "main")

	o := w.drain(w.pullRequest(1, "acme/app"))
	o.got(t, "build", appSecrets)
	o.got(t, "plain", nil)
	o.denied(t, "staging", "pull request")
	o.denied(t, "prod", "pull request")

	o = w.drain(w.pullRequest(99, "mallory/app"))
	o.got(t, "build", nil)
	o.denied(t, "staging", "pull request")
	o.denied(t, "prod", "pull request")
}

func TestPipelineSecretsDefinitionEditsCannotEscalate(t *testing.T) {
	w := newSecretsWorld(t)
	w.protect(w.session(w.owner), "main")

	queued := w.manualRun(w.session(w.maint), "refs/heads/main")
	widened := strings.Replace(secretsPipeline, "secrets: [ORG_TOKEN, BUILD_KEY, SIBLING_KEY, VICTIM_KEY]", "environment: production\n    secrets: [DEPLOY_KEY, ORG_TOKEN]", 1)
	body, _ := json.Marshal(map[string]string{"slug": "ci", "yaml": widened})
	if rec := w.call(w.session(w.dev), "POST", w.base+"/pipelines", string(body)); rec.Code != http.StatusOK {
		t.Fatalf("dev edit: %d", rec.Code)
	}
	o := w.drain(queued)
	o.got(t, "build", appSecrets)
	o.got(t, "prod", prodKeys)

	o = w.drain(w.push("refs/heads/main"))
	o.denied(t, "build", "protected")
	o.denied(t, "prod", "protected")

	o = w.drain(w.manualRun(w.session(w.maint), "refs/heads/main"))
	o.denied(t, "prod", "protected")

	w.savePipeline(w.session(w.maint))
	o = w.drain(w.push("refs/heads/main"))
	o.got(t, "prod", prodKeys)
}

func TestPipelineSecretsDeploymentUsesReleaseRef(t *testing.T) {
	w := newSecretsWorld(t)
	w.protect(w.session(w.owner), "main")
	source := w.push("refs/heads/main")
	w.drain(source)
	feature := w.push("refs/heads/feature")
	w.drain(feature)
	releases := 0
	deploy := func(cred, runID string) leaseOutcome {
		t.Helper()
		releases++
		rel := must(w.s.releases.CreateRelease(w.ctx, w.org.ID, w.project.ID, w.owner.ID, fmt.Sprintf("1.0.%d", releases), "", "", runID, nil))
		rec := w.deploy(cred, w.prodID, rel.ID)
		var out struct {
			Deployment struct {
				RunID string `json:"run_id"`
			}
		}
		if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Deployment.RunID == "" {
			t.Fatalf("deploy: %d %s", rec.Code, rec.Body.String())
		}
		return w.drain(out.Deployment.RunID)
	}
	deploy(w.session(w.maint), source).got(t, "prod", prodKeys)
	deploy(w.session(w.maint), feature).denied(t, "prod", "allowed refs")
}

func (w *secretsWorld) deploy(cred, envID, releaseID string) *httptest.ResponseRecorder {
	w.t.Helper()
	return w.call(cred, "POST", w.base+"/deployments", `{"environment_id":"`+envID+`","release_id":"`+releaseID+`"}`)
}

func TestSCMConnectionWebhookSecretsRequireOrgAdmin(t *testing.T) {
	w := newSecretsWorld(t)
	create := `{"provider":"gitea","name":"shadow","base_url":"` + w.forge + `","repo_owner":"acme","repo_name":"app","access_token":"x","webhook_secret":"chosen-webhook-secret-0123456789"}`
	for _, cred := range []string{w.session(w.dev), w.session(w.maint)} {
		if rec := w.call(cred, "POST", w.base+"/scm/connections", create); rec.Code != http.StatusForbidden {
			t.Errorf("non-admin created connection: %d %s", rec.Code, rec.Body.String())
		}
		if rec := w.call(cred, "POST", w.base+"/scm/connections/"+w.connectionID+"/webhook-secret", ""); rec.Code != http.StatusForbidden {
			t.Errorf("non-admin rotated webhook secret: %d %s", rec.Code, rec.Body.String())
		}
		if rec := w.call(cred, "DELETE", w.base+"/scm/connections/"+w.connectionID, ""); rec.Code != http.StatusForbidden {
			t.Errorf("non-admin deleted connection: %d %s", rec.Code, rec.Body.String())
		}
	}
	rec := w.call(w.session(w.owner), "POST", w.base+"/scm/connections", create)
	var out struct {
		Connection struct{ ID string } `json:"connection"`
	}
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("owner create connection: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.call(w.session(w.owner), "DELETE", w.base+"/scm/connections/"+out.Connection.ID, ""); rec.Code != http.StatusOK {
		t.Fatalf("owner delete connection: %d %s", rec.Code, rec.Body.String())
	}
	if w.auditCount("scm_connection.created", w.owner.ID) != 1 || w.auditCount("scm_connection.deleted", w.owner.ID) != 1 {
		t.Errorf("connection create/delete not audited")
	}
}

func TestWebhookPushAuthorityIsVerifiedOnTheForge(t *testing.T) {
	w := newSecretsWorld(t)
	if code := w.protect(w.session(w.owner), "main"); code != http.StatusOK {
		t.Fatalf("owner protect: %d", code)
	}
	w.drain(w.push("refs/heads/main")).got(t, "prod", prodKeys)
	w.drain(w.pushSHA("refs/heads/main", strings.Repeat("f", 40))).denied(t, "prod", "protected")

	w.hook = "developer-chosen-webhook-secret-" + w.id
	legacy := must(w.s.scm.Create(w.ctx, scm.CreateInput{OrganizationID: w.org.ID, ProjectID: w.project.ID, Provider: "gitea", Name: "shadow", BaseURL: w.forge, RepoOwner: "acme", RepoName: "app", AccessToken: "scm-token", WebhookSecret: w.hook, ActorID: w.dev.ID}))
	w.connectionID = legacy.ID
	w.drain(w.push("refs/heads/main")).denied(t, "prod", "protected")
}

func TestDeploymentsToProtectedEnvironments(t *testing.T) {
	w := newSecretsWorld(t)
	w.protect(w.session(w.owner), "main")
	release := func(runID string) string {
		t.Helper()
		w.drain(runID)
		return must(w.s.releases.CreateRelease(w.ctx, w.org.ID, w.project.ID, w.dev.ID, "r"+runID, "", "", runID, nil)).ID
	}
	bare := must(w.s.releases.CreateRelease(w.ctx, w.org.ID, w.project.ID, w.dev.ID, "bare", "", "", "", nil)).ID
	if rec := w.deploy(w.session(w.dev), w.prodID, bare); rec.Code != http.StatusForbidden {
		t.Errorf("developer deployed to protected environment: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.deploy(w.session(w.dev), w.stagingID, bare); rec.Code != http.StatusCreated {
		t.Errorf("developer deploy to unprotected environment: %d %s", rec.Code, rec.Body.String())
	}

	devBuilt := release(w.manualRun(w.session(w.dev), "refs/heads/main"))
	if rec := w.deploy(w.session(w.maint), w.prodID, devBuilt); rec.Code != http.StatusForbidden {
		t.Errorf("maintainer deployed a developer-built release to production: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.deploy(w.session(w.maint), w.stagingID, devBuilt); rec.Code != http.StatusCreated {
		t.Errorf("maintainer deploy of developer-built release to staging: %d %s", rec.Code, rec.Body.String())
	}
	stagingOnly := w.token(w.maint, []string{"pipelines:run", "deployments:write"}, []string{w.org.ID}, nil, []string{w.stagingID})
	if rec := w.deploy(w.session(w.maint), w.prodID, release(w.manualRun(stagingOnly, "refs/heads/main"))); rec.Code != http.StatusForbidden {
		t.Errorf("release built by a staging-only token reached production: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.deploy(w.session(w.maint), w.prodID, release(w.pullRequest(99, "mallory/app"))); rec.Code != http.StatusForbidden {
		t.Errorf("fork pull request release reached production: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.deploy(w.session(w.maint), w.prodID, release(w.manualRun(w.session(w.maint), "refs/heads/main"))); rec.Code != http.StatusCreated {
		t.Errorf("maintainer deploy of maintainer-built release: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPipelineSecretsRunnerScopeAndMasking(t *testing.T) {
	w := newSecretsWorld(t)
	runID := w.manualRun(w.session(w.maint), "refs/heads/main")
	if job := w.lease(w.runnerB); job != nil {
		t.Fatalf("org B runner leased org A job %s with secrets %v", job.Name, job.Secrets)
	}
	var prod *runners.LeaseJob
	for job := w.lease(w.runnerA); job != nil; job = w.lease(w.runnerA) {
		if job.Name == "prod" {
			prod = job
			continue
		}
		must(w.s.runners.CompleteJob(w.ctx, job.ID, job.LeaseID, "succeeded", ""))
	}
	value := "prod/deploy+key&SVAL=1"
	if prod == nil || prod.RunID != runID || prod.Secrets["DEPLOY_KEY"] != value {
		t.Fatalf("prod job not leased with its secret: %+v", prod)
	}
	lines := []string{
		"plain " + value,
		"basic " + base64.StdEncoding.EncodeToString([]byte("deploy:"+value)),
		"urlsafe " + base64.URLEncoding.EncodeToString([]byte("x"+value)),
		"query ?key=" + url.QueryEscape(value),
		"path /" + url.PathEscape(value),
	}
	for _, line := range lines {
		body, _ := json.Marshal(map[string]string{"lease_id": prod.LeaseID, "stream": "stdout", "line": line})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/runner/jobs/"+prod.ID+"/logs", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+w.runnerA)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("append log: %d %s", rec.Code, rec.Body.String())
		}
	}
	rows, err := w.s.pool.Query(w.ctx, `SELECT line FROM job_logs WHERE job_id = $1 ORDER BY seq`, prod.ID)
	w.noErr(err)
	defer rows.Close()
	stored := 0
	for rows.Next() {
		var line string
		w.noErr(rows.Scan(&line))
		stored++
		if !strings.Contains(line, "***") || strings.Contains(line, "SVAL") || strings.Contains(line, url.QueryEscape(value)) {
			t.Errorf("stored log not masked: %q", line)
		}
	}
	if stored != len(lines) {
		t.Errorf("stored %d of %d log lines", stored, len(lines))
	}
}
