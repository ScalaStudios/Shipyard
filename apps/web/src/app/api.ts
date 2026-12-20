export type User = {
  id: string;
  username: string;
  email: string;
  display_name: string;
  is_active: boolean;
  is_admin: boolean;
  created_at: string;
};

export type OIDCProvider = {
  name: string;
  kind: string;
};

export type SystemInfo = {
  product: string;
  phase: string;
  allow_register: boolean;
  first_run?: boolean;
  started_at?: string;
  node_id?: string;
  oidc?: boolean;
  secrets?: boolean;
};

export type Organization = {
  id: string;
  slug: string;
  name: string;
  description: string;
  created_at: string;
  role?: string;
};

export type Project = {
  id: string;
  organization_id: string;
  slug: string;
  name: string;
  description: string;
  created_at: string;
};

export type Member = {
  user_id: string;
  username: string;
  display_name: string;
  role: string;
  created_at: string;
};

export type Pipeline = {
  id: string;
  project_id: string;
  name: string;
  slug: string;
  yaml_source: string;
  created_at: string;
};

export type PipelineRun = {
  id: string;
  pipeline_id: string;
  project_id?: string;
  number: number;
  status: string;
  trigger_type?: string;
  git_ref?: string;
  git_sha?: string;
  error_message?: string;
  created_at: string;
  started_at?: string;
  finished_at?: string;
};

export type OrgRun = PipelineRun & {
  project_slug: string;
  project_name: string;
  pipeline_slug: string;
  pipeline_name?: string;
  triggered_by?: string;
};

export type Job = {
  id: string;
  run_id: string;
  name: string;
  status: string;
  needs?: string[];
  runner_labels?: string[];
  runner_name?: string;
  error_message?: string;
  created_at?: string;
  started_at?: string;
  finished_at?: string;
};

export type LogLine = {
  seq?: number;
  stream?: string;
  line?: string;
  created_at?: string;
};

export type Runner = {
  id: string;
  name: string;
  status: string;
  labels: string[];
  capabilities?: string[];
  last_heartbeat_at?: string;
  drained?: boolean;
  untrusted?: boolean;
  created_at?: string;
  organization_id?: string;
  version?: string;
  platform?: string;
  requested_action?: "update" | "restart" | "";
  current_job?: { id: string; name: string; run_id: string; run_number: number; project_name: string };
};

export type RunnerAction = "update" | "restart" | "drain" | "resume";

export type RunnerInstall = {
  token: string;
  expires_at: string;
  api_url: string;
  name: string;
  labels: string;
  script_url: string;
  curl_command: string;
  docker_command: string;
  manual_env: string;
  systemd_hint?: string;
};

export type Artifact = {
  id: string;
  name: string;
  digest: string;
  size_bytes: number;
};

export type OrgArtifact = Artifact & {
  project_id: string;
  project_slug: string;
  project_name: string;
};

export type PackageRepo = {
  id: string;
  name: string;
  format: string;
  public: boolean;
};

export type OrgPackageRepo = PackageRepo & {
  project_id: string;
  project_slug: string;
  project_name: string;
};

export type PackageVersion = {
  id: string;
  repository_id?: string;
  name?: string;
  version: string;
  filename?: string;
  digest?: string;
  size_bytes?: number;
  created_at?: string;
};

export type Release = {
  id: string;
  version: string;
  title: string;
  notes?: string;
  run_id?: string;
  created_at?: string;
};

export type OCIRepo = {
  id: string;
  name: string;
};

export type OrgOCIRepo = OCIRepo & {
  project_id: string;
  project_slug: string;
  project_name: string;
};

export type Environment = {
  id: string;
  project_id: string;
  slug: string;
  name: string;
  deploy_pipeline_slug?: string;
  protected: boolean;
  created_at: string;
};

export type Deployment = {
  id: string;
  project_id: string;
  environment_id: string;
  release_id: string;
  status: string;
  run_id?: string;
  created_at: string;
  finished_at?: string;
};

