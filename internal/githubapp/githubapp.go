package githubapp

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/egress"
)

var client = egress.Forge.Client(20 * time.Second)

type Config struct {
	AppID         string
	Slug          string
	PrivateKeyPEM string
	APIBaseURL    string
	ClientID      string
	ClientSecret  string
}

type Installation struct {
	ID        int64  `json:"id"`
	Account   string `json:"account"`
	AvatarURL string `json:"avatar_url"`
}

func (c Config) apiBase() string {
	base := strings.TrimRight(strings.TrimSpace(c.APIBaseURL), "/")
	if base == "" {
		return "https://api.github.com"
	}
	return base
}

func (c Config) webBase() string {
	base := c.apiBase()
	if base == "https://api.github.com" {
		return "https://github.com"
	}
	return strings.TrimSuffix(base, "/api/v3")
}

func (c Config) Ready() bool {
	return strings.TrimSpace(c.AppID) != "" && strings.TrimSpace(c.PrivateKeyPEM) != ""
}

func (c Config) OAuthReady() bool {
	return c.Ready() && strings.TrimSpace(c.ClientID) != "" && strings.TrimSpace(c.ClientSecret) != ""
}

func parsePrivateKey(pemData string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(pemData)))
	if block == nil {
		return nil, fmt.Errorf("private key is not valid PEM")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("private key is not RSA")
	}
	return key, nil
}

