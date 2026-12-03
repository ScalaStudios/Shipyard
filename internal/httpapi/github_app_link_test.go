package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/orgs"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/scm"
)

type fakeGitHubUser struct {
	id       int64
	login    string
	installs []int64
	roles    map[string]string
}

type fakeGitHubAccount struct {
	id    int64
	login string
	kind  string
}

type fakeGitHub struct {
	mu            sync.Mutex
	users         map[string]fakeGitHubUser
	installations map[int64]fakeGitHubAccount
	srv           *httptest.Server
}

func (g *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	user, authed := g.users[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ghu_")]
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/login/oauth/access_token":
		_ = r.ParseForm()
		code := r.PostForm.Get("code")
		if r.PostForm.Get("client_id") != "Iv1.test" || r.PostForm.Get("client_secret") != "client-secret" {
			reply(map[string]any{"error": "incorrect_client_credentials"})
		} else if _, ok := g.users[code]; !ok {
			reply(map[string]any{"error": "bad_verification_code"})
		} else {
			reply(map[string]any{"access_token": "ghu_" + code, "token_type": "bearer"})
		}
	case authed && r.URL.Path == "/user":
		reply(map[string]any{"id": user.id, "login": user.login})
	case authed && r.URL.Path == "/user/installations":
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		list := []map[string]any{}
		for i, id := range user.installs {
			if i >= (page-1)*100 && i < page*100 {
				list = append(list, map[string]any{"id": id})
			}
		}
		reply(map[string]any{"total_count": len(user.installs), "installations": list})
	case authed && strings.HasPrefix(r.URL.Path, "/user/memberships/orgs/"):
		role, ok := user.roles[strings.TrimPrefix(r.URL.Path, "/user/memberships/orgs/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		reply(map[string]any{"state": "active", "role": role})
	case strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ey") && strings.HasPrefix(r.URL.Path, "/app/installations/"):
		raw, mint := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/app/installations/"), "/access_tokens")
		id, _ := strconv.ParseInt(raw, 10, 64)
		acct, ok := g.installations[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if mint {
			w.WriteHeader(http.StatusCreated)
			reply(map[string]any{"token": "ghs_install", "expires_at": time.Now().Add(time.Hour)})
			return
		}
		reply(map[string]any{"id": id, "account": map[string]any{"id": acct.id, "login": acct.login, "type": acct.kind}})
	default:
		http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusUnauthorized)
	}
}

type linkWorld struct {
	*authzWorld
	gh   *fakeGitHub
	next int64
}

func newLinkWorld(t *testing.T) *linkWorld {
	w := &linkWorld{authzWorld: newAuthzWorld(t), gh: &fakeGitHub{users: map[string]fakeGitHubUser{}, installations: map[int64]fakeGitHubAccount{}}}
	w.gh.srv = httptest.NewServer(http.HandlerFunc(w.gh.serve))
	t.Cleanup(w.gh.srv.Close)
	n, err := strconv.ParseInt(w.id, 16, 64)
	w.noErr(err)
	w.next = 5_000_000_000_000 + n*1000
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	w.noErr(err)
	values := map[string]string{
		"github_app.app_id":        "42",
		"github_app.slug":          "shipyard-test",
		"github_app.private_key":   string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})),
		"github_app.api_base_url":  w.gh.srv.URL,
		"github_app.client_id":     "Iv1.test",
		"github_app.client_secret": "client-secret",
	}
	keys := make([]string, 0, len(values))
	for k, v := range values {
		keys = append(keys, k)
		w.noErr(w.s.settings.Set(w.ctx, k, v, k != "github_app.app_id" && k != "github_app.slug", w.root.ID))
	}
	t.Cleanup(func() {
		_, _ = w.s.pool.Exec(context.Background(), `DELETE FROM instance_settings WHERE key = ANY($1)`, keys)
	})
	return w
}

func (w *linkWorld) installation(login, kind string, accountID int64) int64 {
	w.gh.mu.Lock()
	defer w.gh.mu.Unlock()
	w.next++
	w.gh.installations[w.next] = fakeGitHubAccount{id: accountID, login: login, kind: kind}
	return w.next
}

