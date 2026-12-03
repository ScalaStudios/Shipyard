package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/access"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/audit"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/auth"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/rbac"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/runners"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/secrets"
)

const sessionCookie = "shipyard_session"

type ctxKey int

const (
	userKey     ctxKey = 1
	runnerKey   ctxKey = 2
	scopesKey   ctxKey = 3
	clientIPKey ctxKey = 5
)

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, tok, err := s.authenticate(r)
		if errors.Is(err, errTooManyAttempts) {
			writeError(w, http.StatusTooManyRequests, "too many failed token attempts, retry later")
			return
		}
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if tok != nil && tok.Legacy() && len(tok.Scopes) > 0 {
			writeError(w, http.StatusForbidden, "this token is scoped to the package registry")
			return
		}
		if tok != nil && !tok.Legacy() {
			perm, mapped := routePermissions[r.Pattern]
			if !mapped {
				writeError(w, http.StatusForbidden, "personal access tokens cannot use this endpoint")
				return
			}
			if !tok.Allows(perm) {
				writeError(w, http.StatusForbidden, "token is missing the "+string(perm)+" permission")
				return
			}
			if orgID := r.PathValue("orgID"); orgID != "" && !s.tokenAllowsOrgRef(r.Context(), tok, orgID) {
				writeError(w, http.StatusNotFound, "not found")
				return
			}
			if orgWideProjectData[r.Pattern] && !tok.AllProjects {
				writeError(w, http.StatusForbidden, "token is limited to specific projects; use the per-project endpoint")
				return
			}
		}
		next(w, r.WithContext(withPrincipal(r.Context(), user, tok)))
	}
}

func (s *Server) requireRegistryAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, tok, err := s.authenticate(r)
		if err != nil {
			base := s.apiBaseURL(r)
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+base+`/auth/token",service="shipyard"`)
			w.Header().Add("WWW-Authenticate", `Basic realm="shipyard-registry"`)
			writeOCIError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
			return
		}
		next(w, r.WithContext(withPrincipal(r.Context(), user, tok)))
	}
}

func (s *Server) requireRunner(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r)
		runner, err := s.runners.RunnerFromToken(r.Context(), token)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), runnerKey, runner)))
	}
}

func (s *Server) recordAudit(r *http.Request, action, resourceType, resourceID, orgID string, meta map[string]any) {
	user := currentUser(r)
	ev := audit.Event{ActorUserID: &user.ID, Action: action, ResourceType: resourceType, ResourceID: resourceID, IP: clientIP(r), UserAgent: r.UserAgent(), Metadata: meta}
	if orgID != "" {
		ev.OrganizationID = &orgID
	}
	_ = s.audit.Record(r.Context(), ev)
}

func currentUser(r *http.Request) identity.User {
	u, _ := r.Context().Value(userKey).(identity.User)
	return u
}

func currentScopes(r *http.Request) []string {
	return tokenScopes(currentToken(r))
}

func registryScopeOK(r *http.Request, perm rbac.Permission) bool {
	required := identity.ScopeRegistryRead
	if perm != rbac.PermProjectRead {
		required = identity.ScopeRegistryWrite
	}
	return identity.ScopeAllows(currentScopes(r), required)
}

func currentRunner(r *http.Request) runners.Runner {
	runner, _ := r.Context().Value(runnerKey).(runners.Runner)
	return runner
}

func (s *Server) authenticate(r *http.Request) (identity.User, *identity.APIToken, error) {
	ip := clientIP(r)
	candidate := bearerToken(r)
	login, pass, hasBasic := basicAuth(r)
	if candidate == "" && hasBasic {
		candidate = pass
	}
	if candidate != "" {
		if s.tokenFailures.blocked(ip) {
			return identity.User{}, nil, errTooManyAttempts
		}
		if user, tok, err := s.identity.ResolveAPIToken(r.Context(), candidate, ip); err == nil {
			if !tok.Legacy() && !tok.Allows(access.InstanceAdmin) {
				user.IsAdmin = false
			}
			return user, &tok, nil
		}
		if hasBasic && login != "" && pass != "" && !s.loginFailures.blocked(loginKey(login)) {
			if u, err := s.identity.Authenticate(r.Context(), login, pass); err == nil {
				return u, nil, nil
			}
			s.loginFailures.fail(loginKey(login))
		}
		s.tokenFailures.fail(ip)
		if hasBasic || bearerToken(r) != "" {
			if c, err := r.Cookie(sessionCookie); err != nil || c.Value == "" {
				return identity.User{}, nil, identity.ErrUnauthorized
			}
		}
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return identity.User{}, nil, identity.ErrUnauthorized
	}
	u, err := s.identity.UserFromSession(r.Context(), c.Value)
	return u, nil, err
}

func loginKey(login string) string {
	return strings.ToLower(strings.TrimSpace(login))
}

func bearerToken(r *http.Request) string {
	authz := r.Header.Get("Authorization")
	if strings.HasPrefix(strings.ToLower(authz), "bearer ") {
		return strings.TrimSpace(authz[7:])
	}
	return ""
}

func basicAuth(r *http.Request) (username, password string, ok bool) {
	authz := r.Header.Get("Authorization")
	if !strings.HasPrefix(strings.ToLower(authz), "basic ") {
		return "", "", false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(authz[6:]))
	if err != nil {
		return "", "", false
	}
	parts := strings.SplitN(string(raw), ":", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func (s *Server) requestIsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return true
	}
	return strings.HasPrefix(s.publicURL(r.Context()), "https://")
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   s.requestIsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if s.opts.DevCORS && (origin == "http://127.0.0.1:5173" || origin == "http://localhost:5173") {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; sandbox")
		next.ServeHTTP(w, r)
	})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(dst)
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) && typeErr.Field != "" {
		return fmt.Errorf("field %s: expected %s, got %s", typeErr.Field, jsonTypeName(typeErr.Type), typeErr.Value)
	}
	if errors.Is(err, io.EOF) {
		return errors.New("request body is empty")
	}
	if err != nil {
		return errors.New(strings.TrimPrefix(err.Error(), "json: "))
	}
	return nil
}

func jsonTypeName(t reflect.Type) string {
	switch t.Kind() {
	case reflect.Struct, reflect.Map:
		return "object"
	case reflect.Slice, reflect.Array:
		return "array"
	case reflect.Bool:
		return "boolean"
	case reflect.String:
		return "string"
	default:
		return "number"
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": message})
}

func mapIdentityError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthorized")
	case errors.Is(err, identity.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, identity.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, identity.ErrConflict):
		writeError(w, http.StatusConflict, "conflict")
	case errors.Is(err, identity.ErrInvalidInput), errors.Is(err, auth.ErrInvalidPassword):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, secrets.ErrNotConfigured):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	default:
		if strings.Contains(err.Error(), "parse pipeline yaml") || strings.Contains(err.Error(), "pipeline must") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}
