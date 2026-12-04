package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/database"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/oidc"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/settings"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/storage"
)

func fakeIdP(t *testing.T, s *Server, claims *string) {
	t.Helper()
	idp := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/login/oauth/access_token") {
			idToken := "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString([]byte(*claims)) + ".sig"
			_, _ = fmt.Fprintf(rw, `{"access_token":"at","id_token":%q}`, idToken)
			return
		}
		_, _ = rw.Write([]byte(`{}`))
	}))
	t.Cleanup(idp.Close)
	s.oidc.SetProviders([]oidc.ProviderConfig{{Name: "forge", Kind: oidc.KindGitea, Issuer: idp.URL, ClientID: "c", ClientSecret: "s", RedirectURL: "http://shipyard.test/cb"}})
}

func oidcCallback(t *testing.T, s *Server, state, cookie string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/v1/auth/oidc/forge/callback?code=x&state="+url.QueryEscape(state), nil)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			return rec, c.Value
		}
	}
	return rec, ""
}

func oidcLogin(t *testing.T, s *Server) (*httptest.ResponseRecorder, string) {
	t.Helper()
	_, state, err := s.oidc.AuthURL("forge")
	if err != nil {
		t.Fatal(err)
	}
	return oidcCallback(t, s, state, "")
}

func TestOIDCLoginNeverLinksExistingAccountByEmail(t *testing.T) {
	w := newAuthzWorld(t)
	var claims string
	fakeIdP(t, w.s, &claims)
	for _, verified := range []string{`false`, `true`} {
		claims = fmt.Sprintf(`{"sub":"attacker-%s-%s","email":%q,"email_verified":%s,"preferred_username":"mallory"}`, verified, w.id, w.root.Email, verified)
		rec, cookie := oidcLogin(t, w.s)
		if cookie != "" || rec.Code == http.StatusFound {
			u, _ := w.s.identity.UserFromSession(w.ctx, cookie)
			t.Fatalf("email_verified=%s: login succeeded as %s (root %s): %d", verified, u.ID, w.root.ID, rec.Code)
		}
	}
	var linked int
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FROM user_identities WHERE user_id = $1`, w.root.ID).Scan(&linked))
	if linked != 0 {
		t.Fatalf("root gained %d linked identities", linked)
	}
}

func TestOIDCLoginLinksBySubjectAndIsAudited(t *testing.T) {
	w := newAuthzWorld(t)
	var claims string
	fakeIdP(t, w.s, &claims)
	sub := "sso-" + w.id
	claims = fmt.Sprintf(`{"sub":%q,"email":"sso-%s@example.test","email_verified":true,"preferred_username":"sso%s"}`, sub, w.id, w.id)
	rec, cookie := oidcLogin(t, w.s)
	if cookie == "" {
		t.Fatalf("first sso login: %d %s", rec.Code, rec.Body.String())
	}
	first := must(w.s.identity.UserFromSession(w.ctx, cookie))
	if first.IsAdmin {
		t.Fatal("sso user is an instance admin")
	}
	claims = fmt.Sprintf(`{"sub":%q,"email":"changed-%s@example.test","email_verified":false,"preferred_username":"sso"}`, sub, w.id)
	_, cookie = oidcLogin(t, w.s)
	if cookie == "" || must(w.s.identity.UserFromSession(w.ctx, cookie)).ID != first.ID {
		t.Fatal("second login by the same subject did not resolve to the same user")
	}
	var logins, registered int
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FILTER (WHERE action = 'user.login' AND metadata->>'method' = 'oidc' AND metadata->>'provider' = 'forge'), count(*) FILTER (WHERE action = 'user.registered') FROM audit_events WHERE actor_user_id = $1`, first.ID).Scan(&logins, &registered))
	if logins != 2 || registered != 1 {
		t.Fatalf("audit: %d oidc logins, %d registrations; want 2 and 1", logins, registered)
	}
}

