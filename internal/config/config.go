package config

import (
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/oidc"
)

type Config struct {
	HTTPAddr             string
	DatabaseURL          string
	MigrationsDir        string
	RunnerBinaryDir      string
	StorageBackend       string
	StorageFilesystemDir string
	S3Endpoint           string
	S3Region             string
	S3Bucket             string
	S3AccessKey          string
	S3SecretKey          string
	S3ForcePathStyle     bool
	LogLevel             string
	ShutdownTimeout      time.Duration
	AllowRegister        bool
	SessionTTL           time.Duration
	NodeID               string
	SecretsKey           string
	PublicURL            string
	APIURL               string
	OIDCIssuer           string
	OIDCClientID         string
	OIDCClientSecret     string
	OIDCRedirectURL      string
	OIDCProviderName     string
	OIDCProviders        []oidc.ProviderConfig
	ForgeOAuthProviders  []oidc.ProviderConfig
	TrustedProxies       []netip.Prefix
	ClientIPHeader       string
	DevCORS              bool
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:             envOr("SHIPYARD_HTTP_ADDR", ":8080"),
		DatabaseURL:          os.Getenv("SHIPYARD_DATABASE_URL"),
		MigrationsDir:        envOr("SHIPYARD_MIGRATIONS_DIR", "migrations"),
		RunnerBinaryDir:      envOr("SHIPYARD_RUNNER_BINARY_DIR", "runners"),
		StorageBackend:       strings.ToLower(envOr("SHIPYARD_STORAGE_BACKEND", "filesystem")),
		StorageFilesystemDir: envOr("SHIPYARD_STORAGE_DIR", "data/blobs"),
		S3Endpoint:           os.Getenv("SHIPYARD_S3_ENDPOINT"),
		S3Region:             envOr("SHIPYARD_S3_REGION", "us-east-1"),
		S3Bucket:             os.Getenv("SHIPYARD_S3_BUCKET"),
		S3AccessKey:          os.Getenv("SHIPYARD_S3_ACCESS_KEY"),
		S3SecretKey:          os.Getenv("SHIPYARD_S3_SECRET_KEY"),
		S3ForcePathStyle:     envBool("SHIPYARD_S3_FORCE_PATH_STYLE", true),
		LogLevel:             envOr("SHIPYARD_LOG_LEVEL", "info"),
		ShutdownTimeout:      envDuration("SHIPYARD_SHUTDOWN_TIMEOUT", 15*time.Second),
		AllowRegister:        envBool("SHIPYARD_ALLOW_REGISTER", false),
		SessionTTL:           envDuration("SHIPYARD_SESSION_TTL", 7*24*time.Hour),
		NodeID:               envOr("SHIPYARD_NODE_ID", ""),
		SecretsKey:           os.Getenv("SHIPYARD_SECRETS_KEY"),
		PublicURL:            envOr("SHIPYARD_PUBLIC_URL", "http://127.0.0.1:5173"),
		APIURL:               envOr("SHIPYARD_API_URL", "http://127.0.0.1:8080"),
		OIDCIssuer:           os.Getenv("SHIPYARD_OIDC_ISSUER"),
		OIDCClientID:         os.Getenv("SHIPYARD_OIDC_CLIENT_ID"),
		OIDCClientSecret:     os.Getenv("SHIPYARD_OIDC_CLIENT_SECRET"),
		OIDCRedirectURL:      envOr("SHIPYARD_OIDC_REDIRECT_URL", "http://127.0.0.1:8080/api/v1/auth/oidc/primary/callback"),
		OIDCProviderName:     envOr("SHIPYARD_OIDC_PROVIDER", "primary"),
		ClientIPHeader:       strings.TrimSpace(envOr("SHIPYARD_CLIENT_IP_HEADER", "X-Forwarded-For")),
		DevCORS:              envBool("SHIPYARD_DEV_CORS", false),
	}

	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("SHIPYARD_DATABASE_URL is required")
	}

	switch cfg.StorageBackend {
	case "filesystem", "s3":
	default:
		return Config{}, fmt.Errorf("unsupported SHIPYARD_STORAGE_BACKEND %q", cfg.StorageBackend)
	}

	if cfg.StorageBackend == "s3" {
		if cfg.S3Bucket == "" {
			return Config{}, fmt.Errorf("SHIPYARD_S3_BUCKET is required when storage backend is s3")
		}
	}

	proxies, err := parseTrustedProxies(os.Getenv("SHIPYARD_TRUSTED_PROXIES"))
	if err != nil {
		return Config{}, err
	}
	cfg.TrustedProxies = proxies

	cfg.OIDCProviders = loadOIDCProviders(cfg)
	cfg.ForgeOAuthProviders = loadForgeOAuthProviders(cfg)
	return cfg, nil
}

