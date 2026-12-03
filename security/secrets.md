# Pipeline secrets: lifecycle, release policy and threat notes

Status: implemented with migration `000025_secret_release_policy.sql`.

## 1. Lifecycle review (before this change)

| Stage | Where | Finding |
|---|---|---|
| Storage | `internal/secrets`, migration 000007 | AES-256-GCM per value, key from `SHIPYARD_SECRETS_KEY`. Scope was implicit in three nullable columns; `organization_id` was nullable and environment secrets could be stored with a NULL `project_id`. Values are write-only over the API (owner/admin, or tokens with `secrets:write`). |
| Definition | `internal/pipeline/parse.go` | `secrets:` was optional. A job without it received **every** organization, project and (named) environment secret on every non-PR event. `environment:` was free text with no protection. `branches:`/`events:` only decide whether a job runs, never what it may read. |
| Who edits definitions | `POST …/pipelines` | Anyone with `project.update` (developer and up) or a token with `pipelines:write`. Definitions live in Shipyard, not in the repository, so forge branch protection never covered them. |
| Run creation | `StartRun`, `handleStartRun`, `handleWebhook`, `fireSchedules`, `handleCreateDeployment` | Manual runs: developer+ or `pipelines:run`; `git_ref`/`git_sha` are caller-chosen and unverified. Webhook runs are attributed to the connection creator (or the first org member), so `triggered_by` is not a real principal. Schedules are attributed to the definition creator. Deployment runs had no ref. Nothing about the trigger's authority was persisted. |
| Planning | `StartRun` | Steps were snapshotted into `job_steps`, but `env`, `secrets`, `environment` and `timeout_minutes` were re-read from the **live** definition at lease time. Editing a definition after a privileged trigger changed what a queued job received (including `env:` such as `GIT_CONFIG_*`, which is code execution inside that job). |
| Lease | `LeaseNextJob`, `fillLeaseContext` | Org-scoped runners only lease their org's jobs (`r.organization_id = runner.organization_id`); instance-wide runners lease every org's jobs. All secrets in scope were decrypted and then filtered. Pull requests received any secret they declared, including environment secrets; fork PRs were not detected at all. Fine-grained token environment restrictions were enforced on deployments and secret writes but not on secret release. |
| Injection | `cmd/shipyard-runner` | Secrets are exported as env vars to every step of the job; the clone token is passed to the checkout step. |
| Masking | runner `maskVariants` | Runner masked plain, URL-escaped and base64 forms. Multi-line values were not masked line by line. The server stored lines verbatim. |
| Audit | — | Releases of secret values were not audited. |

Net effect: a developer (or a token with `pipelines:write`/`pipelines:run`) could obtain any organization, project or environment secret by declaring `environment: production` and `secrets: [X]`, running the pipeline, and printing or sending the value. A pull request from a fork could do the same for declared secrets.

## 2. Release policy

Secrets are resolved **server-side at lease time, per job**, as

```
declared(job.secrets) ∩ visible(org, project, environment)
```

* `visible` is computed from the explicit `secrets.scope` column (`organization` | `project` | `environment`, generated from the existing columns) and always constrained to the run's own organization and project. An environment secret must belong to the run's project. Secret names from another project or organization never resolve, even if declared.
* Only declared names are decrypted. A job without `secrets:` receives nothing.
* Precedence: environment over project over organization, by name (matching is case-insensitive on the stored name or its env-var form).

### Job spec snapshot

`StartRun` stores the parsed job (`jobs.spec`) in the same transaction that queues it. The lease reads `env`, `secrets`, `environment` and `timeout_minutes` only from that snapshot, so a later definition edit cannot change what a queued job receives.

### Trigger facts captured at run creation

`pipeline_runs` stores, atomically with the run:

| Column | Meaning |
|---|---|
| `untrusted` | Pull request whose head cannot be proven to be the connected repository (fork, deleted fork, or missing data). |
| `protected_authorized` | The definition was last saved by someone with protected authority **and** the trigger had protected authority (see below). Always false for pull requests. |
| `trigger_environment_ids` | The fine-grained token's environment restriction at trigger time (empty = unrestricted). |

Protected authority of a trigger:

