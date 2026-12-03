package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/access"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/discord"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/orgs"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/rbac"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/scm"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/settings"
)

type registeredRoute struct {
	pattern string
	guard   string
}

type authzWorld struct {
	t          *testing.T
	ctx        context.Context
	s          *Server
	h          http.Handler
	id         string
	root       identity.User
	owner      identity.User
	admin      identity.User
	maint      identity.User
	dev        identity.User
	viewer     identity.User
	extra      identity.User
	victim     identity.User
	orgA, orgB orgs.Organization
	pA, pA2    orgs.Project
	pB         orgs.Project
	a, b       map[string]string
}

type authzCase struct {
	name   string
	cred   string
	method string
	path   string
	body   string
	want   int
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func allPermissions() []string {
	var out []string
	for _, d := range access.Registry {
		if !d.AdminOnly {
			out = append(out, string(d.ID))
		}
	}
	return out
}

func registeredRoutes(t *testing.T) []registeredRoute {
	t.Helper()
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`s\.mux\.HandleFunc\("([^"]+)",\s*s\.(\w+)`)
	var out []registeredRoute
	for _, m := range re.FindAllStringSubmatch(string(src), -1) {
		guard := m[2]
		if !strings.HasPrefix(guard, "require") {
			guard = ""
		}
		out = append(out, registeredRoute{pattern: m[1], guard: guard})
	}
	if len(out) < 100 {
		t.Fatalf("parsed only %d routes from server.go", len(out))
	}
	return out
}

func newAuthzWorld(t *testing.T) *authzWorld {
	t.Helper()
	ctx := context.Background()
	s, id := newDBTestServer(t)
	w := &authzWorld{t: t, ctx: ctx, s: s, h: s.Handler(), id: id, a: map[string]string{}, b: map[string]string{}}
	user := func(name string) identity.User {
		return must(s.identity.CreateUser(ctx, name+id, name+id+"@example.test", "", "correct-horse-battery"))
	}
	w.root, w.owner, w.admin, w.maint = user("root"), user("owner"), user("admin"), user("maint")
	w.dev, w.viewer, w.extra, w.victim = user("dev"), user("viewer"), user("extra"), user("victim")
	must(s.pool.Exec(ctx, `UPDATE users SET is_admin = TRUE WHERE id = $1`, w.root.ID))
	w.root.IsAdmin = true
	w.noErr(s.settings.Set(ctx, settings.KeyEgressAllow, "127.0.0.1", false, ""))

	w.orgA = must(s.orgs.CreateOrganization(ctx, w.owner.ID, "authz-a"+id, "A", ""))
	w.orgB = must(s.orgs.CreateOrganization(ctx, w.victim.ID, "authz-b"+id, "B", ""))
	for u, role := range map[*identity.User]rbac.Role{&w.admin: rbac.RoleAdmin, &w.maint: rbac.RoleMaintainer, &w.dev: rbac.RoleDeveloper, &w.viewer: rbac.RoleViewer} {
		w.noErr(s.orgs.AddMember(ctx, w.orgA.ID, u.ID, role))
	}
	w.pA = must(s.orgs.CreateProject(ctx, w.owner.ID, w.orgA.ID, "one", "One", ""))
	w.pA2 = must(s.orgs.CreateProject(ctx, w.owner.ID, w.orgA.ID, "two", "Two", ""))
	w.pB = must(s.orgs.CreateProject(ctx, w.victim.ID, w.orgB.ID, "victim", "Victim", ""))
	w.a = w.seed(w.orgA, w.pA, w.owner, "alpha")
	w.b = w.seed(w.orgB, w.pB, w.victim, "victim")
	return w
}

func (w *authzWorld) noErr(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *authzWorld) seed(org orgs.Organization, p orgs.Project, actor identity.User, tag string) map[string]string {
	w.t.Helper()
	ctx, s := w.ctx, w.s
	out := map[string]string{}
	def := must(s.pipelines.UpsertDefinition(ctx, p.ID, actor.ID, "ci", "jobs:\n  build:\n    steps: [{run: \"true\"}]\n"))
	run := must(s.pipelines.StartRun(ctx, org.ID, p.ID, def.ID, actor.ID, "manual", "", "", ""))
	jobs := must(s.pipelines.ListJobs(ctx, run.ID))
	if len(jobs) == 0 {
		w.t.Fatal("run has no jobs")
	}
	must(s.pool.Exec(ctx, `INSERT INTO job_logs (job_id, seq, stream, line) VALUES ($1, 1, 'stdout', $2)`, jobs[0].ID, tag+"-log-line"))
	sec := must(s.secrets.Put(ctx, org.ID, p.ID, "", actor.ID, strings.ToUpper(tag)+"_TOKEN", tag+"-secret-value"))
	repo := must(s.packages.CreateRepository(ctx, p.ID, "libs", "maven"))
	art := must(s.artifacts.Put(ctx, org.ID, p.ID, actor.ID, tag+".txt", "text/plain", "", "", strings.NewReader(tag), int64(len(tag))))
	env := must(s.releases.CreateEnvironment(ctx, p.ID, "prod", "Prod", ""))
	env2 := must(s.releases.CreateEnvironment(ctx, p.ID, "staging", "Staging", ""))
	rel := must(s.releases.CreateRelease(ctx, org.ID, p.ID, actor.ID, "1.0.0", "v1", "", "", nil))
	cred := must(s.scm.CreateCredential(ctx, scm.CreateCredentialInput{OrganizationID: org.ID, Provider: "gitea", Name: "forge", BaseURL: "http://127.0.0.1:1", AccessToken: tag + "-forge-token", ActorID: actor.ID}))
	conn := must(s.scm.Create(ctx, scm.CreateInput{OrganizationID: org.ID, ProjectID: p.ID, Provider: "gitea", Name: "origin", BaseURL: "http://127.0.0.1:1", RepoOwner: "o", RepoName: "r", AccessToken: tag + "-scm-token", WebhookSecret: tag + "-hook-secret", ActorID: actor.ID}))
	hook := must(s.discord.Create(ctx, discord.CreateInput{OrganizationID: org.ID, Name: "alerts", WebhookURL: "https://discord.com/api/webhooks/1/" + tag + "-discord-url", NotifyOn: []string{"test"}, ActorID: actor.ID}))
	oci := must(s.registry.EnsureRepository(ctx, p.ID, "app"))
	regToken, _, err := s.runners.CreateRegistrationToken(ctx, org.ID, actor.ID, time.Hour, false)
	w.noErr(err)
	runner, _, err := s.runners.Register(ctx, regToken, tag+"-runner", nil, nil, false)
	w.noErr(err)
	rec := w.call(w.session(actor), "POST", "/api/v1/orgs/"+org.ID+"/service-accounts", `{"name":"bot","role":"viewer"}`)
	var sa struct {
		ServiceAccount struct{ ID string } `json:"service_account"`
	}
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &sa) != nil {
		w.t.Fatalf("seed service account: %d %s", rec.Code, rec.Body.String())
	}
	for k, v := range map[string]string{
		"pipeline": def.ID, "run": run.ID, "job": jobs[0].ID, "secret": sec.ID, "repo": repo.ID, "artifact": art.ID,
		"env": env.ID, "env2": env2.ID, "release": rel.ID, "credential": cred.ID, "connection": conn.ID, "discord": hook.ID,
		"oci": oci.ID, "runner": runner.ID, "account": sa.ServiceAccount.ID,
	} {
		out[k] = v
	}
	return out
}

