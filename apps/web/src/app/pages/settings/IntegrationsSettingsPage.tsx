import { FormEvent, useEffect, useState } from "react";
import { Alert, Button, Dialog, EmptyState, HoldToConfirm, Icon, Menu, Panel, Select, Tag } from "@shipyard/ui";
import { DataTable } from "../../components/DataTable";
import table from "../../components/DataTable.module.css";
import { FormField, formStyles as form } from "../../components/FormField";
import { PageHeader } from "../../components/PageHeader";
import { ProjectChooser } from "../../components/ProjectChooser";
import { TableSkeleton } from "../../components/TableSkeleton";
import { useWorkspace } from "../../context/WorkspaceContext";
import { api, SCMConnection, SCMProvider } from "../../api";
import { errorText } from "../../lib/format";
import { usePageTitle } from "../../lib/usePageTitle";
import { SecretReveal } from "../account/tokens/SecretReveal";
import styles from "./IntegrationsSettingsPage.module.css";

const NAME = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/;

type Pending = { kind: "rotate" | "remove"; connection: SCMConnection };
type Revealed = { title: string; secret: string; url: string };

export function IntegrationsSettingsPage() {
  usePageTitle("Integrations");
  const { org, project, setError } = useWorkspace();
  const [providers, setProviders] = useState<SCMProvider[]>([]);
  const [connections, setConnections] = useState<SCMConnection[]>([]);
  const [loading, setLoading] = useState(true);
  const [creating, setCreating] = useState(false);
  const [provider, setProvider] = useState("forgejo");
  const [name, setName] = useState("main");
  const [baseURL, setBaseURL] = useState("");
  const [repoOwner, setRepoOwner] = useState("");
  const [repoName, setRepoName] = useState("");
  const [token, setToken] = useState("");
  const [bot, setBot] = useState("shipyard[bot]");
  const [pipelineSlug, setPipelineSlug] = useState("");
  const [revealed, setRevealed] = useState<Revealed | null>(null);
  const [pending, setPending] = useState<Pending | null>(null);
  const [pendingError, setPendingError] = useState("");
  const [busy, setBusy] = useState(false);

  const canManage = org?.role === "owner" || org?.role === "admin";

  async function refresh() {
    try {
      const p = await api.listSCMProviders();
      setProviders(p.providers ?? []);
      if (!org || !project) {
        setConnections([]);
        return;
      }
      const c = await api.listSCMConnections(org.id, project.id);
      setConnections(c.connections ?? []);
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    setLoading(true);
    setRevealed(null);
    void refresh().catch((err) => setError(err instanceof Error ? err.message : "failed to load integrations"));
  }, [org?.id, project?.id]);

  useEffect(() => {
    const info = providers.find((p) => p.id === provider);
    setBaseURL(info?.default_url ?? "");
  }, [provider, providers]);

  async function create(event: FormEvent) {
    event.preventDefault();
    if (!org || !project) return;
    setBusy(true);
    try {
      const res = await api.createSCMConnection(org.id, project.id, {
        provider,
        name,
        base_url: baseURL,
        repo_owner: repoOwner,
        repo_name: repoName,
        access_token: token,
        bot_username: bot,
        pipeline_slug: pipelineSlug,
      });
      setToken("");
      setCreating(false);
      setRevealed({ title: `Connected ${res.connection.repo_owner}/${res.connection.repo_name}`, secret: res.webhook_secret, url: res.webhook_url });
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to create connection");
    } finally {
      setBusy(false);
    }
  }

  async function confirmPending() {
    if (!org || !project || !pending) return;
    setBusy(true);
    setPendingError("");
    const { kind, connection } = pending;
    try {
      if (kind === "rotate") {
        const res = await api.rotateSCMWebhookSecret(org.id, project.id, connection.id);
        setRevealed({ title: `New webhook secret for ${connection.repo_owner}/${connection.repo_name}`, secret: res.webhook_secret, url: res.webhook_url });
      } else {
        await api.deleteSCMConnection(org.id, project.id, connection.id);
      }
      setPending(null);
      await refresh();
    } catch (err) {
      setPendingError(errorText(err, kind === "rotate" ? "The secret could not be rotated." : "The connection could not be removed."));
    } finally {
      setBusy(false);
    }
  }

  const providerLabel = (id: string) => providers.find((p) => p.id === id)?.label ?? id;
  const valid = NAME.test(name) && baseURL.trim() && repoOwner.trim() && repoName.trim();

  return (
    <div className={table.stack}>
      <PageHeader
        title="Integrations"
        description="Repository connections receive signed webhooks that start pipelines, and post build status back to pull requests."
        actions={
          project && canManage && !creating && !revealed ? (
            <Button type="button" variant="primary" icon={<Icon name="add" />} onClick={() => setCreating(true)}>
              New connection
            </Button>
          ) : null
        }
      />

      {!org || !project ? (
        <ProjectChooser purpose="Repository connections" />
      ) : (
        <>
          {revealed ? (
            <SecretReveal
              token={revealed.secret}
              title={revealed.title}
              description="Copy the webhook secret now. Shipyard shows it once. If it is lost, rotate it and update the forge."
              label="Webhook secret"
              doneLabel="I've added it to the forge"
              usage={
                <div className={styles.endpoint}>
                  <span>Paste both into the repository's webhook settings. Payload URL:</span>
                  <code>{revealed.url}</code>
                </div>
              }
              onDone={() => setRevealed(null)}
            />
          ) : null}

          {creating ? (
            <Panel title="New connection" description={<>Connects one repository to {project.name}. Shipyard generates the webhook secret.</>}>
              <form className={form.row} onSubmit={create}>
                <FormField label="Forge" htmlFor="scm-provider">
                  <Select id="scm-provider" label="Forge" value={provider} onChange={setProvider} options={providers.map((p) => ({ value: p.id, label: p.label }))} />
                </FormField>
                <FormField label="Base URL" htmlFor="scm-base">
                  <input id="scm-base" className={`${table.input} mono`} value={baseURL} onChange={(e) => setBaseURL(e.target.value)} required placeholder="https://git.example.com" />
                </FormField>
                <FormField label="Owner or group" htmlFor="scm-owner">
                  <input id="scm-owner" className={`${table.input} mono`} value={repoOwner} onChange={(e) => setRepoOwner(e.target.value)} required />
                </FormField>
                <FormField label="Repository" htmlFor="scm-repo">
                  <input id="scm-repo" className={`${table.input} mono`} value={repoName} onChange={(e) => setRepoName(e.target.value)} required />
                </FormField>
                <FormField label="Connection name" htmlFor="scm-name" hint="Lowercase letters, numbers and dashes.">
                  <input id="scm-name" className={`${table.input} mono`} value={name} onChange={(e) => setName(e.target.value)} required pattern="[a-z0-9]([a-z0-9\-]{0,61}[a-z0-9])?" />
                </FormField>
                <FormField label="Pipeline" htmlFor="scm-pipeline" hint="Optional. Without it, webhooks start the first pipeline by name.">
                  <input id="scm-pipeline" className={`${table.input} mono`} value={pipelineSlug} onChange={(e) => setPipelineSlug(e.target.value)} />
                </FormField>
                <FormField label="Bot access token" htmlFor="scm-token" hint="Optional. Used to post commit status and pull request comments.">
                  <input id="scm-token" className={table.input} type="password" autoComplete="off" value={token} onChange={(e) => setToken(e.target.value)} />
                </FormField>
                <FormField label="Bot username" htmlFor="scm-bot">
                  <input id="scm-bot" className={table.input} value={bot} onChange={(e) => setBot(e.target.value)} />
                </FormField>
                <div className={form.action}>
                  <Button type="button" variant="ghost" onClick={() => setCreating(false)}>
                    Cancel
                  </Button>
                  <Button type="submit" variant="primary" loading={busy} disabled={!valid}>
                    Create connection
                  </Button>
                </div>
              </form>
            </Panel>
          ) : null}

          <Panel title="Repository connections" count={connections.length}>
            {loading ? (
              <TableSkeleton />
            ) : connections.length === 0 ? (
              <EmptyState
                title="No connections"
                description={canManage ? "Connect a repository so pushes and pull requests start pipelines." : "An organization owner or admin can connect a repository."}
              />
            ) : (
              <DataTable>
                <thead>
                  <tr>
                    <th>Repository</th>
                    <th>Forge</th>
                    <th>Connection</th>
                    <th>Bot</th>
                    <th>Webhook secret</th>
                    {canManage ? <th className={table.actionCol} /> : null}
                  </tr>
                </thead>
                <tbody>
                  {connections.map((c) => (
                    <tr key={c.id}>
                      <td className="mono">
                        {c.repo_owner}/{c.repo_name}
                      </td>
                      <td>{providerLabel(c.provider)}</td>
                      <td className={`mono ${table.muted}`}>{c.name}</td>
                      <td>
                        <span className={styles.bot}>
                          {c.bot_username || "—"}
                          {c.has_token ? null : <Tag title="Without a token Shipyard can't post status back.">No token</Tag>}
                        </span>
                      </td>
                      <td>
                        {c.has_webhook_secret ? (
                          <span className={styles.state}>
                            <Icon name="lock" /> Set
                          </span>
                        ) : (
                          <span className={`${styles.state} ${styles.missing}`}>
                            <Icon name="warning" /> Missing
                          </span>
                        )}
                      </td>
                      {canManage ? (
                        <td className={table.actionCol}>
                          <Menu
                            label={`Actions for ${c.repo_owner}/${c.repo_name}`}
                            placement="bottom-end"
                            triggerClassName={table.rowMenu}
                            trigger={<Icon name="more" />}
                            items={[
                              { id: "rotate", label: "Rotate webhook secret…", icon: <Icon name="rotate" />, onSelect: () => { setPendingError(""); setPending({ kind: "rotate", connection: c }); } },
                              { id: "remove", label: "Remove connection…", icon: <Icon name="trash" />, danger: true, onSelect: () => { setPendingError(""); setPending({ kind: "remove", connection: c }); } },
                            ]}
                          />
                        </td>
                      ) : null}
                    </tr>
                  ))}
                </tbody>
              </DataTable>
            )}
            {!canManage ? (
              <p className={table.footnote}>
                <Icon name="lock" />
                Only organization owners and admins can add, rotate or remove connections.
              </p>
            ) : null}
          </Panel>
          {providers.length ? <p className={styles.supported}>Supported forges: {providers.map((p) => p.label).join(", ")}.</p> : null}
        </>
      )}

      <Dialog
        open={!!pending}
        onClose={() => setPending(null)}
        title={pending?.kind === "rotate" ? "Rotate webhook secret?" : "Remove connection?"}
        description={
          pending
            ? pending.kind === "rotate"
              ? `Deliveries signed with the current secret are rejected from now on, until ${pending.connection.repo_owner}/${pending.connection.repo_name}'s webhook uses the new one.`
              : `Pushes and pull requests in ${pending.connection.repo_owner}/${pending.connection.repo_name} stop starting pipelines, and its stored bot token is deleted.`
            : undefined
        }
        actions={
          pending ? (
            <>
              <Button type="button" variant="ghost" onClick={() => setPending(null)}>
                Cancel
              </Button>
              {pending.kind === "rotate" ? (
                <Button type="button" variant="primary" loading={busy} onClick={() => void confirmPending()}>
                  Rotate secret
                </Button>
              ) : (
                <HoldToConfirm doneLabel="Removed" disabled={busy} onConfirm={() => void confirmPending()}>
                  Hold to remove
                </HoldToConfirm>
              )}
            </>
          ) : null
        }
      >
        {pendingError ? <Alert>{pendingError}</Alert> : null}
      </Dialog>
    </div>
  );
}
