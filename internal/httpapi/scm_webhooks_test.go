package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/scm"
)

func TestGitHubAppWebhookRoutesByRepository(t *testing.T) {
	ctx := context.Background()
	s, id := newDBTestServer(t)
	s.scm.SetInstallationTokenFunc(func(context.Context, string) (string, error) { return "ghs_test", nil })
	h := s.Handler()

	user, err := s.identity.CreateUser(ctx, "u"+id, id+"@example.test", "", "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	org, err := s.orgs.CreateOrganization(ctx, user.ID, "org"+id, "Org", "")
	if err != nil {
		t.Fatal(err)
	}
	var target scm.Connection
	for _, name := range []string{"one", "two"} {
		project, err := s.orgs.CreateProject(ctx, user.ID, org.ID, name, name, "")
		if err != nil {
			t.Fatal(err)
		}
		conn, err := s.scm.Create(ctx, scm.CreateInput{
			OrganizationID: org.ID, ProjectID: project.ID, Provider: "github", Name: name,
			RepoOwner: "acme" + id, RepoName: name, InstallationID: "42", WebhookSecret: "per-connection-" + name, ActorID: user.ID,
		})
		if err != nil {
			t.Fatal(err)
		}
		target = conn
	}
	appSecret := "app-secret-" + id
	if err := s.settings.Set(ctx, keyGitHubAppWebhookSecret, appSecret, true, user.ID); err != nil {
		t.Fatal(err)
	}

	body := `{"ref":"refs/heads/main","after":"` + strings.Repeat("a", 40) + `","repository":{"name":"two","owner":{"login":"acme` + id + `"}},"installation":{"id":42}}`
	send := func(secret string) int {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(body))
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", strings.NewReader(body))
		req.Header.Set("X-GitHub-Event", "push")
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := send("wrong"); code != http.StatusUnauthorized {
		t.Fatalf("wrong secret: got %d", code)
	}
	if code := send(appSecret); code != http.StatusAccepted {
		t.Fatalf("app secret: got %d", code)
	}
	deliveries, err := s.scm.ListDeliveries(ctx, target.ProjectID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(deliveries) != 1 || deliveries[0].ConnectionID != target.ID {
		t.Fatalf("delivery not routed to repo connection: %+v", deliveries)
	}
}
