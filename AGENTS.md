# Shipyard agent instructions

These instructions bind AI coding agents working in this repository.

## Precedence

1. Existing repository code and this file
2. `DESIGN.md` (frontend / design contract)
3. `docs/architecture/Shipyard_Developer_Architecture_Spec.docx`
4. `docs/handoff/project-implementation-prompt.md`
5. Historical material in `docs/handoff/` (reference only)

## Product identity

Shipyard is one cohesive delivery platform:

```text
source → pipeline → job → artifact/package/image → release → deployment
```

It is not a Jenkins skin, Artifactory clone, or loosely coupled service collection.

## Engineering rules

- Prefer reuse over new abstractions.
- Do not invent architecture already defined by the specs.
- Build coherent vertical milestones (Phase 0 → Phase 9); do not scaffold the whole product unfinished.
- No generic purple SaaS dashboard UI. Follow `DESIGN.md`.
- Feature UI imports from `@shipyard/ui`, not raw third-party styled kits.
- Go control plane is a modular monolith (`shipyard-server`) with clear internal packages.
- PostgreSQL for transactional state; filesystem and S3-compatible blob storage for payloads.
- Standalone first; distributed runners and cluster/HA must remain possible without forking the codebase.

## Model governance

- Work on this repository runs only on Claude Opus at High or Extra High (xhigh) reasoning effort.
- Do not delegate any task to Fable, Sonnet, Haiku or any other model, including subagents, delegates and workflows.
- A delegate or subagent is allowed only when it runs Claude Opus at High or xhigh effort.
- Use xhigh for product design, UI/UX architecture, complex engineering, security architecture, design system decisions and final reviews.
- Use High for implementation, frontend development, testing, documentation and routine engineering.
- Opus is both the principal product designer and the principal engineer for Shipyard.
- Limitation: the harness cannot verify which model or effort a session itself was started with. A subagent's model is pinned per spawn (`model: opus`), and its effort can only be set when these instructions require it. Pass `effort: "xhigh"` or `effort: "high"` explicitly on every spawn, and never spawn without `model: opus`.

## Security

- `SECURITY.md` binds every change. Every endpoint states and enforces authentication, permission scope, organization and project boundary, resource ownership, audit and secret handling, with regression tests.
- Authorize the canonical resolved resource, never the identifier the client sent.
- New functionality must not bypass the central authorization helpers, the egress policy client or the client IP resolver.
- Substantial changes get a security review at xhigh before merge, and the threat model in `security/threat-model.md` is updated when a trust boundary moves.
- Security fixes ship separately from feature work, each with a test that fails without the fix.

## Commits

When the user asks for commits:

- focused commits with `feat:`, `fix:`, `chore:`, or `refactor:` prefixes
- no AI attribution / `Co-Authored-By`
- never commit secrets, tokens, or local credential files

## Current milestone

Phase 0 — Foundation. Tracked in Forgejo issues under `Shipyard/shipyard`.