export type SecretMeta = {
  id: string;
  name: string;
  scope: string;
};

export class UnauthorizedError extends Error {}

const ANONYMOUS_PATHS = ["/api/v1/me", "/api/v1/auth/login", "/api/v1/auth/register"];

let onUnauthorized: (() => void) | null = null;

export function setUnauthorizedHandler(fn: (() => void) | null) {
  onUnauthorized = fn;
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers: Record<string, string> = {
    ...(init?.headers as Record<string, string> | undefined),
  };
  if (init?.body && !headers["Content-Type"]) {
    headers["Content-Type"] = "application/json";
  }
  const res = await fetch(path, {
    credentials: "include",
    ...init,
    headers,
  });
  const body = await res.json().catch(() => ({} as Record<string, unknown>));
  if (!res.ok) {
    const detail =
      typeof body.error === "string"
        ? body.error
        : typeof body.message === "string"
          ? body.message
          : `${init?.method ?? "GET"} ${path}`;
    if (res.status === 401) {
      if (onUnauthorized && !ANONYMOUS_PATHS.includes(path)) onUnauthorized();
      throw new UnauthorizedError(`${detail} (401)`);
    }
    throw new Error(`${detail} (${res.status})`);
  }
  return body as T;
}

export type ApiToken = {
  id: string;
  user_id: string;
  name: string;
  description: string;
  kind: "legacy" | "fine_grained";
  prefix: string;
  scopes: string[] | null;
  permissions: string[] | null;
  organization_ids: string[] | null;
  project_ids: string[] | null;
  all_projects: boolean;
  environment_ids: string[] | null;
  created_at: string;
  expires_at: string | null;
  last_used_at: string | null;
  last_used_ip: string;
  revoked_at: string | null;
  rotated_from: string | null;
  status: "active" | "expired" | "revoked" | "legacy";
};

export type PermissionDefinition = {
  id: string;
  group: string;
  label: string;
  description: string;
  implies?: string[];
  admin_only?: boolean;
  sensitive?: boolean;
};

export type TokenInput = {
  name: string;
  description?: string;
  permissions: string[];
  organization_ids: string[];
  project_ids: string[];
  all_projects: boolean;
  environment_ids: string[];
  expires_at: string;
};

export type CreatedToken = { token: string; prefix: string; expires_at: string; api_token: ApiToken };

export type LinkedIdentity = { provider: string; created_at: string };

export type SessionInfo = {
  id: string;
  created_at: string;
  expires_at: string;
  ip: string;
  user_agent: string;
  current: boolean;
};

export type OpenAPISchema = {
  $ref?: string;
  type?: string | string[];
  properties?: Record<string, OpenAPISchema>;
  items?: OpenAPISchema;
  required?: string[];
  enum?: string[];
  description?: string;
  example?: unknown;
};

export type AuditEvent = {
  id: string;
  occurred_at: string;
  action: string;
  resource_type: string;
  resource_id: string;
  actor_id: string | null;
  actor_name: string;
  ip: string;
  user_agent: string;
  metadata: Record<string, unknown> | null;
};

export type ServiceAccount = {
  id: string;
  name: string;
  username: string;
  description: string;
  role: string;
  created_at: string;
  token_count: number;
  last_used_at: string | null;
};