func (w *authzWorld) session(u identity.User) string {
	w.t.Helper()
	token, _, err := w.s.identity.CreateSession(w.ctx, u.ID, time.Hour, "127.0.0.1", "authz-test")
	w.noErr(err)
	return "session:" + token
}

func (w *authzWorld) token(u identity.User, perms []string, orgIDs, projectIDs, envIDs []string) string {
	w.t.Helper()
	in := identity.FineGrainedInput{UserID: u.ID, Name: "authz", Permissions: perms, OrgIDs: orgIDs, ProjectIDs: projectIDs, AllProjects: len(projectIDs) == 0, EnvironmentIDs: envIDs, ExpiresAt: time.Now().Add(time.Hour)}
	w.noErr(w.s.validateTokenScope(w.ctx, u, &in))
	_, plain, err := w.s.identity.CreateFineGrainedToken(w.ctx, in)
	w.noErr(err)
	return plain
}

func (w *authzWorld) call(cred, method, path, body string) *httptest.ResponseRecorder {
	w.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if v, ok := strings.CutPrefix(cred, "session:"); ok {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: v})
	} else if cred != "" {
		req.Header.Set("Authorization", "Bearer "+cred)
	}
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, req)
	return rec
}

func (w *authzWorld) run(cases []authzCase, forbidden ...string) {
	w.t.Helper()
	for _, c := range cases {
		rec := w.call(c.cred, c.method, c.path, c.body)
		if rec.Code != c.want {
			w.t.Errorf("%s: %s %s got %d want %d: %s", c.name, c.method, c.path, rec.Code, c.want, rec.Body.String())
		}
		for _, marker := range forbidden {
			if strings.Contains(rec.Body.String(), marker) {
				w.t.Errorf("%s: response leaks %q: %s", c.name, marker, rec.Body.String())
			}
		}
	}
}

