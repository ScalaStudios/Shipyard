package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/orgs"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/scm"
)

type hookWorld struct {
	t            *testing.T
	ctx          context.Context
	s            *Server
	h            http.Handler
	id           string
	user         identity.User
	org          orgs.Organization
	pA, pB       orgs.Project
	connA, connB scm.Connection
	seq          int
}

func newHookWorld(t *testing.T) *hookWorld {
	t.Helper()
	ctx := context.Background()
	s, id := newDBTestServer(t)
	hw := &hookWorld{t: t, ctx: ctx, s: s, h: s.Handler(), id: id}
	hw.user = must(s.identity.CreateUser(ctx, "hook"+id, "hook"+id+"@example.test", "", "correct-horse-battery"))
	hw.org = must(s.orgs.CreateOrganization(ctx, hw.user.ID, "hooks"+id, "Hooks", ""))
	hw.pA = must(s.orgs.CreateProject(ctx, hw.user.ID, hw.org.ID, "alpha", "Alpha", ""))
	hw.pB = must(s.orgs.CreateProject(ctx, hw.user.ID, hw.org.ID, "bravo", "Bravo", ""))
	conn := func(p orgs.Project, secret string) scm.Connection {
		must(s.pipelines.UpsertDefinition(ctx, p.ID, hw.user.ID, "ci", "jobs:\n  build:\n    steps: [{run: \"true\"}]\n"))
		return must(s.scm.Create(ctx, scm.CreateInput{
			OrganizationID: hw.org.ID, ProjectID: p.ID, Provider: "gitea", Name: "origin", BaseURL: "http://127.0.0.1:1",
			RepoOwner: "acme" + id, RepoName: "app", WebhookSecret: secret, ActorID: hw.user.ID,
		}))
	}
	hw.connA = conn(hw.pA, "secret-a-"+id)
	hw.connB = conn(hw.pB, "secret-b-"+id)
	return hw
}

func (hw *hookWorld) push() string {
	hw.seq++
	return fmt.Sprintf(`{"ref":"refs/heads/main","after":"%040x","repository":{"name":"app","owner":{"login":"acme%s"}}}`, hw.seq, hw.id)
}

func hmacHex(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return hex.EncodeToString(mac.Sum(nil))
}

func (hw *hookWorld) send(query, body, signature, delivery string) *httptest.ResponseRecorder {
	hw.t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/gitea"+query, strings.NewReader(body))
	req.Header.Set("X-Gitea-Event", "push")
	req.Header.Set("X-Gitea-Delivery", delivery)
	if signature != "" {
		req.Header.Set("X-Gitea-Signature", signature)
	}
	rec := httptest.NewRecorder()
	hw.h.ServeHTTP(rec, req)
	return rec
}

func (hw *hookWorld) count(query string, args ...any) int {
	hw.t.Helper()
	var n int
	if err := hw.s.pool.QueryRow(hw.ctx, query, args...).Scan(&n); err != nil {
		hw.t.Fatal(err)
	}
	return n
}

func (hw *hookWorld) deliveries(p orgs.Project) int {
	return hw.count(`SELECT count(*) FROM webhook_deliveries WHERE project_id = $1`, p.ID)
}

func (hw *hookWorld) runs(p orgs.Project) int {
	return hw.count(`SELECT count(*) FROM pipeline_runs WHERE project_id = $1`, p.ID)
}