func loadOIDCProviders(cfg Config) []oidc.ProviderConfig {
	var out []oidc.ProviderConfig
	if cfg.OIDCIssuer != "" && cfg.OIDCClientID != "" {
		out = append(out, oidc.ProviderConfig{
			Name:         cfg.OIDCProviderName,
			Kind:         oidc.KindOIDC,
			Issuer:       cfg.OIDCIssuer,
			ClientID:     cfg.OIDCClientID,
			ClientSecret: cfg.OIDCClientSecret,
			RedirectURL:  cfg.OIDCRedirectURL,
		})
	}
	baseRedirect := strings.TrimSuffix(cfg.OIDCRedirectURL, "/"+cfg.OIDCProviderName+"/callback")
	if !strings.Contains(baseRedirect, "/api/v1/auth/oidc") {
		baseRedirect = "http://127.0.0.1:8080/api/v1/auth/oidc"
	}

	if id := os.Getenv("SHIPYARD_OIDC_GITHUB_CLIENT_ID"); id != "" {
		out = append(out, oidc.ProviderConfig{
			Name:         "github",
			Kind:         oidc.KindGitHub,
			ClientID:     id,
			ClientSecret: os.Getenv("SHIPYARD_OIDC_GITHUB_CLIENT_SECRET"),
			RedirectURL:  envOr("SHIPYARD_OIDC_GITHUB_REDIRECT_URL", baseRedirect+"/github/callback"),
		})
	}
	if id := os.Getenv("SHIPYARD_OIDC_GITLAB_CLIENT_ID"); id != "" {
		out = append(out, oidc.ProviderConfig{
			Name:         "gitlab",
			Kind:         oidc.KindGitLab,
			Issuer:       envOr("SHIPYARD_OIDC_GITLAB_ISSUER", "https://gitlab.com"),
			ClientID:     id,
			ClientSecret: os.Getenv("SHIPYARD_OIDC_GITLAB_CLIENT_SECRET"),
			RedirectURL:  envOr("SHIPYARD_OIDC_GITLAB_REDIRECT_URL", baseRedirect+"/gitlab/callback"),
		})
	}
	if id := os.Getenv("SHIPYARD_OIDC_FORGEJO_CLIENT_ID"); id != "" {
		out = append(out, oidc.ProviderConfig{
			Name:         "forgejo",
			Kind:         oidc.KindForgejo,
			Issuer:       os.Getenv("SHIPYARD_OIDC_FORGEJO_ISSUER"),
			ClientID:     id,
			ClientSecret: os.Getenv("SHIPYARD_OIDC_FORGEJO_CLIENT_SECRET"),
			RedirectURL:  envOr("SHIPYARD_OIDC_FORGEJO_REDIRECT_URL", baseRedirect+"/forgejo/callback"),
		})
	}
	if id := os.Getenv("SHIPYARD_OIDC_GITEA_CLIENT_ID"); id != "" {
		out = append(out, oidc.ProviderConfig{
			Name:         "gitea",
			Kind:         oidc.KindGitea,
			Issuer:       os.Getenv("SHIPYARD_OIDC_GITEA_ISSUER"),
			ClientID:     id,
			ClientSecret: os.Getenv("SHIPYARD_OIDC_GITEA_CLIENT_SECRET"),
			RedirectURL:  envOr("SHIPYARD_OIDC_GITEA_REDIRECT_URL", baseRedirect+"/gitea/callback"),
		})
	}
	if id := os.Getenv("SHIPYARD_OIDC_ENTRA_CLIENT_ID"); id != "" {
		tenant := envOr("SHIPYARD_OIDC_ENTRA_TENANT", "common")
		out = append(out, oidc.ProviderConfig{
			Name:         "entra",
			Kind:         oidc.KindEntra,
			Issuer:       envOr("SHIPYARD_OIDC_ENTRA_ISSUER", "https://login.microsoftonline.com/"+tenant+"/v2.0"),
			ClientID:     id,
			ClientSecret: os.Getenv("SHIPYARD_OIDC_ENTRA_CLIENT_SECRET"),
			RedirectURL:  envOr("SHIPYARD_OIDC_ENTRA_REDIRECT_URL", baseRedirect+"/entra/callback"),
		})
	}
	if id := os.Getenv("SHIPYARD_OIDC_HALO_CLIENT_ID"); id != "" {
		out = append(out, oidc.ProviderConfig{
			Name:         "halo",
			Kind:         oidc.KindHalo,
			Issuer:       os.Getenv("SHIPYARD_OIDC_HALO_ISSUER"),
			ClientID:     id,
			ClientSecret: os.Getenv("SHIPYARD_OIDC_HALO_CLIENT_SECRET"),
			RedirectURL:  envOr("SHIPYARD_OIDC_HALO_REDIRECT_URL", baseRedirect+"/halo/callback"),
		})
	}
	if id := os.Getenv("SHIPYARD_OIDC_DISCORD_CLIENT_ID"); id != "" {
		out = append(out, oidc.ProviderConfig{
			Name:         "discord",
			Kind:         oidc.KindDiscord,
			Issuer:       "https://discord.com",
			ClientID:     id,
			ClientSecret: os.Getenv("SHIPYARD_OIDC_DISCORD_CLIENT_SECRET"),
			RedirectURL:  envOr("SHIPYARD_OIDC_DISCORD_REDIRECT_URL", baseRedirect+"/discord/callback"),
		})
	}
	return out
}

