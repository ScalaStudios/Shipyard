# Shipyard for AI agents

Shipyard exposes its control plane both as a documented REST API and as a Model
Context Protocol (MCP) server, so AI agents and other tools can drive builds,
inspect runs, and manage runners.

## OpenAPI spec and docs page

The control plane serves its own OpenAPI 3.1 contract and a rendered reference:

- `GET /api/v1/openapi.json` — the spec as JSON
- `GET /api/v1/openapi.yaml` — the spec as YAML
- `GET /api/docs` — a human- and AI-readable reference page (Scalar)

All three are public and need no authentication. Point any OpenAPI-aware tool at
`/api/v1/openapi.json`.

## Authentication

API and MCP automation authenticate with a Bearer token:

```
Authorization: Bearer <api-token>
```

Use a fine-grained personal access token (`sy_pat_…`) created under
**Access tokens** in the web app. Grant only what the client calls:

| Use | Permissions |
|---|---|
| Read-only MCP tools | `profile:read`, `projects:read`, `pipelines:read`, `runners:read` |
| Also start and cancel runs | add `pipelines:run` |

Limit the token to the organizations and projects the client works on. Each
endpoint's required permission is listed as `x-required-permission` in
`/api/v1/openapi.json` and on the `/docs` page. Tokens expire after 30 days by
default and at most one year; rotate them from the token's page.

Tokens created before fine-grained tokens existed keep working unchanged as
legacy tokens with exactly the access they had before. Replace them with fine-grained
tokens and revoke them.

## MCP server

`cmd/shipyard-mcp` is a stdio MCP server that wraps the REST API. Build it:

```bash
go build -o shipyard-mcp ./cmd/shipyard-mcp
```

It reads two environment variables:

- `SHIPYARD_URL` — base URL, e.g. `https://shipyard.scala.gg`
- `SHIPYARD_TOKEN` — a fine-grained personal access token

Add it to an MCP client config:

```json
{
  "mcpServers": {
    "shipyard": {
      "command": "/path/to/shipyard-mcp",
      "env": { "SHIPYARD_URL": "https://shipyard.scala.gg", "SHIPYARD_TOKEN": "sy_pat_…" }
    }
  }
}
```

## Tools

| Tool | Description |
|---|---|
| `shipyard_system_info` | Get instance information. |
| `shipyard_whoami` | Get the authenticated user. |
| `shipyard_list_orgs` | List organizations the token can access. |
| `shipyard_list_projects` | List projects in an organization (`orgID`). |
| `shipyard_list_pipelines` | List pipeline definitions in a project (`orgID`, `projectID`). |
| `shipyard_list_runs` | List runs in a project (`orgID`, `projectID`). |
| `shipyard_get_run` | Get a run and its jobs (`orgID`, `projectID`, `runID`). |
| `shipyard_start_run` | Start a run (`orgID`, `projectID`, `pipelineID`; optional `git_ref`, `git_sha`). |
| `shipyard_cancel_run` | Cancel a run (`orgID`, `projectID`, `runID`). |
| `shipyard_list_runners` | List runners visible to the token. |
