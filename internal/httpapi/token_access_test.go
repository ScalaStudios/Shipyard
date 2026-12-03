package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/rbac"
)

func TestRoutePermissionPatternsAreRegistered(t *testing.T) {
	s, _ := newDBTestServer(t)
	param := regexp.MustCompile(`\{[^}]+\}`)
	for pattern := range routePermissions {
		method, path, _ := strings.Cut(pattern, " ")
		req := httptest.NewRequest(method, param.ReplaceAllString(path, "x"), nil)
		if _, got := s.mux.Handler(req); got != pattern {
			t.Errorf("route permission %q matches registered pattern %q", pattern, got)
		}
	}
	for pattern := range orgWideProjectData {
		if _, ok := routePermissions[pattern]; !ok {
			t.Errorf("org-wide pattern %q has no permission", pattern)
		}
	}
}

func TestOpenAPIOperationsAreRegistered(t *testing.T) {
	s, _ := newDBTestServer(t)
	doc, err := parsedOpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	paths := doc.(map[string]any)["paths"].(map[string]any)
	annotated := 0
	for path, item := range paths {
		for method, op := range item.(map[string]any) {
			if method == "parameters" {
				continue
			}
			req := httptest.NewRequest(strings.ToUpper(method), pathParam.ReplaceAllString(path, "x"), nil)
			if _, got := s.mux.Handler(req); got == "" {
				t.Errorf("documented %s %s is not registered", method, path)
				continue
			}
			if _, ok := op.(map[string]any)["x-required-permission"]; ok {
				annotated++
			}
		}
	}
	if annotated == 0 {
		t.Error("no operation carries x-required-permission")
	}
}

