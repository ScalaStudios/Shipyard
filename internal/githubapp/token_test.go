package githubapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/egress"
)

func TestReadOnlyRepoTokenRequestsNarrowScope(t *testing.T) {
	egress.SetAllowlistSource(func(context.Context) string { return "127.0.0.1" })
	keyPEM, _ := testKeyPEM(t, false)
	var got struct {
		Repositories []string          `json:"repositories"`
		Permissions  map[string]string `json:"permissions"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/app/installations/42/access_tokens" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"token":"ghs_scoped","expires_at":"2030-01-01T00:00:00Z"}`))
	}))
	defer srv.Close()

	token, _, err := ReadOnlyRepoToken(context.Background(), Config{AppID: "1", PrivateKeyPEM: keyPEM, APIBaseURL: srv.URL}, "42", "Scala-Portal")
	if err != nil {
		t.Fatal(err)
	}
	if token != "ghs_scoped" || len(got.Repositories) != 1 || got.Repositories[0] != "Scala-Portal" ||
		len(got.Permissions) != 1 || got.Permissions["contents"] != "read" {
		t.Fatalf("token %q request %+v", token, got)
	}
}
