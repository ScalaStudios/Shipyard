import { FormEvent, useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Button, EmptyState, Icon, Panel, RunStatus } from "@shipyard/ui";
import { DataTable } from "../components/DataTable";
import table from "../components/DataTable.module.css";
import { FormField, formStyles as form } from "../components/FormField";
import { ProjectChooser } from "../components/ProjectChooser";
import { PageHeader } from "../components/PageHeader";
import { TableSkeleton } from "../components/TableSkeleton";
import { useWorkspace } from "../context/WorkspaceContext";
import { api, Pipeline, PipelineRun } from "../api";
import { defaultPipelineYAML, formatDuration, formatRef, formatTime, timeAgo } from "../lib/format";
import { usePageTitle } from "../lib/usePageTitle";
import styles from "./PipelinesPage.module.css";

type Editing = { existing: boolean; slug: string; yaml: string };

export function PipelinesPage() {
  usePageTitle("Pipelines");
  const navigate = useNavigate();
  const { org, project, setError } = useWorkspace();
  const [pipelines, setPipelines] = useState<Pipeline[]>([]);
  const [runs, setRuns] = useState<PipelineRun[]>([]);
  const [editing, setEditing] = useState<Editing | null>(null);
  const [busy, setBusy] = useState(false);
  const [starting, setStarting] = useState("");
  const [loading, setLoading] = useState(true);

  async function refresh() {
    if (!org || !project) {
      setPipelines([]);
      setRuns([]);
      setLoading(false);
      return;
    }
    try {
      const [p, r] = await Promise.all([api.listPipelines(org.id, project.id), api.listRuns(org.id, project.id)]);
      setPipelines(p.pipelines ?? []);
      setRuns(r.runs ?? []);
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    setLoading(true);
    setEditing(null);
    void refresh().catch((err) => setError(err instanceof Error ? err.message : "failed to load pipelines"));
  }, [org?.id, project?.id]);

  async function savePipeline(event: FormEvent) {
    event.preventDefault();
    if (!org || !project || !editing) return;
    setBusy(true);
    try {
      await api.upsertPipeline(org.id, project.id, { slug: editing.slug, yaml: editing.yaml });
      setEditing(null);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to save pipeline");
    } finally {
      setBusy(false);
    }
  }

  async function runPipeline(pipeline: Pipeline) {
    if (!org || !project) return;
    setStarting(pipeline.id);
    try {
      const res = await api.startRun(org.id, project.id, pipeline.id);
      navigate(`/pipelines/runs/${res.run.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to start run");
      setStarting("");
    }
  }

  const slugByID = Object.fromEntries(pipelines.map((p) => [p.id, p.slug]));
  const lastRun = (id: string) => runs.find((r) => r.pipeline_id === id);

  return (
    <div className={table.stack}>
      <PageHeader
        title="Pipelines"
        description="Run a pipeline, then open the run to follow its jobs and logs."
        actions={
          project && !editing ? (
            <Button type="button" variant="primary" icon={<Icon name="add" />} onClick={() => setEditing({ existing: false, slug: "", yaml: defaultPipelineYAML })}>
              New pipeline
            </Button>
          ) : null
        }
      />

      {!org || !project ? (
        <ProjectChooser purpose="Pipelines" />
      ) : (
        <>
          {editing ? (
            <Panel
              title={editing.existing ? `Edit ${editing.slug}` : "New pipeline"}
              description={editing.existing ? "Saving replaces the definition. Runs already started keep the jobs and steps they started with." : undefined}
            >
              <form className={`${form.row} ${styles.editor}`} onSubmit={savePipeline}>
                <FormField label="Name" htmlFor="pipeline-name" hint={editing.existing ? undefined : "Lowercase letters, numbers and dashes."}>
                  <input
                    id="pipeline-name"
                    className={`${table.input} mono`}
                    value={editing.slug}
                    onChange={(e) => setEditing({ ...editing, slug: e.target.value })}
                    readOnly={editing.existing}
                    required
                    pattern="[a-z0-9]([a-z0-9\-]{0,61}[a-z0-9])?"
                  />
                </FormField>
                <FormField label="Pipeline YAML" htmlFor="pipeline-yaml">
                  <textarea
                    id="pipeline-yaml"
                    className={table.textarea}
                    value={editing.yaml}
                    onChange={(e) => setEditing({ ...editing, yaml: e.target.value })}
                    rows={16}
                    spellCheck={false}
                  />
                </FormField>
                <div className={styles.actions}>
                  <Button type="button" variant="ghost" onClick={() => setEditing(null)}>
                    Cancel
                  </Button>
                  <Button type="submit" variant="primary" loading={busy} disabled={!editing.slug.trim() || !editing.yaml.trim()}>
                    {editing.existing ? "Save changes" : "Create pipeline"}
                  </Button>
                </div>
              </form>
            </Panel>
          ) : null}

          <Panel title="Definitions" count={pipelines.length}>
            {loading ? (
              <TableSkeleton />
            ) : pipelines.length === 0 ? (
              <EmptyState title="No pipelines yet" description="Create one from YAML. Webhooks from connected repositories start it too." />
            ) : (
              <DataTable>
                <thead>
                  <tr>
                    <th>Pipeline</th>
                    <th>Last run</th>
                    <th className={table.actionCol} />
                  </tr>
                </thead>
                <tbody>
                  {pipelines.map((p) => {
                    const last = lastRun(p.id);
                    return (
                      <tr key={p.id}>
                        <td>
                          <span className="mono">{p.slug}</span>
                          {p.name && p.name !== p.slug ? <span className={table.muted}> · {p.name}</span> : null}
                        </td>
                        <td>
                          {last ? (
                            <span className={styles.last}>
                              <RunStatus status={last.status} />
                              <Link to={`/pipelines/runs/${last.id}`} className="mono">
                                #{last.number}
                              </Link>
                              <span className={`${table.muted} ${table.nowrap}`} title={formatTime(last.created_at)}>
                                {timeAgo(last.created_at)}
                              </span>
                            </span>
                          ) : (
                            <span className={table.muted}>Never run</span>
                          )}
                        </td>
                        <td className={table.actionCol}>
                          <div className={styles.actions}>
                            <Button type="button" variant="ghost" size="compact" disabled={!!starting} onClick={() => setEditing({ existing: true, slug: p.slug, yaml: p.yaml_source })}>
                              Edit
                            </Button>
                            <Button type="button" variant="secondary" size="compact" icon={<Icon name="play" />} loading={starting === p.id} disabled={!!starting} onClick={() => void runPipeline(p)}>
                              Run
                            </Button>
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </DataTable>
            )}
          </Panel>

          <Panel title="Runs" count={runs.length}>
            {loading ? (
              <TableSkeleton />
            ) : runs.length === 0 ? (
              <EmptyState title="No runs yet" description="Run a pipeline above, or push to a connected repository." />
            ) : (
              <DataTable>
                <thead>
                  <tr>
                    <th>Run</th>
                    <th>Status</th>
                    <th className={table.wide}>Ref</th>
                    <th className={table.wide}>Trigger</th>
                    <th className={table.wide}>Duration</th>
                    <th>When</th>
                  </tr>
                </thead>
                <tbody>
                  {runs.map((run) => (
                    <tr key={run.id} className={table.clickRow} onClick={() => navigate(`/pipelines/runs/${run.id}`)}>
                      <td className={`mono ${table.nowrap}`}>
                        <Link to={`/pipelines/runs/${run.id}`}>
                          {slugByID[run.pipeline_id] ?? "pipeline"} #{run.number}
                        </Link>
                      </td>
                      <td>
                        <RunStatus status={run.status} />
                      </td>
                      <td className={`mono ${table.wide}`}>
                        {formatRef(run.git_ref) || "—"}
                        {run.git_sha ? <span className={table.muted}> {run.git_sha.slice(0, 7)}</span> : null}
                      </td>
                      <td className={`${table.muted} ${table.wide}`}>{run.trigger_type ?? "manual"}</td>
                      <td className={`${table.muted} ${table.wide} ${table.nowrap}`}>{formatDuration(run.started_at, run.finished_at) || "—"}</td>
                      <td className={`${table.muted} ${table.nowrap}`} title={formatTime(run.created_at)}>
                        {timeAgo(run.created_at)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </DataTable>
            )}
          </Panel>
        </>
      )}
    </div>
  );
}