func TestWebhookRejectsUnsignedAndForgedDeliveries(t *testing.T) {
	hw := newHookWorld(t)
	body := hw.push()
	good := hmacHex(hw.connA.WebhookSecret, body)
	tampered := strings.Replace(body, `"refs/heads/main"`, `"refs/heads/evil"`, 1)
	cases := []struct{ name, query, body, sig string }{
		{"unsigned with project_id", "?project_id=" + hw.pA.ID, body, ""},
		{"unsigned with connection_id", "?connection_id=" + hw.connA.ID, body, ""},
		{"unsigned by repository", "", body, ""},
		{"wrong secret", "?connection_id=" + hw.connA.ID, body, hmacHex("guess", body)},
		{"empty key", "?connection_id=" + hw.connA.ID, body, hmacHex("", body)},
		{"signature over modified body", "?connection_id=" + hw.connA.ID, tampered, good},
		{"signature over modified body by repository", "", tampered, good},
		{"nonexistent connection", "?connection_id=00000000-0000-4000-8000-000000000000", body, good},
		{"malformed connection", "?connection_id=x'--", body, good},
		{"unknown repository", "?project_id=" + hw.pA.ID, strings.Replace(body, "acme", "other", 1), good},
	}
	var first *httptest.ResponseRecorder
	for i, c := range cases {
		rec := hw.send(c.query, c.body, c.sig, "forged-"+hw.id+"-"+string(rune('a'+i)))
		if first == nil {
			first = rec
		}
		if rec.Code != http.StatusUnauthorized || rec.Body.String() != first.Body.String() {
			t.Errorf("%s: got %d %s", c.name, rec.Code, rec.Body.String())
		}
	}
	if n := hw.deliveries(hw.pA) + hw.deliveries(hw.pB); n != 0 {
		t.Fatalf("rejected deliveries stored in project history: %d", n)
	}
	if n := hw.count(`SELECT count(*) FROM webhook_deliveries WHERE delivery_id LIKE $1`, "forged-"+hw.id+"%"); n != 0 {
		t.Fatalf("rejected deliveries stored without project: %d", n)
	}
	if n := hw.runs(hw.pA) + hw.runs(hw.pB); n != 0 {
		t.Fatalf("rejected deliveries started %d runs", n)
	}
	if n := hw.count(`SELECT count(*) FROM audit_events WHERE action = 'webhook.rejected' AND organization_id IS NULL AND project_id IS NULL AND resource_id LIKE $1`, "forged-"+hw.id+"%"); n != len(cases) {
		t.Fatalf("security log has %d rejected entries, want %d", n, len(cases))
	}
}

func TestWebhookValidDeliveryTriggersRun(t *testing.T) {
	hw := newHookWorld(t)
	body := hw.push()
	rec := hw.send("?connection_id="+hw.connA.ID, body, hmacHex(hw.connA.WebhookSecret, body), "ok-"+hw.id)
	var out struct {
		Status string `json:"status"`
		RunID  string `json:"run_id"`
	}
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Status != "processed" || out.RunID == "" {
		t.Fatalf("valid delivery: got %d %s", rec.Code, rec.Body.String())
	}
	if hw.runs(hw.pA) != 1 || hw.deliveries(hw.pA) != 1 || hw.runs(hw.pB) != 0 {
		t.Fatalf("runs A=%d deliveries A=%d runs B=%d", hw.runs(hw.pA), hw.deliveries(hw.pA), hw.runs(hw.pB))
	}
}

func TestWebhookRoutesOnlyToVerifiedConnection(t *testing.T) {
	hw := newHookWorld(t)
	body := hw.push()
	sigA := hmacHex(hw.connA.WebhookSecret, body)

	if rec := hw.send("?connection_id="+hw.connB.ID, body, sigA, "x-"+hw.id+"-1"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("project A secret against project B connection: got %d %s", rec.Code, rec.Body.String())
	}
	if rec := hw.send("?project_id="+hw.pB.ID, body, sigA, "x-"+hw.id+"-2"); rec.Code != http.StatusAccepted {
		t.Fatalf("project A secret with project_id=B: got %d %s", rec.Code, rec.Body.String())
	}
	if hw.deliveries(hw.pB) != 0 || hw.runs(hw.pB) != 0 {
		t.Fatalf("client-supplied project_id routed into project B: deliveries=%d runs=%d", hw.deliveries(hw.pB), hw.runs(hw.pB))
	}
	if hw.deliveries(hw.pA) != 1 || hw.runs(hw.pA) != 1 {
		t.Fatalf("project A: deliveries=%d runs=%d", hw.deliveries(hw.pA), hw.runs(hw.pA))
	}

	body = hw.push()
	if rec := hw.send("", body, hmacHex(hw.connB.WebhookSecret, body), "x-"+hw.id+"-3"); rec.Code != http.StatusAccepted {
		t.Fatalf("project B secret: got %d %s", rec.Code, rec.Body.String())
	}
	if hw.runs(hw.pA) != 1 || hw.runs(hw.pB) != 1 {
		t.Fatalf("after B delivery runs A=%d B=%d", hw.runs(hw.pA), hw.runs(hw.pB))
	}
}

