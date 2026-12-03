# Deploying Shipyard

How to install, configure, and put Shipyard behind **Caddy** (preferred) or **nginx**.

## What you get

| Piece | Default |
|---|---|
| Control plane API | `:8080` |
| Operator UI (dev) | `:5173` (Vite) or served by reverse proxy |
| PostgreSQL | `:5432` |
| Public URL | `https://shipyard.example.com` |

Chain: `source → pipeline → job → artifact/package/image → release → deployment`

## Fastest path (install script)

From a Linux host with Docker (or rootless Docker):

```bash
# interactive — prompts for domain + proxy
./scripts/install.sh

# non-interactive example (Caddy)
DOMAIN=shipyard.example.com \
EMAIL=ops@example.com \
PROXY=caddy \
./scripts/install.sh --yes
```

The script will:

1. Check Docker / Compose
2. Write `.env` from `.env.example` (secrets, public URL)
3. Start Postgres + `shipyard-server` via Compose
4. Install Bun deps and optionally run the UI
5. Drop a **Caddyfile** or **nginx** site config under `deploy/`
6. Print next steps (first user, runners, Discord, forge webhooks)

## Manual Compose

```bash
cp .env.example .env
# edit SHIPYARD_PUBLIC_URL, SHIPYARD_WEBHOOK_SECRET, SHIPYARD_SECRETS_KEY, …

export PATH="$HOME/bin:$PATH"   # rootless Docker on Arch
export DOCKER_HOST=unix:///run/user/$UID/docker.sock

docker compose -f deploy/compose/compose.yml up --build -d
curl -sf http://127.0.0.1:8080/healthz
```

UI (development):

```bash
bun install
SHIPYARD_PUBLIC_URL=http://127.0.0.1:5173 bun run dev
```

Open `http://127.0.0.1:5173` — first visit can register when the user table is empty.

## Reverse proxy (Caddy preferred)

Caddy auto-HTTPS when DNS points at the host.

```bash
# after install.sh, or copy manually:
sudo cp deploy/caddy/Caddyfile /etc/caddy/Caddyfile
# set {$SHIPYARD_DOMAIN} or edit the site address
sudo systemctl reload caddy
```

Example `deploy/caddy/Caddyfile`:

- Terminates TLS
- Serves `/` → Vite preview or static UI build (or proxies to `:5173` in lab)
- Proxies `/api`, `/v2`, `/auth`, `/repository`, `/healthz`, `/readyz` → `:8080`

### nginx

```bash
sudo cp deploy/nginx/shipyard.conf /etc/nginx/sites-available/shipyard
sudo ln -s /etc/nginx/sites-available/shipyard /etc/nginx/sites-enabled/shipyard
# set server_name + TLS paths
sudo nginx -t && sudo systemctl reload nginx
```

Use Certbot or your own certificates. Prefer Caddy when you can.

## Client IP and trusted proxies

The token-failure rate limiter, the audit log, session IPs and token "last used" IPs all use the client address. Shipyard reads it from a forwarding header only when the TCP peer is listed in `SHIPYARD_TRUSTED_PROXIES`; any other peer is recorded by its own address, whatever headers it sends.

| Variable | Default | Meaning |
|---|---|---|
| `SHIPYARD_TRUSTED_PROXIES` | empty, trust nobody | Comma-separated IPs or CIDRs of proxies allowed to report the client address. An invalid entry stops startup. |
| `SHIPYARD_CLIENT_IP_HEADER` | `X-Forwarded-For` | The one header read from a trusted peer. `X-Forwarded-For` and `Forwarded` (RFC 7239 `for=`, quoted IPv6 and ports accepted) are read right to left, skipping trusted hops, and the first untrusted address wins. Any other header (`X-Real-IP`, `CF-Connecting-IP`) must hold one address. |