| Trigger | Authority |
|---|---|
| Manual run, deployment | Org role has `environment.deploy` (owner, admin, maintainer) **and**, for fine-grained tokens, the token holds `deployments:write`. Developers and `pipelines:run`-only tokens never have it. |
| Webhook push / tag | Signed webhook **and** the connection was created by someone who is still an org owner or admin **and** the forge, asked with the connection's own credential, reports that the pushed ref currently points at the pushed SHA (an annotated tag may match its target commit). Only usable with a non-empty allowed-refs list. A forge error or a mismatch leaves the run without protected authority. |
| Schedule | From the stored definition. Only usable with a non-empty allowed-refs list. |
| Pull request | Never. |

Definition editor gate: `pipeline_definitions.protected_editor` is set on every save to whether the saver had protected authority with no environment restriction. A save by a developer clears it, which removes protected-environment access for **all** triggers until a maintainer/admin/owner saves the definition again. This closes the escalation where `pipelines:write` rewrites a pipeline that a later push to `main` runs with production secrets.

### Environment protection (migration 000025)

`environments.protected` and `environments.allowed_refs` (globs). Patterns without `refs/` are branch names (`main`, `release/*`, `**`); tags are written `refs/tags/v*`. `*` does not cross `/`; a trailing `/**` matches any depth.

A job that declares an existing environment `E` is evaluated at lease time (`pipeline.RunPolicy.EnvironmentDenied`), in order:

1. Pull request or untrusted run: denied.
2. The triggering token was restricted to other environments: denied.
3. `E` not protected: allowed.
4. Run not `protected_authorized`: denied.
5. `E` has no allowed refs: only manual runs and deployments are allowed.
6. `E` has allowed refs: the run's actual `git_ref` must match one. An empty ref never matches.

The decision uses the run's stored trigger, event, ref and authority, never values from YAML. Protection is read at lease time, so tightening it also affects already queued jobs.

A denied job is **failed at lease** with the reason as its error message (and `environment.denied` is audited). No step of a denied job runs and no secret leaves the server. A job naming an environment that does not exist in the project runs with its declared organization/project secrets only.

Deployment runs inherit `git_ref`/`git_sha` from the run that built the release, except when that run was a pull request (a fork head branch called `main` must not satisfy `allowed_refs: [main]`).

Deploying to a protected environment requires protected authority from the deployer (`environment.deploy`, plus `deployments:write` for fine-grained tokens) and a release whose source run was `protected_authorized` and not restricted to other environments. A release without a source run carries no ref or SHA and is allowed. Otherwise the request is refused with 403 before any deployment record or run is created. To ship a commit a developer built, someone with deploy authority runs the pipeline on it and releases that run.

Creating, deleting and rotating SCM connections and their webhook secrets requires org owner or admin (`org.update`); fine-grained tokens need `org:integrations:write`. All three are audited (`scm_connection.created`, `scm_connection.deleted`, `scm_connection.webhook_secret_rotated`).

Managing protection: `PUT /api/v1/orgs/{orgID}/projects/{projectID}/environments/{envID}/protection` with `{"protected": bool, "allowed_refs": [...]}`. Requires org owner/admin (`org.update`); fine-grained tokens additionally need `environments:write` and access to that environment. Audited as `environment.protection_updated` with before/after.

### Approval

Not implemented. Protected environments are gated by trigger authority + allowed refs + definition editor instead. A follow-up approval flow would add a `waiting` job state, a `required_approvals` column, and an approve endpoint requiring `environment.deploy` from someone other than the trigger, audited as `environment.approved`.

### Pull requests

* Every `pull_request` run (GitHub/Gitea/Forgejo `pull_request*`, GitLab merge requests) gets **no environment secrets**; jobs declaring an existing environment fail.
* Fork detection: GitHub family compares `pull_request.head.repo` with `base.repo` (id, else `full_name`); GitLab compares `source_project_id` with `target_project_id`. Missing data counts as a fork.
* Fork PRs get **no secrets at all**, declared or not. Same-repository PRs get declared organization/project secrets.
* Existing pending/queued/running PR runs are marked untrusted by the migration.

### Runners