func loadForgeOAuthProviders(cfg Config) []oidc.ProviderConfig {
	base := strings.TrimRight(cfg.APIURL, "/") + "/api/v1/forge/oauth"
	var out []oidc.ProviderConfig
	if id := os.Getenv("SHIPYARD_FORGE_OAUTH_GITHUB_CLIENT_ID"); id != "" {
		out = append(out, oidc.ProviderConfig{
			Name:         "github",
			Kind:         oidc.KindGitHub,
			ClientID:     id,
			ClientSecret: os.Getenv("SHIPYARD_FORGE_OAUTH_GITHUB_CLIENT_SECRET"),
			RedirectURL:  envOr("SHIPYARD_FORGE_OAUTH_GITHUB_REDIRECT_URL", base+"/github/callback"),
			Scopes:       forgeScopes("SHIPYARD_FORGE_OAUTH_GITHUB_SCOPES", []string{"repo", "read:org", "admin:repo_hook"}),
		})
	}
	if id := os.Getenv("SHIPYARD_FORGE_OAUTH_FORGEJO_CLIENT_ID"); id != "" {
		out = append(out, oidc.ProviderConfig{
			Name:         "forgejo",
			Kind:         oidc.KindForgejo,
			Issuer:       os.Getenv("SHIPYARD_FORGE_OAUTH_FORGEJO_ISSUER"),
			ClientID:     id,
			ClientSecret: os.Getenv("SHIPYARD_FORGE_OAUTH_FORGEJO_CLIENT_SECRET"),
			RedirectURL:  envOr("SHIPYARD_FORGE_OAUTH_FORGEJO_REDIRECT_URL", base+"/forgejo/callback"),
			Scopes:       forgeScopes("SHIPYARD_FORGE_OAUTH_FORGEJO_SCOPES", []string{"read:user", "read:organization", "write:repository"}),
		})
	}
	if id := os.Getenv("SHIPYARD_FORGE_OAUTH_GITEA_CLIENT_ID"); id != "" {
		out = append(out, oidc.ProviderConfig{
			Name:         "gitea",
			Kind:         oidc.KindGitea,
			Issuer:       os.Getenv("SHIPYARD_FORGE_OAUTH_GITEA_ISSUER"),
			ClientID:     id,
			ClientSecret: os.Getenv("SHIPYARD_FORGE_OAUTH_GITEA_CLIENT_SECRET"),
			RedirectURL:  envOr("SHIPYARD_FORGE_OAUTH_GITEA_REDIRECT_URL", base+"/gitea/callback"),
			Scopes:       forgeScopes("SHIPYARD_FORGE_OAUTH_GITEA_SCOPES", []string{"read:user", "read:organization", "write:repository"}),
		})
	}
	return out
}

func parseTrustedProxies(raw string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if addr, err := netip.ParseAddr(entry); err == nil {
			entry = fmt.Sprintf("%s/%d", entry, addr.BitLen())
		}
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			return nil, fmt.Errorf("SHIPYARD_TRUSTED_PROXIES: %w", err)
		}
		out = append(out, prefix.Masked())
	}
	return out, nil
}

func forgeScopes(key string, fallback []string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	return strings.Fields(strings.ReplaceAll(raw, ",", " "))
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return parsed
}

func envDuration(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return parsed
}