func TestWebhookReplayIsRejected(t *testing.T) {
	hw := newHookWorld(t)
	secret := hw.connA.WebhookSecret
	body := hw.push()
	delivery := "replay-" + hw.id
	if rec := hw.send("", body, hmacHex(secret, body), delivery); rec.Code != http.StatusAccepted {
		t.Fatalf("first delivery: got %d %s", rec.Code, rec.Body.String())
	}
	if rec := hw.send("", body, hmacHex(secret, body), delivery); rec.Code != http.StatusConflict {
		t.Fatalf("replayed delivery: got %d %s", rec.Code, rec.Body.String())
	}
	if rec := hw.send("", body, hmacHex(secret, body), delivery+"-renamed"); rec.Code != http.StatusConflict {
		t.Fatalf("replay with new delivery id: got %d %s", rec.Code, rec.Body.String())
	}
	other := hw.push()
	if rec := hw.send("", other, hmacHex(secret, other), delivery); rec.Code != http.StatusConflict {
		t.Fatalf("reused delivery id: got %d %s", rec.Code, rec.Body.String())
	}
	if hw.runs(hw.pA) != 1 || hw.deliveries(hw.pA) != 1 {
		t.Fatalf("replays reached the project: runs=%d deliveries=%d", hw.runs(hw.pA), hw.deliveries(hw.pA))
	}
	if rec := hw.send("", other, hmacHex(secret, other), delivery+"-next"); rec.Code != http.StatusAccepted {
		t.Fatalf("fresh delivery: got %d %s", rec.Code, rec.Body.String())
	}
	if hw.runs(hw.pA) != 2 {
		t.Fatalf("fresh delivery did not run: %d", hw.runs(hw.pA))
	}
}

