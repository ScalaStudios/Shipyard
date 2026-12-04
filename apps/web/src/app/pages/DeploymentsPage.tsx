import { FormEvent, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { Alert, Button, Dialog, EmptyState, HoldToConfirm, Icon, Panel, RunStatus, Select, Tag } from "@shipyard/ui";
import { DataTable } from "../components/DataTable";
import table from "../components/DataTable.module.css";
import { FormField, formStyles as form } from "../components/FormField";
import { ProjectChooser } from "../components/ProjectChooser";
import { PageHeader } from "../components/PageHeader";
import { TableSkeleton } from "../components/TableSkeleton";
import { useWorkspace } from "../context/WorkspaceContext";
import { api, Deployment, Environment, Release } from "../api";
import { errorText, formatTime, timeAgo } from "../lib/format";
import { usePageTitle } from "../lib/usePageTitle";
import styles from "./DeploymentsPage.module.css";

const ENV_KEY = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/;

function newestFirst(a: Release, b: Release) {
  return b.version.localeCompare(a.version, undefined, { numeric: true }) || (b.created_at ?? "").localeCompare(a.created_at ?? "");
}

export function DeploymentsPage() {
  usePageTitle("Deployments");
  const { org, project, setError } = useWorkspace();
  const [deployments, setDeployments] = useState<Deployment[]>([]);
  const [environments, setEnvironments] = useState<Environment[]>([]);
  const [releases, setReleases] = useState<Release[]>([]);
  const [adding, setAdding] = useState(false);
  const [envSlug, setEnvSlug] = useState("");
  const [envName, setEnvName] = useState("");
  const [deployPipelineSlug, setDeployPipelineSlug] = useState("");
  const [target, setTarget] = useState<Environment | null>(null);
  const [releaseID, setReleaseID] = useState("");
  const [deployError, setDeployError] = useState("");
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);

  const role = org?.role ?? "";
  const canDeploy = ["owner", "admin", "maintainer", "developer"].includes(role);
  const canDeployProtected = ["owner", "admin", "maintainer"].includes(role);

  async function refresh() {
    if (!org || !project) {
      setDeployments([]);
      setEnvironments([]);
      setReleases([]);
      setLoading(false);
      return;
    }
    try {
      const [d, e, r] = await Promise.all([
        api.listDeployments(org.id, project.id),
        api.listEnvironments(org.id, project.id),
        api.listReleases(org.id, project.id),
      ]);
      setDeployments(d.deployments ?? []);
      setEnvironments(e.environments ?? []);
      setReleases([...(r.releases ?? [])].sort(newestFirst));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    setLoading(true);
    void refresh().catch((err) => setError(err instanceof Error ? err.message : "failed to load deployments"));
  }, [org?.id, project?.id]);

  const releaseByID = Object.fromEntries(releases.map((r) => [r.id, r]));
  const envByID = Object.fromEntries(environments.map((e) => [e.id, e]));
  const latestByEnv = (envID: string) => deployments.find((d) => d.environment_id === envID);
  const currentByEnv = (envID: string) => deployments.find((d) => d.environment_id === envID && d.status === "succeeded");

  function openDeploy(env: Environment) {
    const current = currentByEnv(env.id)?.release_id;
    setTarget(env);
    setDeployError("");
    setReleaseID(releases[0] && releases[0].id !== current ? releases[0].id : "");
  }

  async function createEnv(event: FormEvent) {
    event.preventDefault();
    if (!org || !project) return;
    setBusy(true);
    try {
      await api.createEnvironment(org.id, project.id, { slug: envSlug, name: envName, deploy_pipeline_slug: deployPipelineSlug });
      setAdding(false);
      setEnvSlug("");
      setEnvName("");
      setDeployPipelineSlug("");
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to create environment");
    } finally {
      setBusy(false);
    }
  }

  async function deploy() {
    if (!org || !project || !target || !releaseID) return;
    setBusy(true);
    setDeployError("");
    try {
      await api.createDeployment(org.id, project.id, { environment_id: target.id, release_id: releaseID });
      setTarget(null);
      await refresh();
    } catch (err) {
      setDeployError(errorText(err, "The deployment could not be created."));
    } finally {
      setBusy(false);
    }
  }

  const current = target ? currentByEnv(target.id) : undefined;
  const candidate = releaseByID[releaseID];
  const blocked = !!target?.protected && !canDeployProtected;
  const currentIndex = releases.findIndex((r) => r.id === current?.release_id);
  const rollback = !!candidate && currentIndex >= 0 && releases.indexOf(candidate) > currentIndex;

  return (
    <div className={table.stack}>
      <PageHeader
        title="Deployments"
        description={project ? <>Promote releases of {project.name} into its environments.</> : "Promote releases into named environments."}
        actions={
          project && canDeploy && !adding ? (
            <Button type="button" variant="secondary" icon={<Icon name="add" />} onClick={() => setAdding(true)}>
              Add environment
            </Button>
          ) : null
        }
      />
      {!org || !project ? (
        <ProjectChooser purpose="Environments and deployments" />
      ) : (
        <>
          {adding ? (
            <Panel title="New environment">
              <form className={form.row} onSubmit={createEnv}>
                <FormField label="Key" htmlFor="env-key" hint="Lowercase letters, numbers and dashes. prod, production and live are protected.">
                  <input id="env-key" className={`${table.input} mono`} value={envSlug} onChange={(e) => setEnvSlug(e.target.value)} required pattern="[a-z0-9]([a-z0-9\-]{0,61}[a-z0-9])?" autoFocus />
                </FormField>
                <FormField label="Display name" htmlFor="env-name">
                  <input id="env-name" className={table.input} value={envName} onChange={(e) => setEnvName(e.target.value)} required />
                </FormField>
                <FormField label="Deploy pipeline" htmlFor="env-pipeline" hint="Optional. Runs on every deployment.">
                  <input id="env-pipeline" className={`${table.input} mono`} value={deployPipelineSlug} onChange={(e) => setDeployPipelineSlug(e.target.value)} />
                </FormField>
                <div className={form.action}>
                  <Button type="button" variant="ghost" onClick={() => setAdding(false)}>
                    Cancel
                  </Button>
                  <Button type="submit" variant="primary" loading={busy} disabled={!ENV_KEY.test(envSlug) || !envName.trim()}>
                    Add environment
                  </Button>
                </div>
              </form>
            </Panel>
          ) : null}

          <Panel title="Environments" count={environments.length}>
            {loading ? (
              <TableSkeleton />
            ) : environments.length === 0 ? (
              <EmptyState title="No environments yet" description="Add an environment, then deploy a release into it." />
            ) : (
              <DataTable>
                <thead>
                  <tr>
                    <th>Environment</th>
                    <th>Current release</th>
                    <th>Last deployment</th>
                    <th className={table.actionCol} />
                  </tr>
                </thead>
                <tbody>
                  {environments.map((e) => {
                    const live = currentByEnv(e.id);
                    const last = latestByEnv(e.id);
                    const locked = e.protected && !canDeployProtected;
                    return (
                      <tr key={e.id}>
                        <td>
                          <div className={styles.env}>
                            <span className={styles.envName}>{e.name}</span>
                            <span className={`mono ${styles.slug}`}>{e.slug}</span>
                            {e.protected ? (
                              <Tag icon="lock" tone="warning" title="Only owners, admins and maintainers can deploy here.">
                                Protected
                              </Tag>
                            ) : null}
                          </div>
                        </td>
                        <td className="mono">{live ? releaseByID[live.release_id]?.version ?? "Unknown release" : <span className={table.muted}>Nothing deployed</span>}</td>
                        <td>
                          {last ? (
                            <span className={styles.last} title={formatTime(last.created_at)}>
                              <RunStatus status={last.status} />
                              <span className={`${table.muted} ${table.nowrap}`}>
                                {releaseByID[last.release_id]?.version ?? ""} · {timeAgo(last.created_at)}
                              </span>
                            </span>
                          ) : (
                            <span className={table.muted}>Never</span>
                          )}
                        </td>
                        <td className={table.actionCol}>
                          {canDeploy ? (
                            <Button
                              type="button"
                              variant="secondary"
                              size="compact"
                              icon={locked ? <Icon name="lock" /> : undefined}
                              disabled={locked || releases.length === 0}
                              title={locked ? "Only owners, admins and maintainers can deploy to protected environments." : releases.length === 0 ? "Create a release first." : undefined}
                              onClick={() => openDeploy(e)}
                            >
                              Deploy…
                            </Button>
                          ) : null}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </DataTable>
            )}
            {!loading && environments.some((e) => e.protected) && !canDeployProtected ? (
              <p className={table.footnote}>
                <Icon name="lock" />
                Your {role || "current"} role can't deploy to protected environments. Ask an owner, admin or maintainer.
              </p>
            ) : null}
          </Panel>

          <Panel title="History" count={deployments.length}>
            {loading ? (
              <TableSkeleton />
            ) : deployments.length === 0 ? (
              <EmptyState title="No deployments yet" description="Deploy a release from an environment row above." />
            ) : (
              <DataTable>
                <thead>
                  <tr>
                    <th>Status</th>
                    <th>Environment</th>
                    <th>Release</th>
                    <th>When</th>
                  </tr>
                </thead>
                <tbody>
                  {deployments.map((d) => (
                    <tr key={d.id}>
                      <td>
                        <span className={styles.last}>
                          <RunStatus status={d.status} />
                          {d.run_id ? <Link to={`/pipelines/runs/${d.run_id}`}>View run</Link> : null}
                        </span>
                      </td>
                      <td>{envByID[d.environment_id]?.name ?? "Deleted environment"}</td>
                      <td className="mono">{releaseByID[d.release_id]?.version ?? "Deleted release"}</td>
                      <td className={`${table.muted} ${table.nowrap}`} title={formatTime(d.created_at)}>
                        {timeAgo(d.created_at)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </DataTable>
            )}
          </Panel>
        </>
      )}

      <Dialog
        open={!!target}
        onClose={() => setTarget(null)}
        title={target ? `Deploy to ${target.name}` : "Deploy"}
        description={
          target?.protected
            ? "This environment is protected. Owners, admins and maintainers can deploy here, and only releases built by a run with that authority."
            : "Starts a deployment of the chosen release. The environment's deploy pipeline runs if one is set."
        }
        actions={
          target ? (
            <>
              <Button type="button" variant="ghost" onClick={() => setTarget(null)}>
                Cancel
              </Button>
              {target.protected ? (
                <HoldToConfirm key={`${releaseID}${deployError}`} doneLabel="Deploying" disabled={busy || !candidate || blocked} onConfirm={() => void deploy()}>
                  Hold to deploy {candidate?.version ?? ""} to {target.name}
                </HoldToConfirm>
              ) : (
                <Button type="button" variant="primary" loading={busy} disabled={!candidate} onClick={() => void deploy()}>
                  Deploy {candidate?.version ?? ""} to {target.name}
                </Button>
              )}
            </>
          ) : null
        }
      >
        {target ? (
          <>
            <dl className={styles.context} data-protected={target.protected || undefined}>
              <dt>Environment</dt>
              <dd>
                {target.name} <span className={`mono ${styles.slug}`}>{target.slug}</span>
                {target.protected ? (
                  <Tag icon="lock" tone="warning">
                    Protected
                  </Tag>
                ) : null}
              </dd>
              <dt>Currently</dt>
              <dd className="mono">{current ? releaseByID[current.release_id]?.version ?? "Unknown release" : "Nothing deployed"}</dd>
            </dl>
            <FormField label="Release" htmlFor="deploy-release" hint={candidate?.title ? candidate.title : undefined}>
              <Select
                id="deploy-release"
                label="Release"
                placeholder={current ? "Up to date. Choose a release" : "Choose a release"}
                value={releaseID}
                onChange={(v) => {
                  setReleaseID(v);
                  setDeployError("");
                }}
                options={releases.map((r) => ({ value: r.id, label: r.id === current?.release_id ? `${r.version} (current)` : r.version }))}
              />
            </FormField>
            {rollback ? (
              <Alert tone="warning">
                This rolls {target.name} back from {releaseByID[current!.release_id]?.version} to {candidate.version}.
              </Alert>
            ) : null}
            {blocked ? (
              <Alert icon="lock">Your role can't deploy to protected environments.</Alert>
            ) : null}
            {deployError ? (
              <Alert>{deployError}</Alert>
            ) : null}
          </>
        ) : null}
      </Dialog>
    </div>
  );
}