func TestOIDCLinkRequiresTheStartingSession(t *testing.T) {
	w := newAuthzWorld(t)
	var claims string
	fakeIdP(t, w.s, &claims)
	claims = fmt.Sprintf(`{"sub":"link-%s","email":"other-%s@example.test","email_verified":false}`, w.id, w.id)
	start := func(cred string) string {
		rec := w.call(cred, "POST", "/api/v1/me/identities/forge", "")
		var out struct {
			AuthorizeURL string `json:"authorize_url"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("link start: %d %s", rec.Code, rec.Body.String())
		}
		u := must(url.Parse(out.AuthorizeURL))
		return u.Query().Get("state")
	}
	if rec := w.call(w.token(w.dev, allPermissions(), []string{w.orgA.ID}, nil, nil), "POST", "/api/v1/me/identities/forge", ""); rec.Code == http.StatusOK {
		t.Fatal("a personal access token started an identity link")
	}
	legacy, _, _, err := w.s.identity.CreateAPIToken(w.ctx, w.dev.ID, "legacy", nil, nil)
	w.noErr(err)
	if rec := w.call(legacy, "POST", "/api/v1/me/identities/forge", ""); rec.Code == http.StatusOK {
		t.Fatal("a token without a browser session started an identity link")
	}

	devSession := w.session(w.dev)
	state := start(devSession)
	victimSession := strings.TrimPrefix(w.session(w.victim), "session:")
	if rec, _ := oidcCallback(t, w.s, state, victimSession); rec.Code != http.StatusForbidden {
		t.Fatalf("link finished in another user's session: %d %s", rec.Code, rec.Body.String())
	}
	state = start(devSession)
	if rec, _ := oidcCallback(t, w.s, state, strings.TrimPrefix(w.session(w.dev), "session:")); rec.Code != http.StatusForbidden {
		t.Fatalf("link finished in a different session of the same user: %d %s", rec.Code, rec.Body.String())
	}
	state = start(devSession)
	if rec, _ := oidcCallback(t, w.s, state, strings.TrimPrefix(devSession, "session:")); rec.Code != http.StatusFound {
		t.Fatalf("link in the starting session: %d %s", rec.Code, rec.Body.String())
	}
	if w.auditCount("identity.linked", w.dev.ID) != 1 {
		t.Fatal("identity link was not audited")
	}
	_, cookie := oidcLogin(t, w.s)
	if cookie == "" || must(w.s.identity.UserFromSession(w.ctx, cookie)).ID != w.dev.ID {
		t.Fatal("login by the linked subject did not resolve to the linking user")
	}
}

func TestOIDCLegacyIdentityIsBoundToIssuerOnLogin(t *testing.T) {
	w := newAuthzWorld(t)
	var claims string
	fakeIdP(t, w.s, &claims)
	sub := "legacy-" + w.id
	must(w.s.pool.Exec(w.ctx, `INSERT INTO user_identities (user_id, provider, subject) VALUES ($1, 'forge', $2)`, w.maint.ID, sub))
	claims = fmt.Sprintf(`{"sub":%q,"email":"x-%s@example.test","email_verified":false}`, sub, w.id)
	_, cookie := oidcLogin(t, w.s)
	if cookie == "" || must(w.s.identity.UserFromSession(w.ctx, cookie)).ID != w.maint.ID {
		t.Fatal("pre-upgrade identity no longer signs in")
	}
	var issuer string
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT issuer FROM user_identities WHERE subject = $1`, sub).Scan(&issuer))
	if issuer != w.s.oidc.Issuer("forge") {
		t.Fatalf("legacy identity issuer %q, want %q", issuer, w.s.oidc.Issuer("forge"))
	}
}

func TestOIDCFirstUserIsNotInstanceAdmin(t *testing.T) {
	dsn := os.Getenv("SHIPYARD_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SHIPYARD_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	name := "shipyard_empty_" + hex.EncodeToString(suffix)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)") })
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := database.Migrate(ctx, pool, "../../migrations"); err != nil {
		t.Fatal(err)
	}
	store, err := storage.NewFilesystemStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(pool, store, Options{})
	if err := s.settings.Set(ctx, settings.KeyEgressAllow, "127.0.0.1", false, ""); err != nil {
		t.Fatal(err)
	}
	claims := `{"sub":"first","email":"first@example.test","email_verified":true,"preferred_username":"first"}`
	fakeIdP(t, s, &claims)
	rec, cookie := oidcLogin(t, s)
	if cookie == "" {
		t.Fatalf("sso login: %d %s", rec.Code, rec.Body.String())
	}
	if u := must(s.identity.UserFromSession(ctx, cookie)); u.IsAdmin {
		t.Fatal("the first user, created by SSO, became an instance admin")
	}
}

func TestListMyIdentitiesIsPersonalAndSessionOnly(t *testing.T) {
	w := newAuthzWorld(t)
	w.noErr(w.s.identity.LinkIdentity(w.ctx, w.dev.ID, "forge", "https://idp.test", "dev-"+w.id))
	w.noErr(w.s.identity.LinkIdentity(w.ctx, w.victim.ID, "victim-idp", "https://idp.test", "victim-"+w.id))
	if rec := w.call("", "GET", "/api/v1/me/identities", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	if rec := w.call(w.token(w.dev, allPermissions(), []string{w.orgA.ID}, nil, nil), "GET", "/api/v1/me/identities", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("fine-grained token: %d %s", rec.Code, rec.Body.String())
	}
	rec := w.call(w.session(w.dev), "GET", "/api/v1/me/identities", "")
	var out struct {
		Identities []map[string]any `json:"identities"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	if len(out.Identities) != 1 || out.Identities[0]["provider"] != "forge" {
		t.Fatalf("identities: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "dev-"+w.id) || strings.Contains(rec.Body.String(), "victim") {
		t.Fatalf("leaked subject or another user's identity: %s", rec.Body.String())
	}
}
