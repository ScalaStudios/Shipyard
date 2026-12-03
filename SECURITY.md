# Shipyard security

Shipyard stores forge credentials, repository tokens, deployment secrets, registry credentials and runner tokens for every tenant. A single authorization mistake exposes another tenant's infrastructure. These rules bind every change.

## Reporting

Report vulnerabilities privately to the maintainers. Do not open public issues for security problems.

## Endpoint contract

Every new or changed API endpoint must state, in its pull request, and enforce in code:

| Requirement | What it means |
|---|---|
| Authentication | Registered behind `requireAuth`, `requireAdmin` or `requireRunner`. A public endpoint must be listed and justified in the pull request. |
| Permission scope | An entry in `routePermissions` (`internal/httpapi/route_permissions.go`). A fine-grained token is denied on any route missing from that map. |
| Organization boundary | The organization is resolved with `orgAccess` or `projectAccess`, and every later query uses the resolved `org.ID`, never the raw path or body value. |
| Project boundary | Project-scoped data is resolved with `projectAccess`; the token's project restriction applies. |
| Resource ownership | Every user-supplied identifier (run, job, artifact, secret, environment, connection, installation, user) is looked up with the resolved organization or project in the `WHERE` clause. A foreign and a missing resource return the same status and body. |
| Audit | Writes to credentials, secrets, membership, runners, deployments, integrations and instance settings call `recordAudit`. Secret values, tokens and passwords are never logged. |
| Secret handling | Secret values are write-only through the API, sealed at rest, released only to the job that declared them, and never echoed in errors, logs or responses. |
| Outbound requests | Requests to user-supplied URLs go through the egress policy client, never `http.DefaultClient`. |
| Client IP | Read the client address from the central resolver, never from `RemoteAddr` or forwarding headers directly. |
| Regression tests | Authorization tests cover unauthenticated access, cross-organization access, cross-project access, role and token-scope denial. A security fix ships with a test that fails without it. |

New functionality must not bypass the central authorization helpers. If a helper does not fit, extend it.

## Reviews

A security review is required for any substantial change, before merge: new endpoints, changes to authentication, authorization, tokens, secrets, runners, pipelines, webhooks, integrations, the registry or outbound requests. The review covers the threat model below and the endpoint contract above.

## Threat model

See [security/threat-model.md](security/threat-model.md). Update it in the same change whenever a trust boundary moves.