export const api = {
  systemInfo: () => request<SystemInfo>("/api/v1/system/info"),
  oidcProviders: () => request<{ providers: OIDCProvider[] }>("/api/v1/auth/oidc/providers"),
  me: () => request<{ user: User }>("/api/v1/me"),
  register: (payload: { username: string; email: string; display_name?: string; password: string }) =>
    request<{ user: User }>("/api/v1/auth/register", { method: "POST", body: JSON.stringify(payload) }),
  login: (payload: { login: string; password: string }) =>
    request<{ user: User }>("/api/v1/auth/login", { method: "POST", body: JSON.stringify(payload) }),
  logout: () => request<{ status: string }>("/api/v1/auth/logout", { method: "POST", body: "{}" }),
  createToken: (payload: TokenInput) =>
    request<CreatedToken>("/api/v1/me/tokens", { method: "POST", body: JSON.stringify(payload) }),
  listTokens: (includeRevoked = false) =>
    request<{ tokens: ApiToken[] }>(`/api/v1/me/tokens${includeRevoked ? "?include_revoked=true" : ""}`),
  getToken: (id: string) => request<{ token: ApiToken }>(`/api/v1/me/tokens/${id}`),
  updateToken: (id: string, payload: { name: string; description: string }) =>
    request<{ token: ApiToken }>(`/api/v1/me/tokens/${id}`, { method: "PATCH", body: JSON.stringify(payload) }),
  rotateToken: (id: string, expiresAt?: string) =>
    request<CreatedToken>(`/api/v1/me/tokens/${id}/rotate`, {
      method: "POST",
      body: JSON.stringify(expiresAt ? { expires_at: expiresAt } : {}),
    }),
  revokeToken: (id: string) => request<{ status: string }>(`/api/v1/me/tokens/${id}`, { method: "DELETE" }),
  openapi: () => request<unknown>("/api/v1/openapi.json"),
  listPermissions: () => request<{ permissions: PermissionDefinition[] }>("/api/v1/access/permissions"),
  listSessions: () => request<{ sessions: SessionInfo[] }>("/api/v1/me/sessions"),
  revokeSession: (id: string) => request<{ status: string }>(`/api/v1/me/sessions/${id}`, { method: "DELETE" }),
  listIdentities: () => request<{ identities: LinkedIdentity[] }>("/api/v1/me/identities"),
  linkIdentity: (provider: string) =>
    request<{ authorize_url: string }>(`/api/v1/me/identities/${encodeURIComponent(provider)}`, { method: "POST" }),
  myActivity: () => request<{ events: AuditEvent[] }>("/api/v1/me/activity"),
  orgAudit: (orgID: string) => request<{ events: AuditEvent[] }>(`/api/v1/orgs/${orgID}/audit`),
  listServiceAccounts: (orgID: string) =>
    request<{ service_accounts: ServiceAccount[] }>(`/api/v1/orgs/${orgID}/service-accounts`),
  createServiceAccount: (orgID: string, payload: { name: string; description: string; role: string }) =>
    request<{ service_account: ServiceAccount }>(`/api/v1/orgs/${orgID}/service-accounts`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  deleteServiceAccount: (orgID: string, id: string) =>
    request<{ status: string }>(`/api/v1/orgs/${orgID}/service-accounts/${id}`, { method: "DELETE" }),
  listServiceAccountTokens: (orgID: string, id: string) =>
    request<{ tokens: ApiToken[] }>(`/api/v1/orgs/${orgID}/service-accounts/${id}/tokens`),
  createServiceAccountToken: (orgID: string, id: string, payload: Omit<TokenInput, "organization_ids">) =>
    request<CreatedToken>(`/api/v1/orgs/${orgID}/service-accounts/${id}/tokens`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  revokeServiceAccountToken: (orgID: string, id: string, tokenID: string) =>
    request<{ status: string }>(`/api/v1/orgs/${orgID}/service-accounts/${id}/tokens/${tokenID}`, { method: "DELETE" }),

  listOrgs: () => request<{ organizations: Organization[] }>("/api/v1/orgs"),
  createOrg: (payload: { slug: string; name: string; description?: string }) =>
    request<{ organization: Organization }>("/api/v1/orgs", { method: "POST", body: JSON.stringify(payload) }),
  listMembers: (orgID: string) => request<{ members: Member[] }>(`/api/v1/orgs/${orgID}/members`),
  addMember: (orgID: string, payload: { login: string; role: string }) =>
    request<{ status: string; user_id: string; role: string }>(`/api/v1/orgs/${orgID}/members`, { method: "POST", body: JSON.stringify(payload) }),

  removeMember: (orgID: string, userID: string) =>
    request<{ status: string }>(`/api/v1/orgs/${orgID}/members/${userID}`, { method: "DELETE" }),

  listProjects: (orgID: string) => request<{ projects: Project[] }>(`/api/v1/orgs/${orgID}/projects`),
  createProject: (orgID: string, payload: { slug: string; name: string; description?: string }) =>
    request<{ project: Project }>(`/api/v1/orgs/${orgID}/projects`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),

  listPipelines: (orgID: string, projectID: string) =>
    request<{ pipelines: Pipeline[] }>(`/api/v1/orgs/${orgID}/projects/${projectID}/pipelines`),
  upsertPipeline: (orgID: string, projectID: string, payload: { slug: string; yaml: string }) =>
    request<{ pipeline: Pipeline }>(`/api/v1/orgs/${orgID}/projects/${projectID}/pipelines`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  listRuns: (orgID: string, projectID: string) =>
    request<{ runs: PipelineRun[] }>(`/api/v1/orgs/${orgID}/projects/${projectID}/runs`),
  listOrgRuns: (orgID: string, limit = 100) => request<{ runs: OrgRun[] }>(`/api/v1/orgs/${orgID}/runs?limit=${limit}`),
  getOrgRun: (orgID: string, runID: string) => request<{ run: OrgRun }>(`/api/v1/orgs/${orgID}/runs/${runID}`),
  startRun: (orgID: string, projectID: string, pipelineID: string, at?: { git_ref?: string; git_sha?: string }) =>
    request<{ run: PipelineRun }>(`/api/v1/orgs/${orgID}/projects/${projectID}/pipelines/${pipelineID}/runs`, {
      method: "POST",
      body: JSON.stringify(at ?? {}),
    }),
  getRun: (orgID: string, projectID: string, runID: string) =>
    request<{ run: PipelineRun; jobs: Job[] }>(`/api/v1/orgs/${orgID}/projects/${projectID}/runs/${runID}`),
  cancelRun: (orgID: string, projectID: string, runID: string) =>
    request<{ status: string }>(`/api/v1/orgs/${orgID}/projects/${projectID}/runs/${runID}/cancel`, {
      method: "POST",
      body: "{}",
    }),
  jobLogs: (orgID: string, projectID: string, jobID: string, after?: number) =>
    request<{ logs: LogLine[]; has_more?: boolean }>(
      `/api/v1/orgs/${orgID}/projects/${projectID}/jobs/${jobID}/logs${
        typeof after === "number" && after > 0 ? `?after=${after}` : ""
      }`,
    ),

  listRunners: () => request<{ runners: Runner[]; server_version: string }>("/api/v1/runners"),
  runnerAction: (runnerID: string, action: RunnerAction) =>
    request<{ status: string }>(`/api/v1/runners/${runnerID}/actions`, { method: "POST", body: JSON.stringify({ action }) }),
  deleteRunner: (runnerID: string) =>
    request<{ status: string }>(`/api/v1/runners/${runnerID}`, { method: "DELETE" }),
  createRunnerRegToken: (payload?: { organization_id?: string; ttl?: string }) =>
    request<{ token: string; expires_at: string; curl_command?: string; api_url?: string }>(
      "/api/v1/runners/registration-tokens",
      {
        method: "POST",
        body: JSON.stringify(payload ?? {}),
      },
    ),
  createRunnerInstall: (payload?: {
    organization_id?: string;
    ttl?: string;
    name?: string;
    labels?: string;
    untrusted?: boolean;
  }) =>
    request<RunnerInstall>("/api/v1/runners/install-token", {
      method: "POST",
      body: JSON.stringify(payload ?? {}),
    }),

  listPackages: (orgID: string, projectID: string) =>
    request<{ repositories: PackageRepo[] }>(`/api/v1/orgs/${orgID}/projects/${projectID}/packages`),
  createPackageRepo: (orgID: string, projectID: string, payload: { name: string; format: string }) =>
    request<{ repository: PackageRepo }>(`/api/v1/orgs/${orgID}/projects/${projectID}/packages`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  setPackageRepoPublic: (orgID: string, projectID: string, repoID: string, isPublic: boolean) =>
    request<{ repository: PackageRepo }>(`/api/v1/orgs/${orgID}/projects/${projectID}/packages/${repoID}`, {
      method: "PATCH",
      body: JSON.stringify({ public: isPublic }),
    }),
  listPackageVersions: (orgID: string, projectID: string, repoID: string) =>
    request<{ versions: PackageVersion[] }>(
      `/api/v1/orgs/${orgID}/projects/${projectID}/packages/${repoID}/versions`,
    ),
  listOCI: (orgID: string, projectID: string) =>
    request<{ repositories: OCIRepo[] }>(`/api/v1/orgs/${orgID}/projects/${projectID}/oci`),
  listOCITags: (orgID: string, projectID: string, name: string) =>
    request<{ tags: string[] }>(`/api/v1/orgs/${orgID}/projects/${projectID}/oci/${encodeURIComponent(name)}/tags`),
  listOrgPackages: (orgID: string) =>
    request<{ repositories: OrgPackageRepo[] }>(`/api/v1/orgs/${orgID}/registry/packages`),
  listOrgOCI: (orgID: string) => request<{ repositories: OrgOCIRepo[] }>(`/api/v1/orgs/${orgID}/registry/oci`),
  listOrgArtifacts: (orgID: string) =>
    request<{ artifacts: OrgArtifact[] }>(`/api/v1/orgs/${orgID}/registry/artifacts`),

  listReleases: (orgID: string, projectID: string) =>
    request<{ releases: Release[] }>(`/api/v1/orgs/${orgID}/projects/${projectID}/releases`),
  createRelease: (orgID: string, projectID: string, payload: { version: string; title?: string; notes?: string; run_id?: string }) =>
    request<{ release: Release }>(`/api/v1/orgs/${orgID}/projects/${projectID}/releases`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  listEnvironments: (orgID: string, projectID: string) =>
    request<{ environments: Environment[] }>(`/api/v1/orgs/${orgID}/projects/${projectID}/environments`),
  createEnvironment: (orgID: string, projectID: string, payload: { slug: string; name: string; deploy_pipeline_slug?: string }) =>
    request<{ environment: Environment }>(`/api/v1/orgs/${orgID}/projects/${projectID}/environments`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  listDeployments: (orgID: string, projectID: string) =>
    request<{ deployments: Deployment[] }>(`/api/v1/orgs/${orgID}/projects/${projectID}/deployments`),
  createDeployment: (orgID: string, projectID: string, payload: { environment_id: string; release_id: string }) =>
    request<{ deployment: Deployment }>(`/api/v1/orgs/${orgID}/projects/${projectID}/deployments`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),

  listSecrets: (params?: { organization_id?: string; project_id?: string }) => {
    const q = new URLSearchParams();
    if (params?.organization_id) q.set("organization_id", params.organization_id);
    if (params?.project_id) q.set("project_id", params.project_id);
    const qs = q.toString();
    return request<{ secrets: SecretMeta[] }>(`/api/v1/secrets${qs ? `?${qs}` : ""}`);
  },
  createSecret: (payload: {
    name: string;
    value: string;
    organization_id?: string;
    project_id?: string;
    environment_id?: string;
  }) => request<{ secret: SecretMeta }>("/api/v1/secrets", { method: "POST", body: JSON.stringify(payload) }),

  listSCMProviders: () => request<{ providers: SCMProvider[] }>("/api/v1/scm/providers"),
  listSCMConnections: (orgID: string, projectID: string) =>
    request<{ connections: SCMConnection[] }>(`/api/v1/orgs/${orgID}/projects/${projectID}/scm/connections`),
  createSCMConnection: (
    orgID: string,
    projectID: string,
    payload: {
      provider: string;
      name: string;
      base_url?: string;
      repo_owner: string;
      repo_name: string;
      access_token?: string;
      bot_username?: string;
      pipeline_slug?: string;
    },
  ) =>
    request<{ connection: SCMConnection; webhook_url: string; webhook_secret: string }>(
      `/api/v1/orgs/${orgID}/projects/${projectID}/scm/connections`,
      { method: "POST", body: JSON.stringify(payload) },
    ),
  deleteSCMConnection: (orgID: string, projectID: string, connectionID: string) =>
    request<{ status: string }>(`/api/v1/orgs/${orgID}/projects/${projectID}/scm/connections/${connectionID}`, {
      method: "DELETE",
    }),
  rotateSCMWebhookSecret: (orgID: string, projectID: string, connectionID: string) =>
    request<{ webhook_url: string; webhook_secret: string }>(
      `/api/v1/orgs/${orgID}/projects/${projectID}/scm/connections/${connectionID}/webhook-secret`,
      { method: "POST" },
    ),
  listWebhookDeliveries: (orgID: string, projectID: string) =>
    request<{ deliveries: WebhookDelivery[] }>(`/api/v1/orgs/${orgID}/projects/${projectID}/webhooks/deliveries`),

  onboarding: () => request<OnboardingStatus>("/api/v1/onboarding"),
  githubAppStatus: () => request<GitHubAppStatus>("/api/v1/forge/github-app"),
  githubAppInstallURL: (orgID: string) => `/api/v1/orgs/${orgID}/forge/github-app/install`,
  listInstanceSettings: () => request<{ settings: InstanceSetting[] }>("/api/v1/settings/instance"),
  setInstanceSetting: (payload: { key: string; value: string; is_secret?: boolean }) =>
    request<{ status: string }>("/api/v1/settings/instance", { method: "PUT", body: JSON.stringify(payload) }),
  listAuthProviders: (purpose: "login" | "forge") =>
    request<{ providers: AuthProvider[]; callback_base: string }>(
      `/api/v1/settings/auth-providers?purpose=${purpose}`,
    ),
  upsertAuthProvider: (payload: AuthProviderInput) =>
    request<{ provider: AuthProvider }>("/api/v1/settings/auth-providers", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  deleteAuthProvider: (purpose: "login" | "forge", id: string) =>
    request<{ status: string }>(`/api/v1/settings/auth-providers/${id}?purpose=${purpose}`, { method: "DELETE" }),
  listUsers: () => request<{ users: User[] }>("/api/v1/settings/users"),
  getUser: (userID: string) => request<{ user: User }>(`/api/v1/settings/users/${userID}`),
  updateUser: (userID: string, payload: { username: string; email: string; display_name: string }) =>
    request<{ status: string }>(`/api/v1/settings/users/${userID}`, { method: "PUT", body: JSON.stringify(payload) }),
  setUserPassword: (userID: string, password: string) =>
    request<{ status: string }>(`/api/v1/settings/users/${userID}/password`, {
      method: "PUT",
      body: JSON.stringify({ password }),
    }),
  avatarURL: (userID: string, version = 0) => `/api/v1/users/${userID}/avatar${version > 0 ? `?v=${version}` : ""}`,
  uploadUserAvatar: (userID: string, file: File) =>
    request<{ status: string }>(`/api/v1/settings/users/${userID}/avatar`, {
      method: "PUT",
      body: file,
      headers: { "Content-Type": file.type },
    }),
  removeUserAvatar: (userID: string) =>
    request<{ status: string }>(`/api/v1/settings/users/${userID}/avatar`, { method: "DELETE" }),
  uploadMyAvatar: (file: File) =>
    request<{ status: string }>("/api/v1/me/avatar", {
      method: "PUT",
      body: file,
      headers: { "Content-Type": file.type },
    }),
  removeMyAvatar: () => request<{ status: string }>("/api/v1/me/avatar", { method: "DELETE" }),
  createUser: (payload: { username: string; email: string; display_name?: string; password: string; is_admin: boolean }) =>
    request<{ user: User }>("/api/v1/settings/users", { method: "POST", body: JSON.stringify(payload) }),
  setUserActive: (userID: string, isActive: boolean) =>
    request<{ status: string }>(`/api/v1/settings/users/${userID}/active`, {
      method: "PUT",
      body: JSON.stringify({ is_active: isActive }),
    }),
  listInstanceAdmins: () => request<{ users: InstanceUser[] }>("/api/v1/settings/admins"),
  setInstanceAdmin: (userID: string, isAdmin: boolean) =>
    request<{ status: string }>(`/api/v1/settings/admins/${userID}`, {
      method: "PUT",
      body: JSON.stringify({ is_admin: isAdmin }),
    }),
  listForgeOAuthProviders: () =>
    request<{ providers: ForgeOAuthProvider[] }>("/api/v1/forge/oauth/providers"),
  startForgeOAuth: (orgID: string, provider: string) =>
    request<{ authorize_url: string }>(`/api/v1/orgs/${orgID}/forge/oauth/${provider}/start`, { method: "POST" }),
  listForgeCredentials: (orgID: string) =>
    request<{ credentials: ForgeCredential[] }>(`/api/v1/orgs/${orgID}/forge/credentials`),
  createForgeCredential: (
    orgID: string,
    payload: { provider: string; kind?: string; name: string; base_url?: string; access_token: string },
  ) =>
    request<{ credential: ForgeCredential }>(`/api/v1/orgs/${orgID}/forge/credentials`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  deleteForgeCredential: (orgID: string, credentialID: string) =>
    request<{ status: string }>(`/api/v1/orgs/${orgID}/forge/credentials/${credentialID}`, { method: "DELETE" }),
  listRemoteOrgs: (orgID: string, credentialID: string) =>
    request<{ orgs: RemoteOrg[] }>(`/api/v1/orgs/${orgID}/forge/credentials/${credentialID}/remote-orgs`),
  listRemoteRepos: (
    orgID: string,
    credentialID: string,
    params: { org: string; q?: string; page?: number; limit?: number; include_archived?: boolean },
  ) => {
    const q = new URLSearchParams();
    q.set("org", params.org);
    if (params.q) q.set("q", params.q);
    if (params.page) q.set("page", String(params.page));
    if (params.limit) q.set("limit", String(params.limit));
    if (params.include_archived) q.set("include_archived", "1");
    return request<{ repos: RemoteRepo[] }>(
      `/api/v1/orgs/${orgID}/forge/credentials/${credentialID}/remote-repos?${q.toString()}`,
    );
  },
  startForgeImport: (
    orgID: string,
    payload: { credential_id: string; remote_org: string; repos: RemoteRepo[] },
  ) =>
    request<{ job: ForgeImportJob }>(`/api/v1/orgs/${orgID}/forge/imports`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  getForgeImport: (orgID: string, jobID: string) =>
    request<{ job: ForgeImportJob; items: ForgeImportJobItem[] }>(`/api/v1/orgs/${orgID}/forge/imports/${jobID}`),

  listNotifications: (unreadOnly?: boolean) =>
    request<{ notifications: AppNotification[]; unread_count: number }>(
      `/api/v1/notifications${unreadOnly ? "?unread=1" : ""}`,
    ),
  markNotificationRead: (id: string) =>
    request<{ status: string }>(`/api/v1/notifications/${id}/read`, { method: "POST", body: "{}" }),
  markAllNotificationsRead: () =>
    request<{ status: string }>("/api/v1/notifications/read-all", { method: "POST", body: "{}" }),

  listDiscord: (orgID: string, projectID?: string) => {
    const q = projectID ? `?project_id=${encodeURIComponent(projectID)}` : "";
    return request<{ integrations: DiscordIntegration[] }>(`/api/v1/orgs/${orgID}/discord${q}`);
  },
  createDiscord: (
    orgID: string,
    payload: {
      name: string;
      mode: string;
      webhook_url?: string;
      bot_token?: string;
      channel_id?: string;
      project_id?: string;
      notify_on?: string[];
    },
  ) =>
    request<{ integration: DiscordIntegration }>(`/api/v1/orgs/${orgID}/discord`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  deleteDiscord: (orgID: string, id: string) =>
    request<{ status: string }>(`/api/v1/orgs/${orgID}/discord/${id}`, { method: "DELETE" }),
  testDiscord: (orgID: string, id: string) =>
    request<{ status: string }>(`/api/v1/orgs/${orgID}/discord/${id}/test`, { method: "POST", body: "{}" }),
};

export type SCMProvider = {
  id: string;
  label: string;
  default_url: string;
  family: string;
  description: string;
};

export type SCMConnection = {
  id: string;
  organization_id: string;
  project_id: string;
  provider: string;
  name: string;
  base_url: string;
  repo_owner: string;
  repo_name: string;
  bot_username: string;
  pipeline_slug: string;
  enabled: boolean;
  has_token: boolean;
  has_webhook_secret: boolean;
  created_at: string;
};

export type OnboardingStep = {
  id: string;
  title: string;
  detail: string;
  done: boolean;
  optional: boolean;
  href: string;
  action: string;
};

export type OnboardingStatus = {
  steps: OnboardingStep[];
  remaining: number;
  complete: boolean;
  is_admin: boolean;
};

export type GitHubAppStatus = {
  configured: boolean;
  slug: string;
  app_id: string;
  has_key: boolean;
  client_id?: string;
  has_client_secret?: boolean;
  callback_url: string;
  webhook_url?: string;
  has_webhook_secret?: boolean;
};

export type InstanceSetting = {
  key: string;
  value: string;
  is_secret: boolean;
  has_value: boolean;
  updated_at: string;
};

export type AuthProvider = {
  id: string;
  purpose: "login" | "forge";
  name: string;
  kind: string;
  issuer: string;
  client_id: string;
  redirect_url: string;
  scopes: string[];
  enabled: boolean;
  has_client_secret: boolean;
  updated_at: string;
};

export type AuthProviderInput = {
  purpose: "login" | "forge";
  name: string;
  kind?: string;
  issuer?: string;
  client_id: string;
  client_secret?: string;
  redirect_url?: string;
  scopes?: string[];
  enabled: boolean;
};

export type InstanceUser = {
  id: string;
  username: string;
  email: string;
  is_admin: boolean;
};

export type ForgeOAuthProvider = {
  name: string;
  kind: string;
};

export type ForgeCredential = {
  id: string;
  organization_id: string;
  provider: string;
  kind: string;
  name: string;
  base_url: string;
  has_token: boolean;
  created_by?: string;
  created_at: string;
  updated_at: string;
};

export type RemoteOrg = {
  login: string;
  name: string;
  description?: string;
  avatar_url?: string;
};

export type RemoteRepo = {
  owner: string;
  name: string;
  full_name: string;
  description?: string;
  private: boolean;
  archived: boolean;
  html_url?: string;
  default_branch?: string;
};

export type ForgeImportJob = {
  id: string;
  organization_id: string;
  credential_id: string;
  remote_org: string;
  status: string;
  total_count: number;
  completed_count: number;
  created_count: number;
  skipped_count: number;
  failed_count: number;
  error_message?: string;
  created_at: string;
  updated_at: string;
};

export type ForgeImportJobItem = {
  id: string;
  job_id: string;
  repo_owner: string;
  repo_name: string;
  status: string;
  project_id?: string;
  connection_id?: string;
  error_message?: string;
};

export type WebhookDelivery = {
  id: string;
  connection_id?: string;
  provider: string;
  event_type: string;
  delivery_id: string;
  status: string;
  run_id?: string;
  error_message?: string;
  summary: string;
  created_at: string;
};

export type AppNotification = {
  organization_id?: string;
  id: string;
  kind: string;
  title: string;
  body: string;
  href: string;
  read_at?: string;
  created_at: string;
};

export type DiscordIntegration = {
  id: string;
  organization_id: string;
  project_id?: string;
  name: string;
  mode: string;
  channel_id?: string;
  notify_on: string[];
  enabled: boolean;
  has_webhook: boolean;
  has_bot_token: boolean;
  created_at: string;
};