func (w *authzWorld) auditCount(action, actorID string) int {
	w.t.Helper()
	var n int
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FROM audit_events WHERE action = $1 AND actor_user_id = $2`, action, actorID).Scan(&n))
	return n
}

func TestAuthzUnauthenticatedRequestsAreDenied(t *testing.T) {
	s, _ := newDBTestServer(t)
	h := s.Handler()
	public := map[string]bool{
		"GET /healthz":                              true,
		"GET /readyz":                               true,
		"GET /api/v1/system/info":                   true,
		"GET /api/v1/openapi.json":                  true,
		"GET /api/v1/openapi.yaml":                  true,
		"GET /api/docs":                             true,
		"POST /api/v1/auth/register":                true,
		"POST /api/v1/auth/login":                   true,
		"POST /api/v1/auth/logout":                  true,
		"GET /api/v1/auth/oidc/providers":           true,
		"GET /api/v1/auth/oidc/{provider}/start":    true,
		"GET /api/v1/auth/oidc/{provider}/callback": true,
		"GET /api/v1/runners/install.sh":            true,
		"POST /api/v1/runner/register":              true,
		"POST /api/v1/webhooks/{provider}":          true,
	}
	creds := []func(*http.Request){
		func(*http.Request) {},
		func(r *http.Request) { r.Header.Set("Authorization", "Bearer sy_pat_bogus-0000000000000000000000") },
		func(r *http.Request) {
			r.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("nobody:wrong-password")))
		},
		func(r *http.Request) { r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "forged-session-value"}) },
	}
	checked := 0
	for i, rt := range registeredRoutes(t) {
		if public[rt.pattern] {
			continue
		}
		method, path, _ := strings.Cut(rt.pattern, " ")
		for _, set := range creds {
			req := httptest.NewRequest(method, pathParam.ReplaceAllString(path, "x"), strings.NewReader("{}"))
			req.RemoteAddr = fmt.Sprintf("198.18.%d.%d:1", i/250, i%250)
			set(req)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("%s: got %d want 401: %s", rt.pattern, rec.Code, rec.Body.String())
			}
		}
		checked++
	}
	if checked < 90 {
		t.Fatalf("only %d protected routes checked", checked)
	}
}

func TestAuthzFineGrainedTokensDenyByDefault(t *testing.T) {
	w := newAuthzWorld(t)
	everything := w.token(w.owner, allPermissions(), []string{w.orgA.ID}, nil, nil)
	profileOnly := w.token(w.owner, []string{string(access.ProfileRead)}, []string{w.orgA.ID}, nil, nil)
	for _, rt := range registeredRoutes(t) {
		if rt.guard != "requireAuth" && rt.guard != "requireAdmin" {
			continue
		}
		method, path, _ := strings.Cut(rt.pattern, " ")
		path = pathParam.ReplaceAllString(path, "x")
		perm, mapped := routePermissions[rt.pattern]
		if !mapped {
			if rec := w.call(everything, method, path, "{}"); rec.Code != http.StatusForbidden {
				t.Errorf("unmapped %s with a fine-grained token: got %d want 403: %s", rt.pattern, rec.Code, rec.Body.String())
			}
			continue
		}
		if perm == access.ProfileRead {
			continue
		}
		if rec := w.call(profileOnly, method, path, "{}"); rec.Code != http.StatusForbidden {
			t.Errorf("%s needs %s but a profile:read token got %d: %s", rt.pattern, perm, rec.Code, rec.Body.String())
		}
	}
}

func TestAuthzCrossOrgIsolation(t *testing.T) {
	w := newAuthzWorld(t)
	b, a := w.b, w.a
	A := "/api/v1/orgs/" + w.orgA.ID
	B := "/api/v1/orgs/" + w.orgB.ID
	PA := A + "/projects/" + w.pA.ID
	PB := B + "/projects/" + w.pB.ID
	me := w.session(w.owner)
	legacy, _, _, err := w.s.identity.CreateAPIToken(w.ctx, w.owner.ID, "legacy", nil, nil)
	w.noErr(err)
	broad := w.token(w.owner, allPermissions(), []string{w.orgA.ID}, nil, nil)
	jar := "gg/x/lib/1.0/lib-1.0.jar"

	var cases []authzCase
	for _, cred := range []string{me, legacy, broad} {
		add := func(name, method, path, body string, want int) {
			cases = append(cases, authzCase{name, cred, method, path, body, want})
		}
		add("org", "GET", B, "", 404)
		add("members", "GET", B+"/members", "", 404)
		add("add member", "POST", B+"/members", `{"login":"`+w.owner.Username+`","role":"owner"}`, 404)
		add("remove member", "DELETE", B+"/members/"+w.victim.ID, "", 404)
		add("audit", "GET", B+"/audit", "", 404)
		add("projects", "GET", B+"/projects", "", 404)
		add("create project", "POST", B+"/projects", `{"slug":"evil","name":"Evil"}`, 404)
		add("project", "GET", PB, "", 404)
		add("org runs", "GET", B+"/runs", "", 404)
		add("org run", "GET", B+"/runs/"+b["run"], "", 404)
		add("pipelines", "GET", PB+"/pipelines", "", 404)
		add("upsert pipeline", "POST", PB+"/pipelines", `{"slug":"ci","yaml":"jobs: {}"}`, 404)
		add("start run", "POST", PB+"/pipelines/"+b["pipeline"]+"/runs", "{}", 404)
		add("runs", "GET", PB+"/runs", "", 404)
		add("run", "GET", PB+"/runs/"+b["run"], "", 404)
		add("cancel run", "POST", PB+"/runs/"+b["run"]+"/cancel", "", 404)
		add("run jobs", "GET", PB+"/runs/"+b["run"]+"/jobs", "", 404)
		add("logs", "GET", PB+"/jobs/"+b["job"]+"/logs", "", 404)
		add("artifacts", "GET", PB+"/artifacts", "", 404)
		add("upload artifact", "POST", PB+"/artifacts?name=x", "x", 404)
		add("download artifact", "GET", PB+"/artifacts/"+b["artifact"]+"/download", "", 404)
		add("org packages", "GET", B+"/registry/packages", "", 404)
		add("org oci", "GET", B+"/registry/oci", "", 404)
		add("org artifacts", "GET", B+"/registry/artifacts", "", 404)
		add("packages", "GET", PB+"/packages", "", 404)
		add("create package repo", "POST", PB+"/packages", `{"name":"x","format":"maven"}`, 404)
		add("package visibility", "PATCH", PB+"/packages/"+b["repo"], `{"public":true}`, 404)
		add("package versions", "GET", PB+"/packages/"+b["repo"]+"/versions", "", 404)
		add("publish package", "POST", PB+"/packages/"+b["repo"]+"/versions?name=x&version=1", "x", 404)
		add("oci repos", "GET", PB+"/oci", "", 404)
		add("oci manifest", "POST", PB+"/oci/app/manifests/latest", "{}", 404)
		add("oci tags", "GET", PB+"/oci/app/tags", "", 404)
		add("environments", "GET", PB+"/environments", "", 404)
		add("create environment", "POST", PB+"/environments", `{"slug":"x","name":"X"}`, 404)
		add("releases", "GET", PB+"/releases", "", 404)
		add("create release", "POST", PB+"/releases", `{"version":"9"}`, 404)
		add("deployments", "GET", PB+"/deployments", "", 404)
		add("deploy", "POST", PB+"/deployments", `{"environment_id":"`+b["env"]+`","release_id":"`+b["release"]+`"}`, 404)
		add("scm connections", "GET", PB+"/scm/connections", "", 404)
		add("create scm connection", "POST", PB+"/scm/connections", `{"provider":"gitea","name":"x","base_url":"http://127.0.0.1:1"}`, 404)
		add("delete scm connection", "DELETE", PB+"/scm/connections/"+b["connection"], "", 404)
		add("webhook deliveries", "GET", PB+"/webhooks/deliveries", "", 404)
		add("discord", "GET", B+"/discord", "", 404)
		add("create discord", "POST", B+"/discord", `{"name":"x","webhook_url":"https://discord.com/api/webhooks/1/x"}`, 404)
		add("delete discord", "DELETE", B+"/discord/"+b["discord"], "", 404)
		add("test discord", "POST", B+"/discord/"+b["discord"]+"/test", "", 404)
		add("forge credentials", "GET", B+"/forge/credentials", "", 404)
		add("create forge credential", "POST", B+"/forge/credentials", `{"provider":"gitea","name":"x","base_url":"http://127.0.0.1:1"}`, 404)
		add("delete forge credential", "DELETE", B+"/forge/credentials/"+b["credential"], "", 404)
		add("remote orgs", "GET", B+"/forge/credentials/"+b["credential"]+"/remote-orgs", "", 404)
		add("remote repos", "GET", B+"/forge/credentials/"+b["credential"]+"/remote-repos", "", 404)
		add("forge import", "POST", B+"/forge/imports", `{"credential_id":"`+b["credential"]+`","repos":["o/r"]}`, 404)
		add("github app link", "POST", B+"/forge/github-app/link", `{"installation_id":"1"}`, 404)
		add("list secrets", "GET", "/api/v1/secrets?organization_id="+w.orgB.ID, "", 404)
		add("write secret", "POST", "/api/v1/secrets", `{"organization_id":"`+w.orgB.ID+`","project_id":"`+w.pB.ID+`","name":"X","value":"x"}`, 404)
		add("runner registration", "POST", "/api/v1/runners/registration-tokens", `{"organization_id":"`+w.orgB.ID+`"}`, 404)
		add("runner install", "POST", "/api/v1/runners/install-token", `{"organization_id":"`+w.orgB.ID+`"}`, 404)

		add("guess project through own org", "GET", A+"/projects/"+w.pB.ID, "", 404)
		add("guess project runs through own org", "GET", A+"/projects/"+w.pB.ID+"/runs", "", 404)
		add("guess run through own project", "GET", PA+"/runs/"+b["run"], "", 404)
		add("guess run jobs through own project", "GET", PA+"/runs/"+b["run"]+"/jobs", "", 404)
		add("guess cancel through own project", "POST", PA+"/runs/"+b["run"]+"/cancel", "", 404)
		add("guess org run", "GET", A+"/runs/"+b["run"], "", 404)
		add("guess pipeline", "POST", PA+"/pipelines/"+b["pipeline"]+"/runs", "{}", 404)
		add("guess logs", "GET", PA+"/jobs/"+b["job"]+"/logs", "", 200)
		add("guess artifact", "GET", PA+"/artifacts/"+b["artifact"]+"/download", "", 404)
		add("guess package repo", "GET", PA+"/packages/"+b["repo"]+"/versions", "", 404)
		add("guess package visibility", "PATCH", PA+"/packages/"+b["repo"], `{"public":true}`, 404)
		add("guess deploy target", "POST", PA+"/deployments", `{"environment_id":"`+b["env"]+`","release_id":"`+b["release"]+`"}`, 400)
		add("guess release artifacts", "POST", PA+"/releases", `{"version":"9","artifact_ids":["`+b["artifact"]+`"]}`, 400)
		add("guess release run", "POST", PA+"/releases", `{"version":"9","run_id":"`+b["run"]+`"}`, 400)
		add("guess scm connection", "DELETE", PA+"/scm/connections/"+b["connection"], "", 404)
		add("guess discord", "POST", A+"/discord/"+b["discord"]+"/test", "", 404)
		add("guess discord project", "POST", A+"/discord", `{"name":"x","webhook_url":"https://discord.com/api/webhooks/1/x","project_id":"`+w.pB.ID+`"}`, 400)
		add("guess forge credential", "GET", A+"/forge/credentials/"+b["credential"]+"/remote-orgs", "", 404)
		add("guess forge import credential", "POST", A+"/forge/imports", `{"credential_id":"`+b["credential"]+`","repos":["o/r"]}`, 404)
		add("guess secret project", "POST", "/api/v1/secrets", `{"organization_id":"`+w.orgA.ID+`","project_id":"`+w.pB.ID+`","name":"X","value":"x"}`, 404)
		add("guess secret environment", "POST", "/api/v1/secrets", `{"organization_id":"`+w.orgA.ID+`","project_id":"`+w.pA.ID+`","environment_id":"`+b["env"]+`","name":"X","value":"x"}`, 404)
		add("guess secret list project", "GET", "/api/v1/secrets?organization_id="+w.orgA.ID+"&project_id="+w.pB.ID, "", 200)
		add("runner list", "GET", "/api/v1/runners", "", 200)
		add("org list", "GET", "/api/v1/orgs", "", 200)
	}
	for _, cred := range []string{me, legacy} {
		cases = append(cases,
			authzCase{"guess service account", cred, "DELETE", A + "/service-accounts/" + b["account"], "", 404},
			authzCase{"guess service account tokens", cred, "GET", A + "/service-accounts/" + b["account"] + "/tokens", "", 404},
			authzCase{"guess service account mint", cred, "POST", A + "/service-accounts/" + b["account"] + "/tokens", `{"name":"x","permissions":["pipelines:read"],"all_projects":true}`, 404},
			authzCase{"service accounts", cred, "GET", B + "/service-accounts", "", 404},
			authzCase{"create service account", cred, "POST", B + "/service-accounts", `{"name":"evil","role":"admin"}`, 404},
		)
	}
	cases = append(cases,
		authzCase{"oci pull", legacy, "GET", "/v2/" + w.orgB.Slug + "/victim/app/tags/list", "", 404},
		authzCase{"oci push", legacy, "POST", "/v2/" + w.orgB.Slug + "/victim/app/blobs/uploads/", "", 404},
		authzCase{"maven pull", legacy, "GET", "/repository/maven/" + w.orgB.Slug + "/victim/libs/" + jar, "", 404},
		authzCase{"maven push", legacy, "PUT", "/repository/maven/" + w.orgB.Slug + "/victim/libs/" + jar, "x", 404},
		authzCase{"own project still works", me, "GET", PA + "/runs/" + a["run"], "", 200},
	)
	w.run(cases, "victim-", "VICTIM_TOKEN", w.pB.Slug+"\"", w.b["runner"])
}

func TestAuthzOrgSlugCannotShadowAnotherOrgID(t *testing.T) {
	w := newAuthzWorld(t)
	me := w.session(w.owner)
	w.run([]authzCase{{"uuid slug rejected", me, "POST", "/api/v1/orgs", `{"slug":"` + w.orgB.ID + `","name":"Shadow"}`, 400}})

	var shadow string
	w.noErr(w.s.pool.QueryRow(w.ctx, `INSERT INTO organizations (slug, name, created_by) VALUES ($1, 'Shadow', $2) RETURNING id`, w.orgB.ID, w.owner.ID).Scan(&shadow))
	must(w.s.pool.Exec(w.ctx, `INSERT INTO organization_members (organization_id, user_id, role) VALUES ($1, $2, 'owner')`, shadow, w.owner.ID))

	rec := w.call(me, "POST", "/api/v1/runners/registration-tokens", `{"organization_id":"`+w.orgB.ID+`"}`)
	var reg struct{ Token string }
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &reg) != nil {
		t.Fatalf("registration token: %d %s", rec.Code, rec.Body.String())
	}
	runner, _, err := w.s.runners.Register(w.ctx, reg.Token, "shadow-runner", nil, nil, false)
	w.noErr(err)
	if runner.OrganizationID != shadow {
		t.Fatalf("runner registered into %s, want the caller's org %s (victim %s)", runner.OrganizationID, shadow, w.orgB.ID)
	}

	if rec := w.call(me, "POST", "/api/v1/secrets", `{"organization_id":"`+w.orgB.ID+`","name":"PLANTED","value":"x"}`); rec.Code != http.StatusCreated {
		t.Fatalf("secret write: %d %s", rec.Code, rec.Body.String())
	}
	var planted int
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FROM secrets WHERE organization_id = $1 AND name = 'PLANTED'`, w.orgB.ID).Scan(&planted))
	if planted != 0 {
		t.Fatal("secret was written into the victim organization")
	}
	w.run([]authzCase{{"list via shadow slug", me, "GET", "/api/v1/secrets?organization_id=" + w.orgB.ID, "", 200}}, "VICTIM_TOKEN")
}