func (w *linkWorld) githubUser(code string, id int64, roles map[string]string, installs ...int64) {
	w.gh.mu.Lock()
	defer w.gh.mu.Unlock()
	w.gh.users[code] = fakeGitHubUser{id: id, login: code + "-gh", installs: installs, roles: roles}
}

func (w *linkWorld) start(cred, orgID string) string {
	w.t.Helper()
	rec := w.call(cred, "GET", "/api/v1/orgs/"+orgID+"/forge/github-app/install?redirect=false", "")
	var out struct {
		InstallURL string `json:"install_url"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		w.t.Fatalf("start install: %d %s", rec.Code, rec.Body.String())
	}
	u, err := url.Parse(out.InstallURL)
	w.noErr(err)
	if u.Query().Get("state") == "" {
		w.t.Fatalf("install url has no state: %s", out.InstallURL)
	}
	return u.Query().Get("state")
}

func (w *linkWorld) callback(cred, state string, installationID int64, code string) (string, string) {
	w.t.Helper()
	q := url.Values{"installation_id": {strconv.FormatInt(installationID, 10)}, "code": {code}, "setup_action": {"install"}}
	if state != "" {
		q.Set("state", state)
	}
	rec := w.call(cred, "GET", "/api/v1/forge/github-app/callback?"+q.Encode(), "")
	if rec.Code != http.StatusFound {
		w.t.Fatalf("callback: %d %s", rec.Code, rec.Body.String())
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	w.noErr(err)
	return loc.Query().Get("credential_id"), loc.Query().Get("error")
}

func (w *linkWorld) linkedOrgs(installationID int64) []string {
	w.t.Helper()
	var out []string
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT COALESCE(array_agg(organization_id::text), '{}') FROM forge_credentials WHERE installation_id = $1`, strconv.FormatInt(installationID, 10)).Scan(&out))
	return out
}

func (w *linkWorld) audits(action string, installationID int64, reason string) int {
	w.t.Helper()
	var n int
	w.noErr(w.s.pool.QueryRow(w.ctx, `
		SELECT count(*) FROM audit_events
		WHERE action = $1 AND metadata->>'installation_id' = $2 AND ($3 = '' OR metadata->>'reason' = $3)
	`, action, strconv.FormatInt(installationID, 10), reason).Scan(&n))
	return n
}

func (w *linkWorld) expectRejected(name string, installationID int64, reason, credID, errMsg string) {
	w.t.Helper()
	if credID != "" || errMsg == "" {
		w.t.Errorf("%s: callback linked (credential %q, error %q)", name, credID, errMsg)
	}
	if got := w.linkedOrgs(installationID); len(got) != 0 {
		w.t.Errorf("%s: installation linked to %v", name, got)
	}
	if w.audits("github_app.link_rejected", installationID, reason) == 0 {
		w.t.Errorf("%s: no github_app.link_rejected audit with reason %s", name, reason)
	}
}

func TestGitHubAppInstallStateIsRequiredBoundAndSingleUse(t *testing.T) {
	w := newLinkWorld(t)
	owner := w.session(w.owner)
	inst := w.installation("acme", "Organization", 9001)
	w.githubUser("owner", 1001, map[string]string{"acme": "admin"}, inst)

	cred, msg := w.callback(owner, "", inst, "owner")
	w.expectRejected("missing state", inst, "missing_state", cred, msg)

	cred, msg = w.callback(owner, "forged-state-value", inst, "owner")
	w.expectRejected("forged state", inst, "invalid_state", cred, msg)

	expired := w.start(owner, w.orgA.ID)
	_, err := w.s.pool.Exec(w.ctx, `UPDATE github_app_install_states SET expires_at = now() - interval '1 second' WHERE user_id = $1`, w.owner.ID)
	w.noErr(err)
	cred, msg = w.callback(owner, expired, inst, "owner")
	w.expectRejected("expired state", inst, "invalid_state", cred, msg)

	state := w.start(owner, w.orgA.ID)
	cred, msg = w.callback(w.session(w.admin), state, inst, "owner")
	w.expectRejected("state of another user", inst, "invalid_state", cred, msg)
	cred, msg = w.callback(w.session(w.owner), state, inst, "owner")
	w.expectRejected("state of another session", inst, "invalid_state", cred, msg)

	cred, msg = w.callback(owner, state, inst, "owner")
	if cred == "" || msg != "" {
		t.Fatalf("bound state was burned by a foreign callback: credential %q error %q", cred, msg)
	}
	cred, msg = w.callback(owner, state, inst, "owner")
	if cred != "" || !strings.Contains(msg, "already used") {
		t.Fatalf("replayed state accepted: credential %q error %q", cred, msg)
	}
	if got := w.linkedOrgs(inst); len(got) != 1 || got[0] != w.orgA.ID {
		t.Fatalf("installation linked to %v, want only %s", got, w.orgA.ID)
	}
}