func TestWebhookConnectionWithoutSecretIsDisabledUntilRotated(t *testing.T) {
	hw := newHookWorld(t)
	old := hw.connA.WebhookSecret
	must(hw.s.pool.Exec(hw.ctx, `UPDATE scm_connections SET webhook_secret = '' WHERE id = $1`, hw.connA.ID))
	base := "/api/v1/orgs/" + hw.org.ID + "/projects/" + hw.pA.ID + "/scm/connections"
	token, _, err := hw.s.identity.CreateSession(hw.ctx, hw.user.ID, time.Hour, "127.0.0.1", "hook-test")
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		rec := httptest.NewRecorder()
		hw.h.ServeHTTP(rec, req)
		return rec
	}
	if rec := call("GET", base); !strings.Contains(rec.Body.String(), `"has_webhook_secret":false`) {
		t.Fatalf("connection without secret not flagged: %s", rec.Body.String())
	}

	body := hw.push()
	for name, sig := range map[string]string{"unsigned": "", "empty key": hmacHex("", body), "previous secret": hmacHex(old, body)} {
		if rec := hw.send("?connection_id="+hw.connA.ID, body, sig, "nosecret-"+hw.id+"-"+name); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: got %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if hw.deliveries(hw.pA) != 0 || hw.runs(hw.pA) != 0 {
		t.Fatalf("secretless connection accepted deliveries")
	}

	rec := call("POST", base+"/"+hw.connA.ID+"/webhook-secret")
	var rotated struct {
		WebhookSecret string `json:"webhook_secret"`
		WebhookURL    string `json:"webhook_url"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &rotated) != nil || len(rotated.WebhookSecret) < 32 || !strings.Contains(rotated.WebhookURL, hw.connA.ID) {
		t.Fatalf("rotate: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call("GET", base); !strings.Contains(rec.Body.String(), `"has_webhook_secret":true`) || strings.Contains(rec.Body.String(), rotated.WebhookSecret) {
		t.Fatalf("rotated connection listing: %s", rec.Body.String())
	}
	if rec := call("POST", base+"/"+hw.connB.ID+"/webhook-secret"); rec.Code != http.StatusNotFound {
		t.Fatalf("rotate another project's connection: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call("POST", base+"/not-a-uuid/webhook-secret"); rec.Code != http.StatusNotFound {
		t.Fatalf("rotate malformed id: %d %s", rec.Code, rec.Body.String())
	}
	if rec := hw.send("?connection_id="+hw.connA.ID, body, hmacHex(rotated.WebhookSecret, body), "nosecret-"+hw.id+"-new"); rec.Code != http.StatusAccepted {
		t.Fatalf("rotated secret: got %d %s", rec.Code, rec.Body.String())
	}
	if hw.runs(hw.pA) != 1 {
		t.Fatalf("rotated secret did not trigger a run")
	}
}

func TestWebhookGitLabTokenIsRequired(t *testing.T) {
	hw := newHookWorld(t)
	conn := must(hw.s.scm.Create(hw.ctx, scm.CreateInput{
		OrganizationID: hw.org.ID, ProjectID: hw.pA.ID, Provider: "gitlab", Name: "lab", BaseURL: "http://127.0.0.1:1",
		RepoOwner: "group" + hw.id, RepoName: "app", ActorID: hw.user.ID,
	}))
	body := `{"object_kind":"push","ref":"refs/heads/main","checkout_sha":"` + strings.Repeat("b", 40) + `","project":{"name":"app","path_with_namespace":"group` + hw.id + `/app"}}`
	send := func(token string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/gitlab", strings.NewReader(body))
		req.Header.Set("X-Gitlab-Event", "Push Hook")
		if token != "" {
			req.Header.Set("X-Gitlab-Token", token)
		}
		rec := httptest.NewRecorder()
		hw.h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := send(""); code != http.StatusUnauthorized {
		t.Fatalf("missing token: %d", code)
	}
	if code := send(conn.WebhookSecret + "x"); code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", code)
	}
	if code := send(conn.WebhookSecret); code != http.StatusAccepted {
		t.Fatalf("valid token: %d", code)
	}
	if hw.runs(hw.pA) != 1 {
		t.Fatalf("gitlab delivery runs: %d", hw.runs(hw.pA))
	}
}

func TestWebhookRejectionLoggingIsRateLimited(t *testing.T) {
	hw := newHookWorld(t)
	body := hw.push()
	for i := 0; i < 45; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/gitea", strings.NewReader(body))
		req.RemoteAddr = "203.0.113.77:4000"
		req.Header.Set("X-Gitea-Event", "push")
		req.Header.Set("X-Gitea-Delivery", "flood-"+hw.id)
		rec := httptest.NewRecorder()
		hw.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("flood request %d: %d", i, rec.Code)
		}
	}
	if n := hw.count(`SELECT count(*) FROM audit_events WHERE action = 'webhook.rejected' AND resource_id = $1`, "flood-"+hw.id); n != 30 {
		t.Fatalf("security log entries for flood: %d, want 30", n)
	}
}

func TestGitHubAppDeliveryWithoutConnectionIsNotStored(t *testing.T) {
	hw := newHookWorld(t)
	appSecret := "app-" + hw.id
	if err := hw.s.settings.Set(hw.ctx, keyGitHubAppWebhookSecret, appSecret, true, hw.user.ID); err != nil {
		t.Fatal(err)
	}
	body := `{"zen":"ping","hook_id":1}`
	send := func(secret string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github?project_id="+hw.pA.ID, strings.NewReader(body))
		req.Header.Set("X-GitHub-Event", "ping")
		req.Header.Set("X-GitHub-Delivery", "app-"+hw.id)
		req.Header.Set("X-Hub-Signature-256", "sha256="+hmacHex(secret, body))
		rec := httptest.NewRecorder()
		hw.h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := send("wrong"); code != http.StatusUnauthorized {
		t.Fatalf("wrong app secret: %d", code)
	}
	if code := send(appSecret); code != http.StatusAccepted {
		t.Fatalf("app ping: %d", code)
	}
	if n := hw.count(`SELECT count(*) FROM webhook_deliveries WHERE delivery_id = $1`, "app-"+hw.id); n != 0 || hw.deliveries(hw.pA) != 0 {
		t.Fatalf("unroutable app delivery stored: %d", n)
	}
}