func AppJWT(cfg Config, now time.Time) (string, error) {
	if !cfg.Ready() {
		return "", fmt.Errorf("github app is not configured")
	}
	key, err := parsePrivateKey(cfg.PrivateKeyPEM)
	if err != nil {
		return "", err
	}
	header := map[string]string{"alg": "RS256", "typ": "JWT"}
	claims := map[string]any{
		"iat": now.Add(-30 * time.Second).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
		"iss": strings.TrimSpace(cfg.AppID),
	}
	segments := make([]string, 0, 3)
	for _, part := range []any{header, claims} {
		raw, err := json.Marshal(part)
		if err != nil {
			return "", err
		}
		segments = append(segments, base64.RawURLEncoding.EncodeToString(raw))
	}
	signing := strings.Join(segments, ".")
	digest := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func InstallationToken(ctx context.Context, cfg Config, installationID string) (string, time.Time, error) {
	return mintInstallationToken(ctx, cfg, installationID, nil)
}

func ReadOnlyRepoToken(ctx context.Context, cfg Config, installationID, repo string) (string, time.Time, error) {
	body, _ := json.Marshal(map[string]any{
		"repositories": []string{repo},
		"permissions":  map[string]string{"contents": "read"},
	})
	return mintInstallationToken(ctx, cfg, installationID, body)
}

func mintInstallationToken(ctx context.Context, cfg Config, installationID string, body []byte) (string, time.Time, error) {
	token, err := AppJWT(cfg, time.Now().UTC())
	if err != nil {
		return "", time.Time{}, err
	}
	endpoint := fmt.Sprintf("%s/app/installations/%s/access_tokens", cfg.apiBase(), strings.TrimSpace(installationID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	respBody, err := egress.Do(client, req, "github app token")
	if err != nil {
		return "", time.Time{}, err
	}
	var payload struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(respBody, &payload); err != nil {
		return "", time.Time{}, err
	}
	if payload.Token == "" {
		return "", time.Time{}, fmt.Errorf("github app returned an empty installation token")
	}
	return payload.Token, payload.ExpiresAt, nil
}

func ListInstallations(ctx context.Context, cfg Config) ([]Installation, error) {
	token, err := AppJWT(cfg, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.apiBase()+"/app/installations?per_page=100", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	body, err := egress.Do(client, req, "github app installations")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		ID      int64 `json:"id"`
		Account struct {
			Login     string `json:"login"`
			AvatarURL string `json:"avatar_url"`
		} `json:"account"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	out := make([]Installation, 0, len(raw))
	for _, item := range raw {
		out = append(out, Installation{ID: item.ID, Account: item.Account.Login, AvatarURL: item.Account.AvatarURL})
	}
	return out, nil
}

func InstallURL(cfg Config, state string) string {
	slug := strings.TrimSpace(cfg.Slug)
	if slug == "" {
		return ""
	}
	target := cfg.webBase() + "/apps/" + slug + "/installations/new"
	if state != "" {
		target += "?state=" + url.QueryEscape(state)
	}
	return target
}

var ErrOAuthNotConfigured = errors.New("github app user authorization is not configured: set the app's client ID and client secret in settings and enable \"Request user authorization (OAuth) during installation\" on the GitHub App")

type Rejection string

func (r Rejection) Error() string { return "github installation claim rejected: " + string(r) }

const (
	RejectCodeInvalid       Rejection = "authorization_code_invalid"
	RejectNotAccessible     Rejection = "installation_not_accessible"
	RejectNotFound          Rejection = "installation_not_found"
	RejectAccountMismatch   Rejection = "account_mismatch"
	RejectNotOrgAdmin       Rejection = "not_org_admin"
	RejectUnsupportedTarget Rejection = "unsupported_account_type"
)

type Installer struct {
	UserLogin   string
	Account     string
	AccountType string
}

func VerifyInstaller(ctx context.Context, cfg Config, code string, installationID int64) (Installer, error) {
	if !cfg.OAuthReady() {
		return Installer{}, ErrOAuthNotConfigured
	}
	token, err := exchangeCode(ctx, cfg, code)
	if err != nil {
		return Installer{}, err
	}
	userAuth := "Bearer " + token
	var user struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	if _, err := getJSON(ctx, cfg.apiBase()+"/user", userAuth, &user); err != nil {
		return Installer{}, err
	}
	accessible, err := userCanAccessInstallation(ctx, cfg, userAuth, installationID)
	if err != nil {
		return Installer{}, err
	}
	if !accessible {
		return Installer{}, RejectNotAccessible
	}
	jwt, err := AppJWT(cfg, time.Now().UTC())
	if err != nil {
		return Installer{}, err
	}
	var inst struct {
		Account struct {
			ID    int64  `json:"id"`
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"account"`
	}
	status, err := getJSON(ctx, fmt.Sprintf("%s/app/installations/%d", cfg.apiBase(), installationID), "Bearer "+jwt, &inst)
	if status == http.StatusNotFound {
		return Installer{}, RejectNotFound
	}
	if err != nil {
		return Installer{}, err
	}
	out := Installer{UserLogin: user.Login, Account: inst.Account.Login, AccountType: inst.Account.Type}
	switch inst.Account.Type {
	case "User":
		if user.ID == 0 || inst.Account.ID != user.ID {
			return out, RejectAccountMismatch
		}
	case "Organization":
		var membership struct {
			State string `json:"state"`
			Role  string `json:"role"`
		}
		status, err := getJSON(ctx, cfg.apiBase()+"/user/memberships/orgs/"+url.PathEscape(inst.Account.Login), userAuth, &membership)
		if status == http.StatusNotFound {
			return out, RejectNotOrgAdmin
		}
		if status == http.StatusForbidden {
			return out, fmt.Errorf("github refused the organization membership check: grant the GitHub App the \"Members\" organization permission (read-only)")
		}
		if err != nil {
			return out, err
		}
		if membership.State != "active" || membership.Role != "admin" {
			return out, RejectNotOrgAdmin
		}
	default:
		return out, RejectUnsupportedTarget
	}
	return out, nil
}

func exchangeCode(ctx context.Context, cfg Config, code string) (string, error) {
	form := url.Values{
		"client_id":     {strings.TrimSpace(cfg.ClientID)},
		"client_secret": {strings.TrimSpace(cfg.ClientSecret)},
		"code":          {code},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.webBase()+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	var payload struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if _, err := do(req, &payload); err != nil {
		return "", err
	}
	switch {
	case payload.Error == "incorrect_client_credentials":
		return "", fmt.Errorf("github rejected the app's client ID or client secret")
	case payload.Error != "" || payload.AccessToken == "":
		return "", RejectCodeInvalid
	}
	return payload.AccessToken, nil
}

func userCanAccessInstallation(ctx context.Context, cfg Config, userAuth string, installationID int64) (bool, error) {
	for page := 1; page <= 100; page++ {
		var res struct {
			Installations []struct {
				ID int64 `json:"id"`
			} `json:"installations"`
		}
		if _, err := getJSON(ctx, fmt.Sprintf("%s/user/installations?per_page=100&page=%d", cfg.apiBase(), page), userAuth, &res); err != nil {
			return false, err
		}
		for _, inst := range res.Installations {
			if inst.ID == installationID {
				return true, nil
			}
		}
		if len(res.Installations) < 100 {
			return false, nil
		}
	}
	return false, nil
}

func getJSON(ctx context.Context, endpoint, authorization string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", authorization)
	req.Header.Set("Accept", "application/vnd.github+json")
	return do(req, out)
}

func do(req *http.Request, out any) (int, error) {
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("github %s %s: %s", req.Method, req.URL.Path, resp.Status)
	}
	return resp.StatusCode, json.Unmarshal(body, out)
}