- Only the configured header is read. Caddy passes client-sent `X-Real-IP`, `Forwarded` and `CF-Connecting-IP` through unchanged, so pick the header your proxy sets or overwrites, never one it forwards from the client.
- A malformed, empty or `unknown` value falls back to the peer address.
- `X-Forwarded-Proto` and `X-Forwarded-Host` are honored only from a trusted peer; from any other peer they are dropped.
- Behind a proxy with nothing configured, every request is attributed to the proxy: audit rows show the proxy address, and all clients share one rate-limit bucket, so 20 bad tokens a minute from anyone returns 429 to every token user. Deployments upgrading from a version that read `X-Forwarded-For` blindly must set `SHIPYARD_TRUSTED_PROXIES`.
- Never trust a range that untrusted workloads can connect from (runners, CI job containers, other tenants' pods): they could then claim any address.

### Caddy

Caddy (checked with 2.11.9) replaces `X-Forwarded-For` with the peer address unless that peer is in Caddy's own `trusted_proxies`, in which case it appends the peer.

- Caddy is the edge (`deploy/compose/compose.prod.yml`): no Caddy change. Trust Caddy's address. The compose file defaults to `10.0.0.0/8,172.16.0.0/12,192.168.0.0/16`, which is safe only because `shipyard-server` publishes no port and nothing else joins its network. Narrow it to the network subnet with `docker network inspect <project>_default -f '{{range .IPAM.Config}}{{.Subnet}}{{end}}'` if you add services.
- Caddy behind Cloudflare or another proxy: let Caddy validate the outer hop and hand Shipyard one address, then trust only Caddy:

```caddyfile
{
	servers {
		trusted_proxies static 173.245.48.0/20 103.21.244.0/22
		client_ip_headers CF-Connecting-IP
	}
}

shipyard.example.com {
	reverse_proxy shipyard-server:8080 {
		header_up X-Forwarded-For {client_ip}
	}
}
```

List every range from https://www.cloudflare.com/ips/ (or your load balancer) in `trusted_proxies`. `{client_ip}` is the peer address unless the peer is trusted, so a client cannot inject it.

### nginx

Every `location` that proxies to Shipyard needs `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;` (the example config sets it everywhere; without it nginx forwards the client's own header). nginx on the same host: `SHIPYARD_TRUSTED_PROXIES=127.0.0.1,::1`. If nginx itself sits behind a load balancer, add the balancer's ranges too so its hop is skipped.

### Cloudflare

- Cloudflare connects straight to Shipyard: `SHIPYARD_CLIENT_IP_HEADER=CF-Connecting-IP` and `SHIPYARD_TRUSTED_PROXIES` set to all Cloudflare ranges from https://www.cloudflare.com/ips/ (IPv4 and IPv6). The header is honored only when the immediate peer is in that list. Refresh the list when Cloudflare changes it.
- Cloudflare in front of Caddy or nginx: either use the Caddy snippet above (Shipyard trusts only the local proxy), or keep `X-Forwarded-For`, make the proxy trust Cloudflare, and list both the proxy and the Cloudflare ranges in `SHIPYARD_TRUSTED_PROXIES`. Using `CF-Connecting-IP` through a local proxy is safe only when the origin accepts 80/443 from Cloudflare alone, because the proxy forwards a client-sent `CF-Connecting-IP` as-is.

### Kubernetes ingress

Shipyard's peer is the ingress controller or proxy pod, so trust the pod CIDR (or a narrower range those pods use) and make the controller set or append `X-Forwarded-For`. For the controller to see real clients behind a `LoadBalancer` Service, use `externalTrafficPolicy: Local` or the provider's PROXY protocol. Without NetworkPolicy, every pod in the trusted CIDR can claim any client address; restrict ingress to `shipyard-server` to the proxy pods where the CNI enforces policies.

## First-time operator setup

1. Open the UI → **Create first account** (allowed when no users exist, or `SHIPYARD_ALLOW_REGISTER=true`)
2. **Projects** → create org + project
3. **Pipelines** → save a pipeline → **Run**
4. **Runners** → **Generate install command** → copy the `curl | bash` one-liner onto a host (Docker or Go). Same idea as Pterodactyl Wings.
5. **Settings → Integrations** → connect GitHub / Forgejo / GitLab / …
6. Point forge webhooks at  
   `https://YOUR_DOMAIN/api/v1/webhooks/{provider}?connection_id=…`
7. **Settings → Notifications** → Discord webhook or bot (Sentry-style embeds)

## Important environment variables

| Variable | Purpose |
|---|---|
| `SHIPYARD_DATABASE_URL` | Postgres DSN |
| `SHIPYARD_PUBLIC_URL` | Links in bot comments + Discord embeds |
| `SHIPYARD_API_URL` | API origin embedded in runner `curl \| bash` install scripts |
| `SHIPYARD_WEBHOOK_SECRET` | Global webhook HMAC / shared secret fallback |
| `SHIPYARD_SECRETS_KEY` | Base64 32-byte key for encrypted secrets |
| `SHIPYARD_ALLOW_REGISTER` | Open registration (otherwise first-user only) |
| `SHIPYARD_TRUSTED_PROXIES` | Proxies allowed to report the client IP; see [Client IP and trusted proxies](#client-ip-and-trusted-proxies) |
| `SHIPYARD_CLIENT_IP_HEADER` | Header those proxies set (`X-Forwarded-For`, `Forwarded`, `X-Real-IP`, `CF-Connecting-IP`) |
| `SHIPYARD_DEV_CORS` | Allow credentialed CORS from `http://localhost:5173` and `http://127.0.0.1:5173`. Off by default; local development only |
| `SHIPYARD_OIDC_*` | Login presets (GitHub, GitLab, Forgejo, Gitea, Entra, Discord, Halo, generic) |

See `.env.example` for the full list.

## Production notes

- Put Postgres on a volume; back it up
- Set strong `SHIPYARD_SECRETS_KEY` and `SHIPYARD_WEBHOOK_SECRET`
- Set `SHIPYARD_ALLOW_REGISTER=false` after bootstrap
- Prefer filesystem or S3 for blobs (`SHIPYARD_STORAGE_BACKEND`)
- Run at least one runner with labels matching your jobs
- Keep `SHIPYARD_PUBLIC_URL` on the **HTTPS** origin users hit

## Smoke test

```bash
./scripts/smoke.sh
```

## Troubleshooting

| Symptom | Check |
|---|---|
| UI can’t reach API | Proxy `/api` → `:8080`; Vite proxy in `apps/web/vite.config.ts` for local |
| Webhooks 401 | Connection webhook secret vs forge signature headers |
| Discord silent | **Send test** in Settings; confirm webhook URL / bot intents |
| Runner idle | Registration token, labels, server URL reachable from runner |
| Migrations fail | Postgres healthy; `SHIPYARD_MIGRATIONS_DIR` mounted in Compose |