func TestGitHubAppInstallVerifiesTheGitHubUser(t *testing.T) {
	w := newLinkWorld(t)
	owner := w.session(w.owner)
	other := w.installation("acme", "Organization", 9001)

	missing := w.installation("acme", "Organization", 9001)
	w.githubUser("outsider", 1002, map[string]string{"acme": "admin"}, other)
	cred, msg := w.callback(owner, w.start(owner, w.orgA.ID), missing, "outsider")
	w.expectRejected("installation absent from /user/installations", missing, "installation_not_accessible", cred, msg)

	member := w.installation("acme", "Organization", 9001)
	w.githubUser("member", 1003, map[string]string{"acme": "member"}, member)
	cred, msg = w.callback(owner, w.start(owner, w.orgA.ID), member, "member")
	w.expectRejected("non-admin org member", member, "not_org_admin", cred, msg)

	stranger := w.installation("acme", "Organization", 9001)
	w.githubUser("stranger", 1004, nil, stranger)
	cred, msg = w.callback(owner, w.start(owner, w.orgA.ID), stranger, "stranger")
	w.expectRejected("not an org member", stranger, "not_org_admin", cred, msg)

	personal := w.installation("someone-else", "User", 7777)
	w.githubUser("impostor", 1005, nil, personal)
	cred, msg = w.callback(owner, w.start(owner, w.orgA.ID), personal, "impostor")
	w.expectRejected("personal installation of another user", personal, "account_mismatch", cred, msg)

	bogus := w.installation("acme", "Organization", 9001)
	mine := w.installation("owner-gh", "User", 1001)
	w.githubUser("owner", 1001, map[string]string{"acme": "admin"}, bogus, mine)
	cred, msg = w.callback(owner, w.start(owner, w.orgA.ID), bogus, "not-a-real-code")
	w.expectRejected("forged oauth code", bogus, "authorization_code_invalid", cred, msg)

	cred, msg = w.callback(owner, w.start(owner, w.orgA.ID), mine, "owner")
	if cred == "" || msg != "" {
		t.Fatalf("personal installation of the user was rejected: %q", msg)
	}
}

