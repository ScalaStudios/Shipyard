import { FormEvent, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { Button, EmptyState, HoldToConfirm, Icon, Menu, Panel, StatusBadge, Tag, type Status } from "@shipyard/ui";
import { DataTable } from "../components/DataTable";
import table from "../components/DataTable.module.css";
import { FormField, formStyles as form } from "../components/FormField";
import { PageHeader } from "../components/PageHeader";
import { TableSkeleton } from "../components/TableSkeleton";
import { useWorkspace } from "../context/WorkspaceContext";
import { api, Runner, RunnerAction, RunnerInstall } from "../api";
import { formatTime, heartbeatAgeMs, isRunnerAlive } from "../lib/format";
import { usePageTitle } from "../lib/usePageTitle";
import styles from "./RunnersPage.module.css";

function formatAge(ms: number | null): string {
  if (ms == null) return "Never";
  if (ms < 1_500) return "just now";
  if (ms < 60_000) return `${Math.round(ms / 1000)}s ago`;
  if (ms < 3_600_000) return `${Math.round(ms / 60_000)}m ago`;
  return `${Math.round(ms / 3_600_000)}h ago`;
}

function runnerState(runner: Runner, now: number): [Status, string] {
  if (!isRunnerAlive(runner, now)) return ["danger", "Offline"];
  if (runner.drained) return ["warning", "Draining"];
  return ["success", runner.status === "busy" ? "Online · busy" : "Online · idle"];
}

export function RunnersPage() {
  usePageTitle("Runners");
  const { user, org, setError } = useWorkspace();
  const [runners, setRunners] = useState<Runner[]>([]);
  const [serverVersion, setServerVersion] = useState("");
  const [adding, setAdding] = useState(false);
  const [install, setInstall] = useState<RunnerInstall | null>(null);
  const [name, setName] = useState("runner-1");
  const [labels, setLabels] = useState("linux");
  const [untrusted, setUntrusted] = useState(false);
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState("");
  const [now, setNow] = useState(() => Date.now());
  const [loading, setLoading] = useState(true);

  const canAdd = user.is_admin || org?.role === "owner" || org?.role === "admin";

  async function refresh() {
    try {
      const res = await api.listRunners();
      setRunners(res.runners ?? []);
      setServerVersion(res.server_version ?? "");
      setNow(Date.now());
    } finally {
      setLoading(false);
    }
  }

  const canManage = (r: Runner) => user.is_admin || (canAdd && !!r.organization_id && r.organization_id === org?.id);
  const outdated = (r: Runner) => serverVersion !== "" && serverVersion !== "dev" && r.version !== serverVersion;

  async function act(runner: Runner, action: RunnerAction) {
    try {
      await api.runnerAction(runner.id, action);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : `failed to ${action} runner`);
    }
  }

  async function removeRunner(runner: Runner) {
    try {
      await api.deleteRunner(runner.id);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to remove runner");
    }
  }

  useEffect(() => {
    void refresh().catch((err) => setError(err instanceof Error ? err.message : "failed to load runners"));
    const poll = window.setInterval(() => void refresh().catch(() => undefined), 4000);
    const tick = window.setInterval(() => setNow(Date.now()), 1000);
    return () => {
      window.clearInterval(poll);
      window.clearInterval(tick);
    };
  }, [setError]);

  async function createInstall(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setCopied("");
    try {
      const res = await api.createRunnerInstall({ organization_id: org?.id, name, labels, untrusted, ttl: "24h" });
      setInstall(res);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to create install token");
    } finally {
      setBusy(false);
    }
  }

  async function copy(text: string, key: string) {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(key);
      window.setTimeout(() => setCopied(""), 2000);
    } catch {
      setError("Clipboard access was blocked. Select the command and copy it manually.");
    }
  }

  function closeAdd() {
    setAdding(false);
    setInstall(null);
    setUntrusted(false);
  }

  return (
    <div className={table.stack}>
      <PageHeader
        title="Runners"
        description="Machines that pick up pipeline jobs. A runner is online while it sends heartbeats."
        actions={
          canAdd && !adding ? (
            <Button type="button" variant="primary" icon={<Icon name="add" />} onClick={() => setAdding(true)}>
              Add runner
            </Button>
          ) : null
        }
      />

      {adding ? (
        <Panel
          title="Add a runner"
          description="Generates a single-use registration token valid for 24 hours, and the command that installs the runner with it."
          actions={
            <Button type="button" variant="ghost" onClick={closeAdd}>
              {install ? "Done" : "Cancel"}
            </Button>
          }
        >
          <form className={form.row} onSubmit={(e) => void createInstall(e)}>
            <FormField label="Runner name" htmlFor="runner-name">
              <input id="runner-name" className={`${table.input} mono`} value={name} onChange={(e) => setName(e.target.value)} required />
            </FormField>
            <FormField label="Labels" htmlFor="runner-labels" hint="Comma-separated, matched against each job's runner requirements.">
              <input id="runner-labels" className={`${table.input} mono`} value={labels} onChange={(e) => setLabels(e.target.value)} />
            </FormField>
            <div className={styles.trust}>
              <label className={styles.check}>
                <input type="checkbox" checked={untrusted} onChange={(e) => setUntrusted(e.target.checked)} aria-describedby="runner-untrusted-hint" />
                Untrusted: runs fork pull requests only
              </label>
              <p id="runner-untrusted-hint" className={form.hint}>
                Fork pull request jobs wait for a runner from this pool. Trusted runners never run them.
              </p>
            </div>
            <div className={form.action}>
              <Button type="submit" variant="primary" loading={busy} disabled={!name.trim()}>
                Generate install command
              </Button>
            </div>
          </form>

          {install ? (
            <div className={styles.install}>
              <div className={styles.meta}>
                <span>
                  Token expires <strong>{formatTime(install.expires_at)}</strong>
                </span>
                <span className="mono">{install.api_url}</span>
                {untrusted ? (
                  <Tag icon="lock" tone="warning">
                    Untrusted pool
                  </Tag>
                ) : null}
              </div>

              <div className={styles.block}>
                <div className={styles.blockHead}>
                  <strong>Auto install</strong>
                  <Button variant="secondary" size="compact" icon={<Icon name={copied === "curl" ? "success" : "copy"} />} onClick={() => void copy(install.curl_command, "curl")}>
                    {copied === "curl" ? "Copied" : "Copy"}
                  </Button>
                </div>
                <p className={styles.hint}>Run on the target host. Uses Docker when available, otherwise the Go binary with a systemd unit.</p>
                <pre className={styles.code}>{install.curl_command}</pre>
              </div>

              <div className={styles.block}>
                <div className={styles.blockHead}>
                  <strong>Docker only</strong>
                  <Button variant="secondary" size="compact" icon={<Icon name={copied === "docker" ? "success" : "copy"} />} onClick={() => void copy(install.docker_command, "docker")}>
                    {copied === "docker" ? "Copied" : "Copy"}
                  </Button>
                </div>
                <pre className={styles.code}>{install.docker_command}</pre>
              </div>

              <div className={styles.block}>
                <div className={styles.blockHead}>
                  <strong>Manual environment</strong>
                  <Button variant="secondary" size="compact" icon={<Icon name={copied === "manual" ? "success" : "copy"} />} onClick={() => void copy(install.manual_env, "manual")}>
                    {copied === "manual" ? "Copied" : "Copy"}
                  </Button>
                </div>
                <pre className={styles.code}>{install.manual_env}</pre>
              </div>
            </div>
          ) : null}
        </Panel>
      ) : null}

      <Panel title="Fleet" count={runners.length}>
        {loading ? (
          <TableSkeleton />
        ) : runners.length === 0 ? (
          <EmptyState
            title="No runners registered"
            description={canAdd ? "Add one. It appears here after its first heartbeat." : "An organization owner or admin can add one."}
          />
        ) : (
          <DataTable stacked>
            <thead>
              <tr>
                <th>Runner</th>
                <th>Status</th>
                <th>Version</th>
                <th>Current job</th>
                <th>Pool</th>
                <th className={table.wide}>Labels</th>
                <th>Last seen</th>
                {runners.some(canManage) ? <th className={table.actionCol} /> : null}
              </tr>
            </thead>
            <tbody>
              {runners.map((r) => {
                const [tone, label] = runnerState(r, now);
                return (
                  <tr key={r.id}>
                    <td className={styles.name}>{r.name}</td>
                    <td>
                      <StatusBadge status={tone}>{label}</StatusBadge>
                    </td>
                    <td data-label="Version">
                      <span className={styles.version}>
                        <span className="mono">{r.version || "unknown"}</span>
                        {r.requested_action ? (
                          <span className={table.muted}>{r.requested_action === "update" ? "Update queued" : "Restart queued"}</span>
                        ) : outdated(r) ? (
                          <Tag tone="warning" title={`The server runs ${serverVersion}.`}>
                            Outdated
                          </Tag>
                        ) : null}
                      </span>
                    </td>
                    <td data-label="Current job">
                      {r.current_job ? (
                        <Link className={table.nowrap} to={`/pipelines/runs/${r.current_job.run_id}`}>
                          {r.current_job.project_name} #{r.current_job.run_number} · {r.current_job.name}
                        </Link>
                      ) : (
                        <span className={table.muted}>None</span>
                      )}
                    </td>
                    <td data-label="Pool">
                      {r.untrusted ? (
                        <Tag icon="lock" tone="warning" title="Runs fork pull requests only.">
                          Untrusted
                        </Tag>
                      ) : (
                        <span className={table.muted}>Trusted</span>
                      )}
                    </td>
                    <td className={`mono ${table.muted} ${table.wide}`}>{(r.labels ?? []).join(", ") || "None"}</td>
                    <td data-label="Last seen" className={styles.seen} title={r.last_heartbeat_at ? formatTime(r.last_heartbeat_at) : "No heartbeat yet"}>
                      {formatAge(heartbeatAgeMs(r.last_heartbeat_at, now))}
                    </td>
                    {runners.some(canManage) ? (
                      <td className={table.actionCol}>
                        {!canManage(r) ? null : label === "Offline" && user.is_admin ? (
                          <HoldToConfirm size="sm" doneLabel="Removed" onConfirm={() => void removeRunner(r)}>
                            Hold to remove
                          </HoldToConfirm>
                        ) : (
                          <Menu
                            label={`Actions for ${r.name}`}
                            placement="bottom-end"
                            triggerClassName={table.rowMenu}
                            trigger={<Icon name="more" />}
                            items={[
                              ...(r.version
                                ? [
                                    { id: "update", label: "Update", icon: <Icon name="download" />, hint: r.current_job ? "After this job" : undefined, onSelect: () => void act(r, "update") },
                                    { id: "restart", label: "Restart", icon: <Icon name="rotate" />, hint: r.current_job ? "After this job" : undefined, onSelect: () => void act(r, "restart") },
                                  ]
                                : [{ type: "label" as const, id: "legacy", label: "Reinstall once to enable updates" }]),
                              r.drained
                                ? { id: "resume", label: "Resume", icon: <Icon name="play" />, onSelect: () => void act(r, "resume") }
                                : { id: "drain", label: "Drain", icon: <Icon name="pause" />, hint: "No new jobs", onSelect: () => void act(r, "drain") },
                            ]}
                          />
                        )}
                      </td>
                    ) : null}
                  </tr>
                );
              })}
            </tbody>
          </DataTable>
        )}
      </Panel>
    </div>
  );
}
