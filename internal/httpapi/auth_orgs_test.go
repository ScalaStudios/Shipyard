package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/settings"
)

func (w *authzWorld) login(ip, login, password string) *httptest.ResponseRecorder {
	w.t.Helper()
	req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(fmt.Sprintf(`{"login":%q,"password":%q}`, login, password)))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = ip + ":1"
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, req)
	return rec
}

func TestPasswordLoginIsThrottledPerAccountAndIP(t *testing.T) {
	w := newAuthzWorld(t)
	for _, login := range []string{w.victim.Username, "ghost" + w.id} {
		for i := 0; i < 10; i++ {
			if rec := w.login(fmt.Sprintf("198.51.100.%d", i), login, "wrong"); rec.Code != http.StatusUnauthorized {
				t.Fatalf("%s attempt %d: %d", login, i, rec.Code)
			}
		}
		rec := w.login("198.51.100.200", login, "correct-horse-battery")
		retry, _ := strconv.Atoi(rec.Header().Get("Retry-After"))
		if rec.Code != http.StatusTooManyRequests || retry <= 0 {
			t.Fatalf("%s after 10 failures from 10 addresses: %d retry-after %q", login, rec.Code, rec.Header().Get("Retry-After"))
		}
		if strings.Contains(rec.Body.String(), w.victim.ID) {
			t.Fatal("throttled response leaks the account")
		}
	}

	basic := httptest.NewRequest("GET", "/api/v1/me", nil)
	basic.RemoteAddr = "198.51.100.201:1"
	basic.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(w.victim.Username+":correct-horse-battery")))
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, basic)
	if rec.Code == http.StatusOK {
		t.Fatal("basic auth bypassed the per-account login throttle")
	}

	for i := 0; i < 20; i++ {
		w.login("203.0.113.7", fmt.Sprintf("spray%d-%s", i, w.id), "wrong")
	}
	if rec := w.login("203.0.113.7", w.dev.Username, "correct-horse-battery"); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("20 failures from one address were not throttled: %d", rec.Code)
	}
	if rec := w.login("203.0.113.8", w.dev.Username, "correct-horse-battery"); rec.Code != http.StatusOK {
		t.Fatalf("login from another address: %d %s", rec.Code, rec.Body.String())
	}
	var method string
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT metadata->>'method' FROM audit_events WHERE action = 'user.login' AND actor_user_id = $1 ORDER BY occurred_at DESC LIMIT 1`, w.dev.ID).Scan(&method))
	if method != "password" {
		t.Fatalf("password login audited with method %q", method)
	}
}

func TestEmailShapedUsernameCannotHijackEmailLookups(t *testing.T) {
	w := newAuthzWorld(t)
	target := "newhire" + w.id + "@corp.test"
	w.noErr(w.s.settings.Set(w.ctx, settings.KeyAllowRegister, "true", false, ""))
	reg := w.call("", "POST", "/api/v1/auth/register", fmt.Sprintf(`{"username":%q,"email":"mallory%s@evil.test","password":"correct-horse-battery"}`, target, w.id))
	if reg.Code != http.StatusBadRequest {
		t.Fatalf("registering username %q: %d %s", target, reg.Code, reg.Body.String())
	}
	if _, err := w.s.pool.Exec(w.ctx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $2, 'x')`, target, "direct"+w.id+"@evil.test"); err == nil {
		t.Fatal("database accepted a username containing @")
	}
	newhire := must(w.s.identity.CreateUser(w.ctx, "newhire"+w.id, target, "", "correct-horse-battery"))
	must(w.s.identity.CreateUser(w.ctx, "mallory"+w.id, "mallorymail"+w.id, "", "mallory-password-1"))

	add := w.call(w.session(w.owner), "POST", "/api/v1/orgs/"+w.orgA.ID+"/members", fmt.Sprintf(`{"login":%q,"role":"viewer"}`, target))
	var added struct {
		UserID string `json:"user_id"`
	}
	_ = json.Unmarshal(add.Body.Bytes(), &added)
	if add.Code != http.StatusCreated || added.UserID != newhire.ID {
		t.Fatalf("add by email resolved to %q (newhire %s): %d", added.UserID, newhire.ID, add.Code)
	}
	if rec := w.login("198.51.100.1", "mallorymail"+w.id, "mallory-password-1"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a login without @ matched an email: %d", rec.Code)
	}
	if rec := w.call(w.session(w.owner), "POST", "/api/v1/orgs/"+w.orgA.ID+"/members", fmt.Sprintf(`{"login":"mallorymail%s","role":"viewer"}`, w.id)); rec.Code != http.StatusNotFound {
		t.Fatalf("add-member without @ matched an email: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAddMemberIsScopedAndNotifiesTheMember(t *testing.T) {
	w := newAuthzWorld(t)
	var foreign string
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT username FROM users WHERE id = $1`, w.a["account"]).Scan(&foreign))
	if rec := w.call(w.session(w.victim), "POST", "/api/v1/orgs/"+w.orgB.ID+"/members", fmt.Sprintf(`{"login":%q,"role":"admin"}`, foreign)); rec.Code != http.StatusNotFound {
		t.Fatalf("org B bound org A's service account: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.call(w.session(w.victim), "POST", "/api/v1/orgs/"+w.orgB.ID+"/members", fmt.Sprintf(`{"login":%q,"role":"viewer"}`, w.extra.Email)); rec.Code != http.StatusCreated {
		t.Fatalf("add member: %d %s", rec.Code, rec.Body.String())
	}
	var notified int
	w.noErr(w.s.pool.QueryRow(w.ctx, `SELECT count(*) FROM notifications WHERE user_id = $1 AND organization_id = $2 AND kind = 'org.member_added'`, w.extra.ID, w.orgB.ID).Scan(&notified))
	if notified != 1 {
		t.Fatalf("added member got %d notifications", notified)
	}
}