func TestGitHubAppVerifiedLinkIsAudited(t *testing.T) {
	w := newLinkWorld(t)
	owner := w.session(w.owner)
	inst := w.installation("acme", "Organization", 9001)
	installs := make([]int64, 0, 150)
	for i := range 149 {
		installs = append(installs, int64(i+1))
	}
	w.githubUser("owner", 1001, map[string]string{"acme": "admin"}, append(installs, inst)...)

	cred, msg := w.callback(owner, w.start(owner, w.orgA.ID), inst, "owner")
	if cred == "" || msg != "" {
		t.Fatalf("verified install on page 2 was rejected: %q", msg)
	}
	var method, ghUser string
	w.noErr(w.s.pool.QueryRow(w.ctx, `
		SELECT metadata->>'method', metadata->>'github_user' FROM audit_events
		WHERE action = 'github_app.linked' AND resource_id = $1 AND organization_id = $2 AND actor_user_id = $3
	`, cred, w.orgA.ID, w.owner.ID).Scan(&method, &ghUser))
	if method != "verified_install" || ghUser != "owner-gh" {
		t.Fatalf("link audit = %q/%q", method, ghUser)
	}
	var leaks int
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FROM audit_events WHERE metadata::text LIKE '%ghu_%'`).Scan(&leaks))
	if leaks != 0 {
		t.Fatal("github user token reached the audit log")
	}

	rec := w.call(owner, "DELETE", "/api/v1/orgs/"+w.orgA.ID+"/forge/credentials/"+cred, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("unlink: %d %s", rec.Code, rec.Body.String())
	}
	if w.audits("github_app.unlinked", inst, "") != 1 {
		t.Fatal("unlink was not audited")
	}
}

func TestGitHubAppInstallCannotBeClaimedByAnotherOrg(t *testing.T) {
	w := newLinkWorld(t)
	inst := w.installation("acme", "Organization", 9001)
	w.githubUser("victim", 2001, map[string]string{"acme": "admin"}, inst)
	w.githubUser("owner", 1001, map[string]string{"acme": "admin"}, inst)

	victim := w.session(w.victim)
	if cred, msg := w.callback(victim, w.start(victim, w.orgB.ID), inst, "victim"); cred == "" {
		t.Fatalf("victim link failed: %q", msg)
	}
	owner := w.session(w.owner)
	cred, msg := w.callback(owner, w.start(owner, w.orgA.ID), inst, "owner")
	if cred != "" || !strings.Contains(msg, "already linked") {
		t.Fatalf("cross-org claim: credential %q error %q", cred, msg)
	}
	if got := w.linkedOrgs(inst); len(got) != 1 || got[0] != w.orgB.ID {
		t.Fatalf("installation linked to %v", got)
	}
	if w.audits("github_app.link_rejected", inst, "linked_elsewhere") != 1 {
		t.Fatal("cross-org claim was not audited")
	}

	stale := w.installation("acme", "Organization", 9001)
	w.githubUser("owner", 1001, map[string]string{"acme": "admin"}, stale)
	must(w.s.scm.Create(w.ctx, scm.CreateInput{OrganizationID: w.orgB.ID, ProjectID: w.pB.ID, Provider: "github", Name: "stale", BaseURL: "https://github.com", RepoOwner: "acme", RepoName: "r", InstallationID: strconv.FormatInt(stale, 10), ActorID: w.victim.ID}))
	cred, msg = w.callback(owner, w.start(owner, w.orgA.ID), stale, "owner")
	w.expectRejected("installation still used by another org's connections", stale, "linked_elsewhere", cred, msg)
}

func TestGitHubAppConcurrentClaimsHaveOneWinner(t *testing.T) {
	w := newLinkWorld(t)
	inst := w.installation("acme", "Organization", 9001)
	const n = 8
	sessions, states := make([]string, n), make([]string, n)
	for i := range n {
		code := fmt.Sprintf("racer%d", i)
		u := must(w.s.identity.CreateUser(w.ctx, code+w.id, code+w.id+"@example.test", "", "correct-horse-battery"))
		org := must(w.s.orgs.CreateOrganization(w.ctx, u.ID, fmt.Sprintf("race%d-%s", i, w.id), "Race", ""))
		w.githubUser(code, int64(3000+i), map[string]string{"acme": "admin"}, inst)
		sessions[i] = w.session(u)
		states[i] = w.start(sessions[i], org.ID)
	}
	results := make([]*httptest.ResponseRecorder, n)
	var wg sync.WaitGroup
	for i := range n {
		q := url.Values{"state": {states[i]}, "installation_id": {strconv.FormatInt(inst, 10)}, "code": {fmt.Sprintf("racer%d", i)}}
		wg.Go(func() {
			results[i] = w.call(sessions[i], "GET", "/api/v1/forge/github-app/callback?"+q.Encode(), "")
		})
	}
	wg.Wait()
	wins := 0
	for _, rec := range results {
		if strings.Contains(rec.Header().Get("Location"), "credential_id=") {
			wins++
		}
	}
	if wins != 1 || len(w.linkedOrgs(inst)) != 1 {
		t.Fatalf("verified callbacks: %d winners, linked to %v", wins, w.linkedOrgs(inst))
	}

	adminInst := w.installation("acme", "Organization", 9001)
	root := w.session(w.root)
	targets := make([]orgs.Organization, n)
	for i := range n {
		targets[i] = must(w.s.orgs.CreateOrganization(w.ctx, w.root.ID, fmt.Sprintf("adm%d-%s", i, w.id), "Admin race", ""))
	}
	codes := make([]int, n)
	for i := range n {
		wg.Go(func() {
			codes[i] = w.call(root, "POST", "/api/v1/orgs/"+targets[i].ID+"/forge/github-app/link", fmt.Sprintf(`{"installation_id":"%d"}`, adminInst)).Code
		})
	}
	wg.Wait()
	ok, conflicts := 0, 0
	for _, c := range codes {
		switch {
		case c >= 200 && c < 300:
			ok++
		case c == http.StatusConflict:
			conflicts++
		}
	}
	if ok != 1 || conflicts != n-1 {
		t.Fatalf("admin links: %v", codes)
	}
}

func TestGitHubAppManualLinkIsInstanceAdminOnly(t *testing.T) {
	w := newLinkWorld(t)
	inst := w.installation("acme", "Organization", 9001)
	body := fmt.Sprintf(`{"installation_id":"%d"}`, inst)
	link := func(cred string, org orgs.Organization) *httptest.ResponseRecorder {
		return w.call(cred, "POST", "/api/v1/orgs/"+org.ID+"/forge/github-app/link", body)
	}

	if rec := link(w.session(w.owner), w.orgA); rec.Code != http.StatusForbidden {
		t.Fatalf("org owner linked by raw id: %d %s", rec.Code, rec.Body.String())
	}
	if got := w.linkedOrgs(inst); len(got) != 0 || w.audits("github_app.link_rejected", inst, "not_instance_admin") != 1 {
		t.Fatalf("org owner claim: linked %v, rejection not audited", got)
	}

	root := w.session(w.root)
	w.noErr(w.s.orgs.AddMember(w.ctx, w.orgA.ID, w.root.ID, "owner"))
	w.noErr(w.s.orgs.AddMember(w.ctx, w.orgB.ID, w.root.ID, "owner"))
	if rec := link(root, w.orgA); rec.Code != http.StatusOK {
		t.Fatalf("admin link: %d %s", rec.Code, rec.Body.String())
	}
	if w.audits("github_app.linked", inst, "") != 1 {
		t.Fatal("admin link not audited")
	}
	if rec := link(root, w.orgB); rec.Code != http.StatusConflict {
		t.Fatalf("admin relinked a claimed installation to another org: %d %s", rec.Code, rec.Body.String())
	}

	stale := w.installation("acme", "Organization", 9001)
	conn := must(w.s.scm.Create(w.ctx, scm.CreateInput{OrganizationID: w.orgB.ID, ProjectID: w.pB.ID, Provider: "github", Name: "stale", BaseURL: "https://github.com", RepoOwner: "acme", RepoName: "r", InstallationID: strconv.FormatInt(stale, 10), ActorID: w.victim.ID}))
	if rec := w.call(root, "POST", "/api/v1/orgs/"+w.orgA.ID+"/forge/github-app/link", fmt.Sprintf(`{"installation_id":"%d"}`, stale)); rec.Code != http.StatusOK {
		t.Fatalf("admin takeover: %d %s", rec.Code, rec.Body.String())
	}
	var detached string
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT installation_id FROM scm_connections WHERE id = $1`, conn.ID).Scan(&detached))
	var changes int
	w.noErr(w.s.pool.QueryRow(w.ctx, `
		SELECT count(DISTINCT organization_id) FROM audit_events
		WHERE action = 'github_app.ownership_changed' AND metadata->>'installation_id' = $1
	`, strconv.FormatInt(stale, 10)).Scan(&changes))
	if detached != "" || changes != 2 {
		t.Fatalf("ownership change: connection still bound to %q, audited in %d orgs", detached, changes)
	}
}

func TestGitHubAppInstallFailsClosedWithoutOAuthClient(t *testing.T) {
	w := newLinkWorld(t)
	owner := w.session(w.owner)
	inst := w.installation("acme", "Organization", 9001)
	w.githubUser("owner", 1001, map[string]string{"acme": "admin"}, inst)
	state := w.start(owner, w.orgA.ID)
	w.noErr(w.s.settings.Set(w.ctx, "github_app.client_secret", "", true, w.root.ID))

	rec := w.call(owner, "GET", "/api/v1/orgs/"+w.orgA.ID+"/forge/github-app/install?redirect=false", "")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "client secret") {
		t.Fatalf("install without oauth client: %d %s", rec.Code, rec.Body.String())
	}
	cred, msg := w.callback(owner, state, inst, "owner")
	w.expectRejected("callback without oauth client", inst, "verification_failed", cred, msg)
	if !strings.Contains(msg, "client secret") {
		t.Fatalf("callback error is not admin-facing: %q", msg)
	}
}