func TestAuthzRoleEnforcement(t *testing.T) {
	w := newAuthzWorld(t)
	a := w.a
	A := "/api/v1/orgs/" + w.orgA.ID
	PA := A + "/projects/" + w.pA.ID
	viewer, dev, maint := w.session(w.viewer), w.session(w.dev), w.session(w.maint)
	admin, owner, root := w.session(w.admin), w.session(w.owner), w.session(w.root)
	pipelineYAML := `{"slug":"ci","yaml":"jobs:\n  build:\n    steps: [{run: \"true\"}]\n"}`
	secret := `{"organization_id":"` + w.orgA.ID + `","name":"R%s","value":"x"}`
	reg := `{"organization_id":"` + w.orgA.ID + `"}`
	member := func(u identity.User, role string) string {
		return `{"login":"` + u.Username + `","role":"` + role + `"}`
	}

	var cases []authzCase
	for _, c := range []struct {
		cred string
		role string
	}{{viewer, "viewer"}, {dev, "developer"}, {maint, "maintainer"}} {
		add := func(name, method, path, body string, want int) {
			cases = append(cases, authzCase{c.role + " " + name, c.cred, method, path, body, want})
		}
		add("reads project", "GET", PA, "", 200)
		add("reads runs", "GET", PA+"/runs", "", 200)
		add("reads logs", "GET", PA+"/jobs/"+a["job"]+"/logs", "", 200)
		add("adds member", "POST", A+"/members", member(w.extra, "viewer"), 403)
		add("removes member", "DELETE", A+"/members/"+w.viewer.ID, "", 403)
		add("reads audit", "GET", A+"/audit", "", 403)
		add("writes secret", "POST", "/api/v1/secrets", fmt.Sprintf(secret, c.role), 403)
		add("creates runner token", "POST", "/api/v1/runners/registration-tokens", reg, 403)
		add("creates runner install", "POST", "/api/v1/runners/install-token", reg, 403)
		add("creates service account", "POST", A+"/service-accounts", `{"name":"x`+c.role+`","role":"viewer"}`, 403)
		add("lists service account tokens", "GET", A+"/service-accounts/"+a["account"]+"/tokens", "", 403)
		add("changes package visibility", "PATCH", PA+"/packages/"+a["repo"], `{"public":true}`, 403)
		add("creates discord", "POST", A+"/discord", `{"name":"x","webhook_url":"https://discord.com/api/webhooks/1/x"}`, 403)
		add("deletes discord", "DELETE", A+"/discord/"+a["discord"], "", 403)
		add("creates forge credential", "POST", A+"/forge/credentials", `{"provider":"gitea","name":"x","base_url":"http://127.0.0.1:1"}`, 403)
		add("uses forge credential", "GET", A+"/forge/credentials/"+a["credential"]+"/remote-orgs", "", 403)
		add("browses forge repos", "GET", A+"/forge/credentials/"+a["credential"]+"/remote-repos", "", 403)
		add("starts forge import", "POST", A+"/forge/imports", `{"credential_id":"`+a["credential"]+`","repos":["o/r"]}`, 403)
		add("links github app", "POST", A+"/forge/github-app/link", `{"installation_id":"1"}`, 403)
		add("reads instance settings", "GET", "/api/v1/settings/instance", "", 403)
		add("lists users", "GET", "/api/v1/settings/users", "", 403)
		add("deletes runner", "DELETE", "/api/v1/runners/"+a["runner"], "", 403)
	}
	cases = append(cases,
		authzCase{"viewer edits pipeline", viewer, "POST", PA + "/pipelines", pipelineYAML, 403},
		authzCase{"viewer starts run", viewer, "POST", PA + "/pipelines/" + a["pipeline"] + "/runs", "{}", 403},
		authzCase{"viewer cancels run", viewer, "POST", PA + "/runs/" + a["run"] + "/cancel", "", 403},
		authzCase{"viewer uploads artifact", viewer, "POST", PA + "/artifacts?name=x", "x", 403},
		authzCase{"viewer creates environment", viewer, "POST", PA + "/environments", `{"slug":"v","name":"V"}`, 403},
		authzCase{"viewer creates release", viewer, "POST", PA + "/releases", `{"version":"v1"}`, 403},
		authzCase{"viewer deploys", viewer, "POST", PA + "/deployments", `{"environment_id":"` + a["env"] + `","release_id":"` + a["release"] + `"}`, 403},
		authzCase{"viewer creates package repo", viewer, "POST", PA + "/packages", `{"name":"v","format":"maven"}`, 403},
		authzCase{"viewer pushes oci manifest", viewer, "POST", PA + "/oci/app/manifests/v", "{}", 403},
		authzCase{"viewer creates scm connection", viewer, "POST", PA + "/scm/connections", `{"provider":"gitea","name":"v","base_url":"http://127.0.0.1:1"}`, 403},
		authzCase{"viewer reads missing oci tags", viewer, "GET", PA + "/oci/created-by-read/tags", "", 404},
		authzCase{"viewer creates project", viewer, "POST", A + "/projects", `{"slug":"v","name":"V"}`, 403},
		authzCase{"developer edits pipeline", dev, "POST", PA + "/pipelines", pipelineYAML, 200},
		authzCase{"developer starts run", dev, "POST", PA + "/pipelines/" + a["pipeline"] + "/runs", "{}", 201},
		authzCase{"developer creates project", dev, "POST", A + "/projects", `{"slug":"d","name":"D"}`, 403},
		authzCase{"maintainer creates project", maint, "POST", A + "/projects", `{"slug":"m","name":"M"}`, 201},
		authzCase{"admin reads audit", admin, "GET", A + "/audit", "", 200},
		authzCase{"admin writes secret", admin, "POST", "/api/v1/secrets", fmt.Sprintf(secret, "admin"), 201},
		authzCase{"admin changes package visibility", admin, "PATCH", PA + "/packages/" + a["repo"], `{"public":false}`, 200},
		authzCase{"admin uses forge credential", admin, "GET", A + "/forge/credentials/" + a["credential"] + "/remote-orgs", "", 424},
		authzCase{"admin adds developer", admin, "POST", A + "/members", member(w.extra, "developer"), 201},
		authzCase{"admin grants owner", admin, "POST", A + "/members", member(w.extra, "owner"), 403},
		authzCase{"admin demotes owner", admin, "POST", A + "/members", member(w.owner, "viewer"), 403},
		authzCase{"admin removes owner", admin, "DELETE", A + "/members/" + w.owner.ID, "", 403},
		authzCase{"admin reads instance settings", admin, "GET", "/api/v1/settings/instance", "", 403},
		authzCase{"owner grants owner", owner, "POST", A + "/members", member(w.extra, "owner"), 201},
		authzCase{"admin demotes second owner", admin, "POST", A + "/members", member(w.extra, "developer"), 403},
		authzCase{"admin removes second owner", admin, "DELETE", A + "/members/" + w.extra.ID, "", 403},
		authzCase{"owner removes second owner", owner, "DELETE", A + "/members/" + w.extra.ID, "", 200},
		authzCase{"owner reads instance settings", owner, "GET", "/api/v1/settings/instance", "", 403},
		authzCase{"owner lists users", owner, "GET", "/api/v1/settings/users", "", 403},
		authzCase{"owner reads user", owner, "GET", "/api/v1/settings/users/" + w.dev.ID, "", 403},
		authzCase{"owner grants instance admin", owner, "PUT", "/api/v1/settings/admins/" + w.owner.ID, `{"is_admin":true}`, 403},
		authzCase{"owner resets password", owner, "PUT", "/api/v1/settings/users/" + w.dev.ID + "/password", `{"password":"owned-horse-battery"}`, 403},
		authzCase{"owner deactivates user", owner, "PUT", "/api/v1/settings/users/" + w.dev.ID + "/active", `{"is_active":false}`, 403},
		authzCase{"owner creates shared runner token", owner, "POST", "/api/v1/runners/registration-tokens", `{}`, 403},
		authzCase{"owner deletes runner", owner, "DELETE", "/api/v1/runners/" + a["runner"], "", 403},
		authzCase{"owner lists github installations", owner, "GET", "/api/v1/forge/github-app/installations", "", 403},
		authzCase{"instance admin is not an org member", root, "GET", PA, "", 404},
		authzCase{"instance admin lists users", root, "GET", "/api/v1/settings/users", "", 200},
	)
	w.run(cases)
	var owner2 string
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT role FROM organization_members WHERE organization_id = $1 AND user_id = $2`, w.orgA.ID, w.owner.ID).Scan(&owner2))
	if owner2 != string(rbac.RoleOwner) {
		t.Fatalf("owner role changed to %s", owner2)
	}
	var repos int
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FROM oci_repositories WHERE project_id = $1 AND name = 'created-by-read'`, w.pA.ID).Scan(&repos))
	if repos != 0 {
		t.Fatal("reading tags created an OCI repository")
	}
}