Verified: an org-scoped runner only leases jobs of its organization, and only the leased job's own secrets are returned. Instance-wide runners (registered without an organization) can lease any organization's jobs. A `trusted` runner flag for protected environments was not added (see residual risks).

### Log redaction

The runner masks every delivered value plus URL-escaped, base64 (standard and URL-safe, all three alignments) and, for multi-line values, each line of 8+ characters. The same routine (`internal/secrets/mask`) now also runs on the server before a log line is stored, using the secret ids recorded on the job at lease (`jobs.secret_ids`), so older runners are covered too. **Masking is not a security boundary**: any code that can read a secret can transform it (hex, reversal, splitting across lines or 64 KiB chunks, timing, network egress) and it will not be masked.

### Audit

| Action | When | Metadata |
|---|---|---|
| `secrets.released` | A job received at least one secret | run id, job, runner id, environment, **names only** |
| `environment.denied` | A job was failed by the policy | run id, job, runner id, environment, reason |
| `environment.protection_updated` | Protection changed | environment, before/after |

## 3. Migration and compatibility

`000025_secret_release_policy.sql`:

* `secrets`: backfill `project_id` of environment secrets from their environment, backfill `organization_id` from the project, then `organization_id NOT NULL`, `CHECK (environment_id IS NULL OR project_id IS NOT NULL)`, and the generated `scope` column. Existing org/project/environment semantics are preserved exactly.
* `environments`: `protected` (default false) and `allowed_refs` (default empty). Environments with slug `production`, `prod` or `live` become protected with **no** allowed refs. New environments with those slugs are created protected. Rationale: Shipyard cannot verify that the forge protects `main`, so pushes do not reach production secrets until an admin opts in by listing refs; manual runs and deployments by maintainers keep working once the definition is re-saved.
* `pipeline_definitions.protected_editor` defaults to false for every existing definition: the last editor is unknown (upserts never tracked it).
* `pipeline_runs`: `untrusted`, `protected_authorized`, `trigger_environment_ids`. Unfinished PR runs are marked untrusted.
* `jobs`: `spec` (backfilled from the current definition for unfinished jobs) and `secret_ids`.

What existing pipelines will notice:

1. Jobs without a `secrets:` list no longer receive any secret. Add the names they use, including environment secrets.
2. Jobs targeting `production`/`prod`/`live` fail with "environment … is protected" until a maintainer, admin or owner re-saves the pipeline. Push- or schedule-triggered jobs additionally need `allowed_refs` on the environment. Manual runs into an environment with allowed refs must pass a matching `git_ref` (the web UI's "Run" button sends none).
3. Developers and tokens without `deployments:write` can no longer run protected-environment jobs.
4. Pull-request jobs that declare an environment fail; fork PRs run without secrets.
5. A token restricted to some environments can no longer release secrets of other environments through a run.
6. Deployment runs now check out the release's commit instead of the default branch head.

## 4. Residual risks

* **Exfiltration of legitimately released secrets.** Any step, and any code in the repository at the run's ref, can read the job's secrets and send them anywhere (no egress control on runners). The policy only narrows *which* jobs get *which* secrets.
* **Organization and project secrets are developer-readable** in practice: any developer can declare them in a pipeline in scope. Keep sensitive credentials in protected environments.
* **Push trust is delegated to the forge.** For webhook pushes, protection rests on who can push to the allowed refs; if the forge does not protect those branches, anyone with push access can deploy. Shipyard confirms the pushed SHA is the ref's current head on the forge, so a leaked webhook secret alone no longer grants protected authority. A second push that lands before the check makes the earlier run lose protected authority.
* **Principal-chosen refs.** Manual runs and deployments by an authorized principal can claim any `git_ref`/`git_sha`; allowed refs stop accidents, not that principal.
* **Shared runners.** Instance-wide runners execute every organization's jobs on the same host; a job can tamper with the host for later jobs. Recommended follow-up: a `trusted` runner flag (or org-only runners) required for protected environments.
* **Clone token.** The SCM connection token is still delivered for checkout to every job, including fork PRs (outside this policy).
* **Lease-time enforcement.** A denied job is failed when a runner picks it up, not when the run is planned.
* **Runner compromise.** A stolen runner token can lease and read every job its scope allows.
