# Shipyard threat model

Scope: the `shipyard-server` control plane, `shipyard-runner`, pipeline execution, forge and chat integrations, the registry, stored credentials and tenant isolation. Update this file in the same change whenever a trust boundary moves.

## Assets

| Asset | Where it lives |
|---|---|
| Pipeline secrets | `secrets`, sealed with the instance key; released per job at lease time |
| Forge credentials, GitHub App private key, repository tokens | `forge_credentials`, `scm_connections`, instance settings, sealed |
| Webhook secrets | `scm_connections.webhook_secret`, sealed; GitHub App webhook secret in instance settings |
| API tokens, sessions, runner tokens, registration tokens | Stored as hashes |
| Packages, images, artifacts, logs | Blob storage plus metadata in Postgres |
| Deployment authority | Environments, protection policy, deployment runs |
| Audit trail | `audit_events` |

## Actors

| Actor | Trust |
|---|---|
| Anonymous internet client | None. Can reach the API, webhook endpoints and public registry repositories. |
| Registered user | Can create organizations, so is a full tenant. Must never reach another tenant's data. |
| Organization member | Bounded by role (viewer, developer, maintainer, admin, owner) within one organization. |
| Fine-grained token | Bounded by its permission list and its organization, project and environment restrictions. |
| Instance admin | Trusted operator. Controls instance settings, the egress allowlist and instance-wide runners. |
| Runner | Trusted to execute the jobs it leases. Its token is treated as exposed to every job it ran, so it only ever receives jobs of the same trust pool and organization. |
| Pipeline code | Untrusted with respect to the platform. Can read and exfiltrate every secret released to its job. |
| Forge and chat providers | Trusted only through signed webhooks and authenticated API calls. |

## Trust boundaries and controls

| Boundary | Threats | Controls | Tests |
|---|---|---|---|
| Internet → API | Unauthenticated access, token scope bypass, spoofed client IP | `requireAuth`/`requireAdmin`/`requireRunner`; `routePermissions` denies unmapped routes to fine-grained tokens; client IP, `X-Forwarded-Proto` and `X-Forwarded-Host` from `SHIPYARD_TRUSTED_PROXIES` only | `authz_test.go`, `clientip_test.go`, `content_security_test.go` |
| Tenant → tenant | IDOR, ID/slug ambiguity, cross-org writes through raw IDs | Resolve with `orgAccess`/`projectAccess`, query by resolved IDs, ID-shaped slugs rejected, foreign and missing resources return the same 404 | `authz_test.go`, `artifact_isolation_test.go` |
| User content → application origin | Stored XSS through avatars, manifests or other uploaded bytes served on the UI origin; credentialed cross-origin calls | Avatars accepted and served only as PNG, JPEG, GIF or WebP by content; manifests limited to OCI and Docker manifest and index media types; every API response sends `nosniff` and `default-src 'none'; frame-ancestors 'none'; sandbox`; the UI has its own CSP in the Caddyfile; localhost CORS only with `SHIPYARD_DEV_CORS` | `content_security_test.go` |
| OCI repository → repository | Reading another tenant's layers by digest from the shared blob store, hijacking an upload session | A blob is readable only through a repository it was uploaded to (`oci_blob_links`); upload sessions are bound to their repository; foreign and missing digests return the same 404 | `content_security_test.go` |
| Member → owner | Role escalation, token minting beyond role | Only owners change owners; tokens cannot exceed the creator's role | `authz_test.go` |
| API → outbound network | SSRF to metadata, loopback, private ranges; DNS rebinding; redirects | `internal/egress` validates every dialed address, every redirect hop, numeric host forms and schemes; Discord host allowlist; private forge destinations only via the instance-admin allowlist | `internal/egress`, `httpapi` egress tests |
| Forge → webhook endpoint | Spoofed or replayed deliveries, cross-project routing, forged pushes from whoever knows the webhook secret | Per-connection secret, HMAC over the raw body, routing only from the verified connection, delivery ID and body-hash replay guard, rejected requests kept out of project history; connections and secrets managed by org owner/admin only; protected authority for a push only when the connection's creator is still owner/admin and the forge confirms the ref points at the pushed SHA | `webhook_auth_test.go`, `pipeline_secrets_test.go`, `internal/scm` |
| Identity provider → account | Takeover through an unverified or attacker-chosen email, subject reuse across issuers, SSO bootstrap to instance admin | Identities link only by provider, issuer and subject; email never links an existing account; linking needs a POST from the account's own session and finishes only in that session; missing or false `email_verified` is unverified and blocks provisioning; SSO-created users are never admin; SSO logins and links are audited | `secrets_oidc_test.go`, `internal/oidc` |
| Password login | Online guessing, email-shaped usernames shadowing email lookups | Failed logins throttled per client IP and per login (429 with `Retry-After`, including registry basic auth); usernames cannot contain `@`; a login with `@` matches only email, otherwise only username | `auth_orgs_test.go` |
| Forge OAuth → organization | Cross-site start capturing a member's forge token into another org | Start is a POST that returns the authorize URL; state carries the org, user and session hash; the callback stores the token only in that session for that user, who must still hold `PermOrgUpdate` on the org | `forge_oauth_test.go` |
| GitHub App installation → organization | Claiming someone else's installation | Single-use session-bound state, GitHub user verification via `/user/installations` and org admin membership, unique installation per organization, instance-admin-only manual link | `github_app_link_test.go` |
| Pipeline definition → secrets | YAML widening secret access, fork pull requests, edits after trigger | Job spec frozen at run start; per-job release of declared secrets only; protected environments checked against the real trigger, ref and principal; fork PRs get no secrets | `pipeline_secrets_test.go`, `policy_test.go` |
| Release → protected deployment | A less-privileged principal choosing the SHA a deployer ships, developers deploying to production | Protected deployments need the deployer's `environment.deploy` and a release built by a protected-authorized run not restricted to other environments | `pipeline_secrets_test.go` |
| Control plane → runner | Runner receiving other tenants' jobs or secrets | Organization runners lease only their organization's jobs; an instance-wide runner attaches to the organization of its first job; uploads require a job leased by that runner | `authz_test.go`, `job_controls_test.go`, `runner_isolation_test.go` |
| Job code → runner token | A step steals the runner token and leases protected, fork or other tenants' jobs | Steps get an allowlisted environment; the runner drops its credentials from its environment and is non-dumpable on Linux; `SHIPYARD_STEP_USER` runs steps as a separate OS user; one active job per runner token; fork pull request runs only lease on runners registered as untrusted, and those never lease trusted runs; registration tokens live at most 24h; a runner name cannot be taken over while online | `runner_isolation_test.go`, `cmd/shipyard-runner` tests |
| Control plane → runner binary | A compromised server or network path pushing an arbitrary runner build; a stolen runner token exhausting server memory through downloads; users updating, restarting or draining runners they do not manage | Runners download only from their own `SHIPYARD_URL`, over https or loopback; the build must match the server's sha256 and report the server's version before it replaces the runner; `SHIPYARD_RUNNER_AUTO_UPDATE=false` refuses automatic and requested updates; downloads are streamed with a cached checksum and auto-updates are jittered; update, restart, drain and resume need `PermOrgUpdate` on the runner's organization (instance runners: instance admin, tokens: `runners:write`) and are audited; a runner's current job is hidden from tokens without `pipelines:read` on its project | `runner_manage_test.go`, `cmd/shipyard-runner/update_test.go` |
| Job → logs | Secret disclosure in logs | Masking on the runner and on the server, including base64 and URL encodings. Not a security boundary. | `internal/secrets/mask` |
| Registry → public | Accidental exposure of private packages | Package repositories are private by default; making one public requires organization admin or owner (`PermOrgUpdate`) and is audited | `package_access_test.go` |