func TestAuthzFineGrainedTokenScope(t *testing.T) {
	w := newAuthzWorld(t)
	a := w.a
	A := "/api/v1/orgs/" + w.orgA.ID
	PA := A + "/projects/" + w.pA.ID
	w.noErr(w.s.orgs.AddMember(w.ctx, w.orgB.ID, w.owner.ID, rbac.RoleViewer))
	me := w.session(w.owner)

	projectOnly := w.token(w.owner, []string{"pipelines:read"}, []string{w.orgA.ID}, []string{w.pA.ID}, nil)
	orgAOnly := w.token(w.owner, []string{"pipelines:read"}, []string{w.orgA.ID}, nil, nil)
	everything := w.token(w.owner, allPermissions(), []string{w.orgA.ID}, nil, nil)
	devMembers := w.token(w.dev, []string{"org:members:write"}, []string{w.orgA.ID}, nil, nil)
	adminMembers := w.token(w.admin, []string{"org:members:write"}, []string{w.orgA.ID}, nil, nil)
	envSecrets := w.token(w.owner, []string{"secrets:write", "deployments:write"}, []string{w.orgA.ID}, []string{w.pA.ID}, []string{a["env"]})
	registryOnly, _, _, err := w.s.identity.CreateAPIToken(w.ctx, w.owner.ID, "registry", nil, []string{identity.ScopeRegistryRead})
	w.noErr(err)
	mint := func(body string) string {
		return `{"name":"x","expires_at":"` + time.Now().Add(time.Hour).UTC().Format(time.RFC3339) + `",` + body + `}`
	}
	member := func(u identity.User, role string) string {
		return `{"login":"` + u.Username + `","role":"` + role + `"}`
	}

	w.run([]authzCase{
		{"allowed project", projectOnly, "GET", PA, "", 200},
		{"sibling project metadata", projectOnly, "GET", A + "/projects/" + w.pA2.ID, "", 404},
		{"sibling project runs", projectOnly, "GET", A + "/projects/" + w.pA2.ID + "/runs", "", 404},
		{"org-wide runs", projectOnly, "GET", A + "/runs", "", 403},
		{"secrets without project", projectOnly, "GET", "/api/v1/secrets?organization_id=" + w.orgA.ID, "", 403},
		{"member org outside token", orgAOnly, "GET", "/api/v1/orgs/" + w.orgB.ID + "/projects/" + w.pB.ID + "/runs", "", 404},
		{"member org detail outside token", orgAOnly, "GET", "/api/v1/orgs/" + w.orgB.ID, "", 404},
		{"session still reaches second org", me, "GET", "/api/v1/orgs/" + w.orgB.ID + "/projects/" + w.pB.ID + "/runs", "", 200},
		{"token mints token", everything, "POST", "/api/v1/me/tokens", mint(`"permissions":["pipelines:read"],"organization_ids":["` + w.orgA.ID + `"],"all_projects":true`), 403},
		{"token mints legacy token", everything, "POST", "/api/v1/me/tokens", `{"name":"x"}`, 403},
		{"token rotates token", everything, "POST", "/api/v1/me/tokens/x/rotate", "", 403},
		{"token creates org", everything, "POST", "/api/v1/orgs", `{"slug":"tok","name":"T"}`, 403},
		{"token creates service account", everything, "POST", A + "/service-accounts", `{"name":"tok","role":"admin"}`, 403},
		{"token mints service account token", everything, "POST", A + "/service-accounts/" + a["account"] + "/tokens", mint(`"permissions":["pipelines:read"],"all_projects":true`), 403},
		{"token reaches instance admin", everything, "GET", "/api/v1/settings/instance", "", 403},
		{"token deletes runner", everything, "DELETE", "/api/v1/runners/" + a["runner"], "", 403},
		{"token creates shared runner token", everything, "POST", "/api/v1/runners/registration-tokens", `{}`, 403},
		{"developer token adds member", devMembers, "POST", A + "/members", member(w.extra, "viewer"), 403},
		{"admin token grants owner", adminMembers, "POST", A + "/members", member(w.extra, "owner"), 403},
		{"admin token demotes owner", adminMembers, "POST", A + "/members", member(w.owner, "viewer"), 403},
		{"admin token adds developer", adminMembers, "POST", A + "/members", member(w.extra, "developer"), 201},
		{"non-admin grants instance admin", me, "POST", "/api/v1/me/tokens", mint(`"permissions":["instance:admin"],"organization_ids":["` + w.orgA.ID + `"],"all_projects":true`), 403},
		{"token for foreign org", w.session(w.dev), "POST", "/api/v1/me/tokens", mint(`"permissions":["pipelines:read"],"organization_ids":["` + w.orgB.ID + `"],"all_projects":true`), 404},
		{"token for foreign project", me, "POST", "/api/v1/me/tokens", mint(`"permissions":["pipelines:read"],"organization_ids":["` + w.orgA.ID + `"],"project_ids":["` + w.pB.ID + `"]`), 400},
		{"token for foreign environment", me, "POST", "/api/v1/me/tokens", mint(`"permissions":["deployments:write"],"organization_ids":["` + w.orgA.ID + `"],"all_projects":true,"environment_ids":["` + w.b["env"] + `"]`), 400},
		{"org secret with env token", envSecrets, "POST", "/api/v1/secrets", `{"organization_id":"` + w.orgA.ID + `","name":"ORG","value":"x"}`, 403},
		{"project secret with env token", envSecrets, "POST", "/api/v1/secrets", `{"organization_id":"` + w.orgA.ID + `","project_id":"` + w.pA.ID + `","name":"PRJ","value":"x"}`, 403},
		{"other env secret with env token", envSecrets, "POST", "/api/v1/secrets", `{"organization_id":"` + w.orgA.ID + `","project_id":"` + w.pA.ID + `","environment_id":"` + a["env2"] + `","name":"ENV","value":"x"}`, 403},
		{"allowed env secret", envSecrets, "POST", "/api/v1/secrets", `{"organization_id":"` + w.orgA.ID + `","project_id":"` + w.pA.ID + `","environment_id":"` + a["env"] + `","name":"ENV","value":"x"}`, 201},
		{"sibling project secret", envSecrets, "POST", "/api/v1/secrets", `{"organization_id":"` + w.orgA.ID + `","project_id":"` + w.pA2.ID + `","environment_id":"` + a["env"] + `","name":"ENV2","value":"x"}`, 404},
		{"deploy to other env", envSecrets, "POST", PA + "/deployments", `{"environment_id":"` + a["env2"] + `","release_id":"` + a["release"] + `"}`, 403},
		{"deploy to allowed env", envSecrets, "POST", PA + "/deployments", `{"environment_id":"` + a["env"] + `","release_id":"` + a["release"] + `"}`, 201},
		{"registry token on api", registryOnly, "GET", "/api/v1/me", "", 403},
	})

	rec := w.call(projectOnly, "GET", A+"/projects", "")
	var listed struct{ Projects []struct{ ID string } }
	if json.Unmarshal(rec.Body.Bytes(), &listed) != nil || len(listed.Projects) != 1 || listed.Projects[0].ID != w.pA.ID {
		t.Fatalf("project list not filtered: %s", rec.Body.String())
	}

	var before, after int
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FROM api_tokens WHERE user_id = $1`, w.owner.ID).Scan(&before))
	rec = w.call(projectOnly, "POST", "/auth/token", "")
	var issued struct{ Token string }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &issued) != nil || issued.Token != projectOnly {
		t.Fatalf("registry token exchange widened a fine-grained token: %d %s", rec.Code, rec.Body.String())
	}
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FROM api_tokens WHERE user_id = $1`, w.owner.ID).Scan(&after))
	if after != before {
		t.Fatalf("registry token exchange minted %d new tokens", after-before)
	}
}

