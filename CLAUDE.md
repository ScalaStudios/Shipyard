# Shipyard

Read `AGENTS.md` first; it binds every agent working here, including its model governance section.

- Model: Claude Opus only, at High or Extra High (xhigh) reasoning effort.
- Never delegate to Fable, Sonnet, Haiku or other models.
- xhigh for design, architecture, security and final reviews; High for implementation, tests and docs.
- Frontend work follows `DESIGN.md`.
- Backend work follows `SECURITY.md`: every endpoint defines authentication, permission scope, organization and project boundary, ownership checks, audit, secret handling and regression tests.
- Security reviews run at xhigh, before merge, for any substantial change.
