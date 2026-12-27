package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func (w *authzWorld) send(cred, method, path, ctype, body, remote string, hdr map[string]string) *httptest.ResponseRecorder {
	w.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if remote != "" {
		req.RemoteAddr = remote
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	if v, ok := strings.CutPrefix(cred, "session:"); ok {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: v})
	} else if cred != "" {
		req.Header.Set("Authorization", "Bearer "+cred)
	}
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, req)
	return rec
}

func sha256Digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func assertLockedDown(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	csp := rec.Header().Get("Content-Security-Policy")
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "sandbox") {
		t.Fatalf("missing lockdown headers: nosniff=%q csp=%q", rec.Header().Get("X-Content-Type-Options"), csp)
	}
}

func TestAvatarIsServedOnlyAsAllowlistedImage(t *testing.T) {
	w := newAuthzWorld(t)
	html := "<!doctype html><html><body><script>alert(1)</script></body></html>"
	if rec := w.send(w.session(w.victim), "PUT", "/api/v1/me/avatar", "image/png", html, "", nil); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("html avatar upload: %d %s", rec.Code, rec.Body.String())
	}

	legacy := must(w.s.store.Put(w.ctx, "", strings.NewReader(html), int64(len(html))))
	must(w.s.pool.Exec(w.ctx, `UPDATE users SET avatar_digest = $2 WHERE id = $1`, w.victim.ID, legacy.Digest))
	if rec := w.call(w.session(w.viewer), "GET", "/api/v1/users/"+w.victim.ID+"/avatar", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("stored html avatar served: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	png := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	if rec := w.send(w.session(w.victim), "PUT", "/api/v1/me/avatar", "application/octet-stream", png, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("png avatar upload: %d %s", rec.Code, rec.Body.String())
	}
	get := w.call(w.session(w.viewer), "GET", "/api/v1/users/"+w.victim.ID+"/avatar", "")
	if get.Code != http.StatusOK || get.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("png avatar: %d %q", get.Code, get.Header().Get("Content-Type"))
	}
	assertLockedDown(t, get)
}