func TestAuthzRevocationIsImmediate(t *testing.T) {
	w := newAuthzWorld(t)
	A := "/api/v1/orgs/" + w.orgA.ID
	PA := A + "/projects/" + w.pA.ID
	dev := w.session(w.dev)
	devToken := w.token(w.dev, []string{"pipelines:run"}, []string{w.orgA.ID}, nil, nil)
	devLegacy, _, _, err := w.s.identity.CreateAPIToken(w.ctx, w.dev.ID, "legacy", nil, nil)
	w.noErr(err)
	owner, root := w.session(w.owner), w.session(w.root)
	start := PA + "/pipelines/" + w.a["pipeline"] + "/runs"
	var tokID string
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT id FROM api_tokens WHERE user_id = $1 AND kind = 'fine_grained'`, w.dev.ID).Scan(&tokID))

	w.run([]authzCase{
		{"session before removal", dev, "GET", PA + "/runs", "", 200},
		{"token before removal", devToken, "GET", PA + "/runs", "", 200},
		{"legacy before removal", devLegacy, "GET", PA + "/runs", "", 200},
		{"remove member", owner, "DELETE", A + "/members/" + w.dev.ID, "", 200},
		{"session after removal", dev, "GET", PA + "/runs", "", 404},
		{"token after removal", devToken, "GET", PA + "/runs", "", 404},
		{"legacy after removal", devLegacy, "GET", PA + "/runs", "", 404},
		{"session start run after removal", dev, "POST", start, "{}", 404},
		{"re-add as viewer", owner, "POST", A + "/members", `{"login":"` + w.dev.Username + `","role":"viewer"}`, 201},
		{"viewer token cannot run", devToken, "POST", start, "{}", 403},
		{"viewer session cannot run", dev, "POST", start, "{}", 403},
		{"viewer token reads", devToken, "GET", PA + "/runs", "", 200},
		{"other user revokes token", owner, "DELETE", "/api/v1/me/tokens/" + tokID, "", 404},
		{"token survives foreign revoke", devToken, "GET", PA + "/runs", "", 200},
		{"revoke token", dev, "DELETE", "/api/v1/me/tokens/" + tokID, "", 200},
		{"revoked token", devToken, "GET", "/api/v1/me", "", 401},
		{"deactivate user", root, "PUT", "/api/v1/settings/users/" + w.dev.ID + "/active", `{"is_active":false}`, 200},
		{"session of deactivated user", dev, "GET", "/api/v1/me", "", 401},
		{"legacy token of deactivated user", devLegacy, "GET", "/api/v1/me", "", 401},
	})

	viewer := w.session(w.viewer)
	w.run([]authzCase{
		{"session before logout", viewer, "GET", "/api/v1/me", "", 200},
		{"logout", viewer, "POST", "/api/v1/auth/logout", "", 200},
		{"session after logout", viewer, "GET", "/api/v1/me", "", 401},
	})
}

func TestAuthzSecretValuesAreNeverReturned(t *testing.T) {
	w := newAuthzWorld(t)
	must(w.s.pool.Exec(w.ctx, `UPDATE users SET is_admin = TRUE WHERE id = $1`, w.owner.ID))
	w.noErr(w.s.settings.Set(w.ctx, "authz.marker"+w.id, "alpha-instance-secret", true, w.root.ID))
	disabled := false
	must(w.s.settings.UpsertProvider(w.ctx, settings.Provider{Purpose: settings.PurposeLogin, Name: "authz" + w.id, Kind: "oidc", Issuer: "http://127.0.0.1:1", ClientID: "authz", ClientSecret: "alpha-oidc-secret"}, &disabled, w.root.ID))
	me := w.session(w.owner)
	rec := w.call(me, "POST", "/api/v1/me/tokens", `{"name":"sweep","permissions":["pipelines:read"],"organization_ids":["`+w.orgA.ID+`"],"all_projects":true}`)
	var minted struct {
		Token    string
		APIToken struct{ ID string } `json:"api_token"`
	}
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &minted) != nil {
		t.Fatalf("mint: %d %s", rec.Code, rec.Body.String())
	}
	var hash string
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT password_hash FROM users WHERE id = $1`, w.owner.ID).Scan(&hash))

	values := map[string]string{
		"orgID": w.orgA.ID, "projectID": w.pA.ID, "runID": w.a["run"], "jobID": w.a["job"], "artifactID": w.a["artifact"],
		"repoID": w.a["repo"], "name": "app", "credentialID": w.a["credential"], "tokenID": minted.APIToken.ID,
		"userID": w.owner.ID, "provider": "gitea", "accountID": w.a["account"],
	}
	var paths []string
	for _, rt := range registeredRoutes(t) {
		method, path, _ := strings.Cut(rt.pattern, " ")
		if method != http.MethodGet || !strings.HasPrefix(path, "/api/") {
			continue
		}
		paths = append(paths, pathParam.ReplaceAllStringFunc(path, func(p string) string {
			if v, ok := values[strings.Trim(p, "{}")]; ok {
				return v
			}
			t.Fatalf("no value for %s in %s", p, path)
			return ""
		}))
	}
	paths = append(paths,
		"/api/v1/secrets?organization_id="+w.orgA.ID,
		"/api/v1/secrets?organization_id="+w.orgA.ID+"&project_id="+w.pA.ID,
		"/api/v1/me/tokens?include_revoked=true",
		"/api/v1/settings/auth-providers?purpose=login",
		"/api/v1/orgs/"+w.orgA.ID+"/discord?project_id="+w.pA.ID,
		"/api/v1/orgs/"+w.orgA.ID+"/projects/"+w.pA.ID+"/oci/app/tags",
	)
	markers := []string{"alpha-secret-value", "alpha-forge-token", "alpha-scm-token", "alpha-hook-secret", "alpha-discord-url",
		"alpha-instance-secret", "alpha-oidc-secret", minted.Token, "correct-horse-battery", hash}
	for _, cred := range []string{me, minted.Token} {
		for _, path := range paths {
			rec := w.call(cred, "GET", path, "")
			if rec.Code >= 500 && rec.Code != http.StatusServiceUnavailable {
				t.Errorf("GET %s: %d %s", path, rec.Code, rec.Body.String())
			}
			for _, m := range markers {
				if strings.Contains(rec.Body.String(), m) || strings.Contains(rec.Header().Get("Location"), m) {
					t.Errorf("GET %s leaks a secret value %q", path, m)
				}
			}
		}
	}
}