func TestFineGrainedTokenAuthorization(t *testing.T) {
	ctx := context.Background()
	s, id := newDBTestServer(t)
	h := s.Handler()

	admin, err := s.identity.CreateUser(ctx, "a"+id, "a"+id+"@example.test", "", "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE users SET is_admin = TRUE WHERE id = $1`, admin.ID); err != nil {
		t.Fatal(err)
	}
	admin.IsAdmin = true
	orgA, err := s.orgs.CreateOrganization(ctx, admin.ID, "oa"+id, "A", "")
	if err != nil {
		t.Fatal(err)
	}
	orgB, err := s.orgs.CreateOrganization(ctx, admin.ID, "ob"+id, "B", "")
	if err != nil {
		t.Fatal(err)
	}
	p1, err := s.orgs.CreateProject(ctx, admin.ID, orgA.ID, "one", "One", "")
	if err != nil {
		t.Fatal(err)
	}
	p2, err := s.orgs.CreateProject(ctx, admin.ID, orgA.ID, "two", "Two", "")
	if err != nil {
		t.Fatal(err)
	}
	def, err := s.pipelines.UpsertDefinition(ctx, p1.ID, admin.ID, "ci", "jobs:\n  a:\n    steps: [{run: \"true\"}]\n")
	if err != nil {
		t.Fatal(err)
	}

	mint := func(user identity.User, perms []string, projects []string, all bool, expires time.Time) string {
		t.Helper()
		in := identity.FineGrainedInput{UserID: user.ID, Name: "t", Permissions: perms, OrgIDs: []string{orgA.ID}, ProjectIDs: projects, AllProjects: all, ExpiresAt: expires}
		if err := s.validateTokenScope(ctx, user, &in); err != nil {
			t.Fatal(err)
		}
		_, plain, err := s.identity.CreateFineGrainedToken(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return plain
	}
	call := func(token, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.RemoteAddr = "198.51.100." + id[:2] + ":1"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	expect := func(rec *httptest.ResponseRecorder, want int, what string) {
		t.Helper()
		if rec.Code != want {
			t.Fatalf("%s: got %d want %d: %s", what, rec.Code, want, rec.Body.String())
		}
	}

	day := time.Now().Add(24 * time.Hour)
	reader := mint(admin, []string{"pipelines:read"}, []string{p1.ID}, false, day)
	base := "/api/v1/orgs/" + orgA.ID

	expect(call(reader, "GET", base+"/projects/"+p1.ID+"/runs", ""), 200, "allowed project runs")
	expect(call(reader, "GET", base+"/projects/"+p2.ID+"/runs", ""), 404, "other project runs")
	expect(call(reader, "GET", "/api/v1/orgs/"+orgB.ID+"/projects/"+p1.ID+"/runs", ""), 404, "other org")
	expect(call(reader, "GET", base+"/runs", ""), 403, "org-wide runs with project-limited token")
	expect(call(reader, "POST", base+"/projects/"+p1.ID+"/pipelines/"+def.ID+"/runs", "{}"), 403, "start run without pipelines:run")
	expect(call(reader, "POST", "/api/v1/me/tokens", `{"name":"x"}`), 403, "token minting tokens")
	expect(call(reader, "GET", "/api/v1/settings/instance", ""), 403, "admin route")
	expect(call(reader, "GET", base+"/projects/"+p1.ID+"/jobs/x/logs", ""), 403, "logs without logs:read")
	expect(call(reader, "GET", "/api/v1/runners", ""), 403, "runners without runners:read")

	rec := call(reader, "GET", base+"/projects", "")
	expect(rec, 200, "project list")
	var listed struct{ Projects []struct{ ID string } }
	_ = json.Unmarshal(rec.Body.Bytes(), &listed)
	if len(listed.Projects) != 1 || listed.Projects[0].ID != p1.ID {
		t.Fatalf("project list not filtered: %+v", listed.Projects)
	}
	rec = call(reader, "GET", "/api/v1/orgs", "")
	var orgList struct{ Organizations []struct{ ID string } }
	_ = json.Unmarshal(rec.Body.Bytes(), &orgList)
	if len(orgList.Organizations) != 1 || orgList.Organizations[0].ID != orgA.ID {
		t.Fatalf("org list not filtered: %+v", orgList.Organizations)
	}

	runner := mint(admin, []string{"pipelines:run"}, nil, true, day)
	expect(call(runner, "POST", base+"/projects/"+p2.ID+"/pipelines/"+def.ID+"/runs", "{}"), 404, "pipeline from another project")
	expect(call(runner, "POST", base+"/projects/"+p1.ID+"/pipelines/"+def.ID+"/runs", "{}"), 201, "start run with pipelines:run")
	expect(call(runner, "GET", base+"/runs", ""), 200, "org-wide runs with all-projects token")

	expect(call(runner, "GET", "/api/v1/settings/instance", ""), 403, "admin user token without instance:admin")
	adminTok := mint(admin, []string{"instance:admin"}, nil, true, day)
	expect(call(adminTok, "GET", "/api/v1/settings/instance", ""), 200, "instance:admin token")

	dev, err := s.identity.CreateUser(ctx, "d"+id, "d"+id+"@example.test", "", "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.orgs.AddMember(ctx, orgA.ID, dev.ID, rbac.RoleDeveloper); err != nil {
		t.Fatal(err)
	}
	in := identity.FineGrainedInput{UserID: dev.ID, Name: "t", Permissions: []string{"instance:admin"}, OrgIDs: []string{orgA.ID}, AllProjects: true, ExpiresAt: day}
	if err := s.validateTokenScope(ctx, dev, &in); err == nil {
		t.Fatal("non-admin granted instance:admin")
	}
	devRun := mint(dev, []string{"pipelines:run"}, nil, true, day)
	expect(call(devRun, "POST", base+"/projects/"+p1.ID+"/pipelines/"+def.ID+"/runs", "{}"), 201, "developer start run")
	if err := s.orgs.AddMember(ctx, orgA.ID, dev.ID, rbac.RoleViewer); err != nil {
		t.Fatal(err)
	}
	expect(call(devRun, "POST", base+"/projects/"+p1.ID+"/pipelines/"+def.ID+"/runs", "{}"), 403, "token broader than current role")

	in = identity.FineGrainedInput{UserID: admin.ID, Name: "t", Permissions: []string{"pipelines:read"}, OrgIDs: []string{orgA.ID}, ProjectIDs: []string{"00000000-0000-0000-0000-000000000000"}, ExpiresAt: day}
	if err := s.validateTokenScope(ctx, admin, &in); err == nil {
		t.Fatal("unknown project accepted")
	}

	legacy, _, _, err := s.identity.CreateAPIToken(ctx, admin.ID, "legacy", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	expect(call(legacy, "GET", "/api/v1/settings/instance", ""), 200, "legacy token keeps its access")

	tokID := ""
	list, _ := s.identity.ListAPITokens(ctx, admin.ID, false)
	for _, tk := range list {
		if len(tk.Permissions) == 1 && tk.Permissions[0] == "pipelines:read" {
			tokID = tk.ID
		}
	}
	req := httptest.NewRequest("POST", "/api/v1/me/tokens/"+tokID+"/rotate", nil)
	req.Header.Set("Authorization", "Bearer "+legacy)
	rot := httptest.NewRecorder()
	h.ServeHTTP(rot, req)
	expect(rot, 201, "rotate")
	var rotated struct{ Token string }
	_ = json.Unmarshal(rot.Body.Bytes(), &rotated)
	expect(call(reader, "GET", base+"/projects/"+p1.ID+"/runs", ""), 401, "rotated-out token")
	expect(call(rotated.Token, "GET", base+"/projects/"+p1.ID+"/runs", ""), 200, "rotated token")
	expect(call(rotated.Token, "GET", base+"/projects/"+p2.ID+"/runs", ""), 404, "rotated token keeps scope")

	expired := mint(admin, []string{"pipelines:read"}, nil, true, time.Now().Add(time.Second))
	time.Sleep(1100 * time.Millisecond)
	expect(call(expired, "GET", base+"/projects/"+p1.ID+"/runs", ""), 401, "expired token")

	for i := 0; i < 25; i++ {
		call("sy_pat_bogus-token-value-"+id, "GET", "/api/v1/me", "")
	}
	expect(call(rotated.Token, "GET", "/api/v1/me", ""), 429, "rate limited after repeated failures")
}

func TestServiceAccountTokens(t *testing.T) {
	ctx := context.Background()
	s, id := newDBTestServer(t)
	h := s.Handler()
	owner, err := s.identity.CreateUser(ctx, "o"+id, "o"+id+"@example.test", "", "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	org, err := s.orgs.CreateOrganization(ctx, owner.ID, "sa"+id, "SA", "")
	if err != nil {
		t.Fatal(err)
	}
	project, err := s.orgs.CreateProject(ctx, owner.ID, org.ID, "app", "App", "")
	if err != nil {
		t.Fatal(err)
	}
	ownerTok, _, _, err := s.identity.CreateAPIToken(ctx, owner.ID, "owner", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	call := func(token, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	base := "/api/v1/orgs/" + org.ID
	rec := call(ownerTok, "POST", base+"/service-accounts", `{"name":"deployer","role":"viewer"}`)
	if rec.Code != 201 {
		t.Fatalf("create service account: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ServiceAccount struct{ ID, Username string } `json:"service_account"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	rec = call(ownerTok, "POST", base+"/service-accounts/"+created.ServiceAccount.ID+"/tokens", `{"name":"ci","permissions":["pipelines:read","projects:write"],"all_projects":true}`)
	if rec.Code != 201 {
		t.Fatalf("mint service account token: %d %s", rec.Code, rec.Body.String())
	}
	var minted struct{ Token string }
	_ = json.Unmarshal(rec.Body.Bytes(), &minted)
	if rec := call(minted.Token, "GET", base+"/projects/"+project.ID+"/runs", ""); rec.Code != 200 {
		t.Fatalf("service account read: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(minted.Token, "POST", base+"/projects", `{"slug":"new","name":"New"}`); rec.Code != 403 {
		t.Fatalf("viewer service account created a project: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := s.identity.Authenticate(ctx, created.ServiceAccount.Username, "!service-account"); err == nil {
		t.Fatal("service account can sign in with a password")
	}
	members, _ := s.orgs.ListMembers(ctx, org.ID)
	if len(members) != 1 {
		t.Fatalf("service account listed as a member: %+v", members)
	}
}
