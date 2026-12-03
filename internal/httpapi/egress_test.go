package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/settings"
)

func TestEgressAllowlistIsInstanceAdminOnly(t *testing.T) {
	w := newAuthzWorld(t)
	set := `{"key":"egress.private_allowlist","value":"0.0.0.0/0"}`
	for _, u := range []identity.User{w.owner, w.admin, w.dev} {
		if rec := w.call(w.session(u), "PUT", "/api/v1/settings/instance", set); rec.Code != http.StatusForbidden {
			t.Errorf("%s: got %d want 403", u.Username, rec.Code)
		}
	}
	if rec := w.call(w.token(w.owner, allPermissions(), []string{w.orgA.ID}, nil, nil), "PUT", "/api/v1/settings/instance", set); rec.Code != http.StatusForbidden {
		t.Errorf("token: got %d want 403", rec.Code)
	}
	if got := w.s.settings.Values(w.ctx)[settings.KeyEgressAllow]; got != "127.0.0.1" {
		t.Fatalf("allowlist changed by non-admin: %q", got)
	}
	root := w.session(w.root)
	if rec := w.call(root, "PUT", "/api/v1/settings/instance", `{"key":"egress.private_allowlist","value":"10.0.0.0/33"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid cidr: got %d want 400", rec.Code)
	}
	if rec := w.call(root, "PUT", "/api/v1/settings/instance", `{"key":"egress.private_allowlist","value":"127.0.0.1"}`); rec.Code != http.StatusOK {
		t.Errorf("admin: got %d want 200: %s", rec.Code, rec.Body.String())
	}
}

func TestForgeDestinationsFollowEgressPolicy(t *testing.T) {
	w := newAuthzWorld(t)
	owner := w.session(w.owner)
	base := "/api/v1/orgs/" + w.orgA.ID + "/forge/credentials"
	for i, u := range []string{
		"https://10.255.255.1", "https://169.254.169.254", "https://[fd00:ec2::254]", "https://2130706433",
		"https://0x7f.1", "http://forge.example.com", "ftp://forge.example.com", "https://user:pw@forge.example.com",
	} {
		rec := w.call(owner, "POST", base, `{"provider":"gitea","name":"bad`+string(rune('a'+i))+`","base_url":"`+u+`","access_token":"x"}`)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "outbound policy") {
			t.Errorf("%s: got %d want 400: %s", u, rec.Code, rec.Body.String())
		}
	}
	if rec := w.call(owner, "POST", "/api/v1/orgs/"+w.orgA.ID+"/projects/"+w.pA.ID+"/scm/connections", `{"provider":"gitea","name":"meta","base_url":"https://169.254.169.254","repo_owner":"o","repo_name":"r"}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "outbound policy") {
		t.Errorf("scm connection to metadata: got %d want 400", rec.Code)
	}

	forge := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/user/orgs" {
			_, _ = rw.Write([]byte(`[{"username":"lan-org"}]`))
			return
		}
		rw.WriteHeader(http.StatusUnauthorized)
		_, _ = rw.Write([]byte(`{"message":"remote-body-canary"}`))
	}))
	defer forge.Close()
	if rec := w.call(w.session(w.root), "PUT", "/api/v1/settings/instance", `{"key":"egress.private_allowlist","value":"127.0.0.1"}`); rec.Code != http.StatusOK {
		t.Fatalf("admin allowlist: %d %s", rec.Code, rec.Body.String())
	}
	rec := w.call(owner, "POST", base, `{"provider":"gitea","name":"lan","base_url":"`+forge.URL+`","access_token":"x"}`)
	var created struct {
		Credential struct{ ID string } `json:"credential"`
	}
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &created) != nil {
		t.Fatalf("allowlisted private forge: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.call(owner, "GET", base+"/"+created.Credential.ID+"/remote-orgs", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "lan-org") {
		t.Fatalf("remote orgs: %d %s", rec.Code, rec.Body.String())
	}
	rec = w.call(owner, "GET", base+"/"+created.Credential.ID+"/remote-repos?org=lan-org", "")
	if rec.Code != http.StatusFailedDependency || strings.Contains(rec.Body.String(), "canary") {
		t.Fatalf("remote error echoed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestDiscordWebhookMustBeDiscord(t *testing.T) {
	w := newAuthzWorld(t)
	owner := w.session(w.owner)
	path := "/api/v1/orgs/" + w.orgA.ID + "/discord"
	for i, u := range []string{
		"http://169.254.169.254/latest/meta-data/", "https://127.0.0.1/api/webhooks/1/x", "https://evil.test/api/webhooks/1/x",
		"http://discord.com/api/webhooks/1/x", "https://discord.com.evil.test/api/webhooks/1/x", "https://discord.com/api/v10/users/@me",
	} {
		rec := w.call(owner, "POST", path, `{"name":"bad`+string(rune('a'+i))+`","webhook_url":"`+u+`"}`)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "webhook_url must be") {
			t.Errorf("%s: got %d want 400", u, rec.Code)
		}
	}
	if rec := w.call(owner, "POST", path, `{"name":"bot","mode":"bot","bot_token":"t","channel_id":"../../users/@me"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("bot channel traversal: got %d want 400", rec.Code)
	}
	if rec := w.call(owner, "POST", path, `{"name":"ok","webhook_url":"https://discord.com/api/webhooks/1/abc","notify_on":["test"]}`); rec.Code != http.StatusCreated {
		t.Errorf("valid webhook: got %d want 201: %s", rec.Code, rec.Body.String())
	}
}