func TestAuthzSensitiveActionsAreAudited(t *testing.T) {
	w := newAuthzWorld(t)
	a := w.a
	A := "/api/v1/orgs/" + w.orgA.ID
	PA := A + "/projects/" + w.pA.ID
	owner, root := w.session(w.owner), w.session(w.root)
	exp := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	cases := []struct {
		authzCase
		action string
		actor  identity.User
	}{
		{authzCase{"add member", owner, "POST", A + "/members", `{"login":"` + w.extra.Username + `","role":"developer"}`, 201}, "org.member_added", w.owner},
		{authzCase{"remove member", owner, "DELETE", A + "/members/" + w.extra.ID, "", 200}, "org.member_removed", w.owner},
		{authzCase{"write secret", owner, "POST", "/api/v1/secrets", `{"organization_id":"` + w.orgA.ID + `","name":"AUDITED","value":"x"}`, 201}, "secret.created", w.owner},
		{authzCase{"runner registration", owner, "POST", "/api/v1/runners/registration-tokens", `{"organization_id":"` + w.orgA.ID + `"}`, 201}, "runner.registration_token_created", w.owner},
		{authzCase{"runner install", owner, "POST", "/api/v1/runners/install-token", `{"organization_id":"` + w.orgA.ID + `"}`, 201}, "runner.install_token_created", w.owner},
		{authzCase{"deploy", owner, "POST", PA + "/deployments", `{"environment_id":"` + a["env"] + `","release_id":"` + a["release"] + `"}`, 201}, "deployment.created", w.owner},
		{authzCase{"discord create", owner, "POST", A + "/discord", `{"name":"audited","webhook_url":"https://discord.com/api/webhooks/1/x","notify_on":["test"]}`, 201}, "discord.created", w.owner},
		{authzCase{"discord delete", owner, "DELETE", A + "/discord/" + a["discord"], "", 200}, "discord.deleted", w.owner},
		{authzCase{"forge credential create", owner, "POST", A + "/forge/credentials", `{"provider":"gitea","name":"audited","base_url":"http://127.0.0.1:1","access_token":"x"}`, 201}, "forge_credential.created", w.owner},
		{authzCase{"forge credential delete", owner, "DELETE", A + "/forge/credentials/" + a["credential"], "", 200}, "forge_credential.deleted", w.owner},
		{authzCase{"service account", owner, "POST", A + "/service-accounts", `{"name":"audited","role":"viewer"}`, 201}, "service_account.created", w.owner},
		{authzCase{"service account token", owner, "POST", A + "/service-accounts/" + a["account"] + "/tokens", `{"name":"x","expires_at":"` + exp + `","permissions":["pipelines:read"],"all_projects":true}`, 201}, "service_account.token_created", w.owner},
		{authzCase{"package visibility", owner, "PATCH", PA + "/packages/" + a["repo"], `{"public":true}`, 200}, "package_repository.visibility_changed", w.owner},
		{authzCase{"token create", owner, "POST", "/api/v1/me/tokens", `{"name":"x","expires_at":"` + exp + `","permissions":["pipelines:read"],"organization_ids":["` + w.orgA.ID + `"],"all_projects":true}`, 201}, "token.created", w.owner},
		{authzCase{"grant instance admin", root, "PUT", "/api/v1/settings/admins/" + w.maint.ID, `{"is_admin":true}`, 200}, "user.admin_changed", w.root},
		{authzCase{"create user", root, "POST", "/api/v1/settings/users", `{"username":"made` + w.id + `","email":"made` + w.id + `@example.test","password":"correct-horse-battery"}`, 201}, "user.created", w.root},
		{authzCase{"update user", root, "PUT", "/api/v1/settings/users/" + w.dev.ID, `{"username":"` + w.dev.Username + `","email":"` + w.dev.Email + `","display_name":"Dev"}`, 200}, "user.updated", w.root},
		{authzCase{"reset password", root, "PUT", "/api/v1/settings/users/" + w.dev.ID + "/password", `{"password":"another-horse-battery"}`, 200}, "user.password_set", w.root},
		{authzCase{"deactivate user", root, "PUT", "/api/v1/settings/users/" + w.viewer.ID + "/active", `{"is_active":false}`, 200}, "user.active_changed", w.root},
		{authzCase{"instance setting", root, "PUT", "/api/v1/settings/instance", `{"key":"authz.audit` + w.id + `","value":"x","is_secret":true}`, 200}, "instance.setting_changed", w.root},
		{authzCase{"auth provider", root, "POST", "/api/v1/settings/auth-providers", `{"purpose":"login","name":"audit` + w.id + `","kind":"oidc","issuer":"http://127.0.0.1:1","client_id":"x","client_secret":"y","enabled":false}`, 200}, "auth_provider.saved", w.root},
		{authzCase{"delete runner", root, "DELETE", "/api/v1/runners/" + a["runner"], "", 200}, "runner.deleted", w.root},
	}
	for _, c := range cases {
		before := w.auditCount(c.action, c.actor.ID)
		w.run([]authzCase{c.authzCase})
		if after := w.auditCount(c.action, c.actor.ID); after <= before {
			t.Errorf("%s: no %s audit event", c.name, c.action)
		}
	}

	rec := w.call(owner, "GET", A+"/audit", "")
	for _, action := range []string{"secret.created", "deployment.created", "runner.registration_token_created", "forge_credential.created", "discord.created"} {
		if !strings.Contains(rec.Body.String(), `"`+action+`"`) {
			t.Errorf("org audit log is missing %s", action)
		}
	}
	for _, leak := range []string{"another-horse-battery", "correct-horse-battery"} {
		var n int
		w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FROM audit_events WHERE metadata::text LIKE '%' || $1 || '%'`, leak).Scan(&n))
		if n != 0 {
			t.Errorf("audit metadata contains a password")
		}
	}
}

func TestAuthzGitHubInstallationCannotBeClaimedAcrossOrgs(t *testing.T) {
	w := newAuthzWorld(t)
	n, err := strconv.ParseInt(w.id, 16, 64)
	w.noErr(err)
	taken, free := strconv.FormatInt(900000000+n*2, 10), strconv.FormatInt(900000001+n*2, 10)
	must(w.s.scm.UpsertCredential(w.ctx, scm.CreateCredentialInput{OrganizationID: w.orgB.ID, Provider: "github", Kind: scm.KindGitHubApp, Name: "github-app-" + taken, BaseURL: "https://github.com", InstallationID: taken, ActorID: w.victim.ID}))
	me := w.session(w.owner)
	link := "/api/v1/orgs/" + w.orgA.ID + "/forge/github-app/link"

	w.run([]authzCase{
		{"callback without state", me, "GET", "/api/v1/forge/github-app/callback?installation_id=" + taken, "", http.StatusFound},
		{"link installation of another org", me, "POST", link, `{"installation_id":"` + taken + `"}`, 403},
		{"callback for free installation", me, "GET", "/api/v1/forge/github-app/callback?installation_id=" + free, "", http.StatusFound},
		{"owner cannot link a free installation by id", me, "POST", link, `{"installation_id":"` + free + `"}`, 403},
	})

	var linked int
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FROM forge_credentials WHERE organization_id = $1 AND installation_id = $2`, w.orgA.ID, taken).Scan(&linked))
	if linked != 0 {
		t.Fatal("foreign installation linked")
	}
}