## Known residual risks

- Runner self-update trusts the control plane: whoever controls the server, or its TLS key, can run code as the runner's OS user (often root with `SHIPYARD_STEP_USER`). Builds are not signed yet. Set `SHIPYARD_RUNNER_AUTO_UPDATE=false` on runners that must not extend that trust.
- Secrets released to a job can be exfiltrated by that job's code. Runners have no network egress restrictions.
- Without `SHIPYARD_STEP_USER`, job code runs as the runner's OS user and can read the runner token file. It can then lease later jobs of the same pool and organization, including protected-environment jobs from trusted runs. With it, leftover step processes can still read later jobs on that runner.
- Trusted jobs receive the connection's clone token, which is often write-scoped. Fork pull requests get none, or a read-only GitHub App token.
- Protected-environment approvals are not implemented; protection relies on trigger, ref and principal checks, and on the forge's own branch protection.
- Login throttling is in-process per node, and an attacker can keep one account locked out by failing logins for it. Registration is not throttled.
- Organization admins add existing users directly, without an invitation; the added user is notified in-app. Local account emails are not verified, so adding by email trusts the address the account registered with.
- The OIDC login state is not bound to the browser and has no nonce, so login CSRF into an attacker's account remains possible.
- An instance admin can allowlist any destination, including metadata ranges.

- Without `SHIPYARD_STEP_USER`, leftover step processes are not killed between jobs; macOS and Windows runners lack the Linux process protections; a privileged Docker-in-Docker sidecar is reachable from steps.
- `org:integrations:write` can point a connection at any forge and is effectively a production-level scope.
- Webhook secrets that leaked before the connection-management fix stay valid until rotated.
- Manifests pushed before blob links existed keep access to every digest they referenced, and stored manifests with a non-OCI media type are still served with it (under `nosniff` and a sandbox CSP).

The independent review of 2026-12-03 (`docs/security-review/08-independent-review.md`, local) is resolved: findings 1 to 16 are fixed or listed above.