func TestOCIManifestMediaTypeIsAllowlisted(t *testing.T) {
	w := newAuthzWorld(t)
	owner := w.session(w.victim)
	base := "/v2/" + w.orgB.Slug + "/" + w.pB.Slug + "/app/manifests/"
	body := `{"schemaVersion":2,"x":"<script>alert(document.domain)</script>"}`

	if rec := w.send(owner, "PUT", base+"evil", "text/html", body, "", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("text/html manifest push: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.call(owner, "GET", base+"evil", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("rejected manifest is served: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec := w.call(owner, "POST", "/api/v1/orgs/"+w.orgB.ID+"/projects/"+w.pB.ID+"/oci/app/manifests/evil", body); rec.Code != http.StatusBadRequest {
		t.Fatalf("application/json manifest via api: %d %s", rec.Code, rec.Body.String())
	}

	const oci = "application/vnd.oci.image.manifest.v1+json"
	if rec := w.send(owner, "PUT", base+"good", oci, body, "", nil); rec.Code != http.StatusCreated {
		t.Fatalf("oci manifest push: %d %s", rec.Code, rec.Body.String())
	}
	get := w.call(owner, "GET", base+"good", "")
	if get.Code != http.StatusOK || get.Header().Get("Content-Type") != oci {
		t.Fatalf("oci manifest get: %d %q", get.Code, get.Header().Get("Content-Type"))
	}
	assertLockedDown(t, get)
}

func TestOCIBlobReadsRequireALinkInTheRepository(t *testing.T) {
	w := newAuthzWorld(t)
	owner := w.session(w.victim)
	repo := "/v2/" + w.orgB.Slug + "/" + w.pB.Slug
	must(w.s.registry.EnsureRepository(w.ctx, w.pB.ID, "other"))

	foreign, missing := sha256Digest("alpha"), "sha256:"+strings.Repeat("0", 64)
	otherRepo := "/v2/" + w.orgA.Slug + "/" + w.pA.Slug + "/app/blobs/"
	otherOwner := w.session(w.owner)
	layerA := "alpha-layer"
	digestA := sha256Digest(layerA)
	if rec := w.send(otherOwner, "POST", otherRepo+"uploads/?digest="+digestA, "application/octet-stream", layerA, "", nil); rec.Code != http.StatusCreated {
		t.Fatalf("upload in org A: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.call(otherOwner, "GET", otherRepo+digestA, ""); rec.Code != http.StatusOK || rec.Body.String() != layerA {
		t.Fatalf("read in org A: %d %q", rec.Code, rec.Body.String())
	}
	var missingBody string
	for _, d := range []string{missing, foreign, digestA} {
		head := w.call(owner, "HEAD", repo+"/app/blobs/"+d, "")
		get := w.call(owner, "GET", repo+"/app/blobs/"+d, "")
		if head.Code != http.StatusNotFound || get.Code != http.StatusNotFound {
			t.Fatalf("blob %s: head=%d get=%d %q", d, head.Code, get.Code, get.Body.String())
		}
		if d == missing {
			missingBody = get.Body.String()
		} else if get.Body.String() != missingBody {
			t.Fatalf("foreign and missing blobs differ: %q vs %q", get.Body.String(), missingBody)
		}
	}

	layer := "bravo-layer"
	digest := sha256Digest(layer)
	if rec := w.send(owner, "POST", repo+"/app/blobs/uploads/?digest="+digest, "application/octet-stream", layer, "", nil); rec.Code != http.StatusCreated {
		t.Fatalf("monolithic upload: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.call(owner, "GET", repo+"/app/blobs/"+digest, ""); rec.Code != http.StatusOK || rec.Body.String() != layer {
		t.Fatalf("own blob: %d %q", rec.Code, rec.Body.String())
	}
	if rec := w.call(owner, "HEAD", repo+"/other/blobs/"+digest, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("blob leaked to sibling repo: %d", rec.Code)
	}
}

func TestOCIUploadSessionIsBoundToItsRepository(t *testing.T) {
	w := newAuthzWorld(t)
	owner := w.session(w.victim)
	repo := "/v2/" + w.orgB.Slug + "/" + w.pB.Slug
	start := w.call(owner, "POST", repo+"/app/blobs/uploads/", "")
	uuid := start.Header().Get("Docker-Upload-UUID")
	if start.Code != http.StatusAccepted || uuid == "" {
		t.Fatalf("start upload: %d %s", start.Code, start.Body.String())
	}
	layer := "charlie-layer"
	digest := sha256Digest(layer)
	if rec := w.send(owner, "PATCH", repo+"/other/blobs/uploads/"+uuid, "application/octet-stream", layer, "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("patch through another repo: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.send(owner, "PUT", repo+"/other/blobs/uploads/"+uuid+"?digest="+digest, "application/octet-stream", layer, "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("complete through another repo: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.send(owner, "PUT", repo+"/app/blobs/uploads/"+uuid+"?digest="+digest, "application/octet-stream", layer, "", nil); rec.Code != http.StatusCreated {
		t.Fatalf("complete in own repo: %d %s", rec.Code, rec.Body.String())
	}
}

func TestDevCORSIsOffByDefault(t *testing.T) {
	for _, dev := range []bool{false, true} {
		s := &Server{opts: Options{DevCORS: dev}}
		r := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		r.Header.Set("Origin", "http://localhost:5173")
		rec := httptest.NewRecorder()
		s.withCORS(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, r)
		if got := rec.Header().Get("Access-Control-Allow-Origin") != ""; got != dev {
			t.Fatalf("DevCORS=%v: allow-origin=%q", dev, rec.Header().Get("Access-Control-Allow-Origin"))
		}
	}
}

func TestForwardedProtoAndHostRequireATrustedProxy(t *testing.T) {
	w := newAuthzWorld(t)
	w.s.opts.TrustedProxies = prefixes("10.0.0.0/8")
	hdr := map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-Host": "evil.test"}
	probe := func(remote string) (bool, string) {
		login := w.send("", "POST", "/api/v1/auth/login", "application/json", fmt.Sprintf(`{"login":%q,"password":"correct-horse-battery"}`, w.victim.Username), remote, hdr)
		rot := w.send(w.session(w.victim), "POST", "/api/v1/orgs/"+w.orgB.ID+"/projects/"+w.pB.ID+"/scm/connections/"+w.b["connection"]+"/webhook-secret", "application/json", "", remote, hdr)
		var out struct {
			WebhookURL string `json:"webhook_url"`
		}
		if login.Code != http.StatusOK || json.Unmarshal(rot.Body.Bytes(), &out) != nil {
			t.Fatalf("probe %s: login=%d rotate=%d %s", remote, login.Code, rot.Code, rot.Body.String())
		}
		return strings.Contains(login.Header().Get("Set-Cookie"), "Secure"), out.WebhookURL
	}
	if secure, url := probe("192.0.2.1:1234"); secure || strings.Contains(url, "evil.test") {
		t.Fatalf("untrusted peer honored: secure=%v webhook_url=%q", secure, url)
	}
	if secure, url := probe("10.0.0.2:1234"); !secure || !strings.HasPrefix(url, "https://evil.test/") {
		t.Fatalf("trusted proxy ignored: secure=%v webhook_url=%q", secure, url)
	}
}
