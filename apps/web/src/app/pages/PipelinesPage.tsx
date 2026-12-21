import { FormEvent, useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { Button, EmptyState, Icon, Panel, RunStatus, Select } from "@shipyard/ui";
import { DataTable } from "../components/DataTable";
import table from "../components/DataTable.module.css";
import { FormField, formStyles as form } from "../components/FormField";
import { ProjectChooser } from "../components/ProjectChooser";
import { PageHeader } from "../components/PageHeader";
import { TableSkeleton } from "../components/TableSkeleton";
import { useWorkspace } from "../context/WorkspaceContext";
import { api, Pipeline } from "../api";
import { defaultPipelineYAML, formatDuration, formatRef, formatTime, timeAgo } from "../lib/format";
import { usePageTitle } from "../lib/usePageTitle";
import styles from "./PipelinesPage.module.css";

type Editing = { existing: boolean; slug: string; source: string; drafts: Record<string, string> };

export function PipelinesPage() {
  usePageTitle("Pipelines");
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const query = params.get("q") ?? "";
  const ref = params.get("ref") ?? "";
  const { org, project, user, setError } = useWorkspace();
  const { data, isPending: loading, error, refetch } = useQuery({
    queryKey: ["pipelines", user.id, org?.id, project?.id],
    queryFn: () => Promise.all([api.listPipelines(org!.id, project!.id), api.listRuns(org!.id, project!.id)]),
    enabled: !!org && !!project,
  });
  const pipelines = data?.[0].pipelines ?? [];
  const runs = data?.[1].runs ?? [];
  const [editing, setEditing] = useState<Editing | null>(null);
  const [busy, setBusy] = useState(false);
  const [starting, setStarting] = useState("");

  useEffect(() => setEditing(null), [org?.id, project?.id]);

  const sources = [
    { value: "starter", label: "Hello world", yaml: defaultPipelineYAML },
    { value: "blank", label: "Blank YAML", yaml: "" },
    ...pipelines.map((p) => ({ value: p.id, label: `Copy ${p.slug}`, yaml: p.yaml_source })),
  ];
  const yaml = editing ? editing.drafts[editing.source] ?? sources.find((s) => s.value === editing.source)?.yaml ?? "" : "";
  const duplicate = !!editing && !editing.existing && pipelines.some((p) => p.slug === editing.slug);

  async function savePipeline(event: FormEvent) {
    event.preventDefault();
    if (!org || !project || !editing || duplicate) return;
    setBusy(true);
    try {
      await api.upsertPipeline(org.id, project.id, { slug: editing.slug, yaml });
      setEditing(null);
      await refetch();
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
  const refs = [...new Set(runs.map((r) => r.git_ref).filter((r): r is string => !!r))].sort();
  const search = query.trim().toLowerCase();
  const visible = runs.filter((run) => {
    if (ref && run.git_ref !== ref) return false;
    return !search || [slugByID[run.pipeline_id], `#${run.number}`, run.status, formatRef(run.git_ref), run.git_sha]
      .join(" ").toLowerCase().includes(search);
  });

  function filterRuns(key: string, value: string) {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value);
    else next.delete(key);
    setParams(next, { replace: true });
  }

  return (
    <div className={table.stack}>
      <PageHeader
        title="Pipelines"
        actions={
          project && !editing ? (
            <Button
              type="button"
              variant="primary"
              icon={<Icon name="add" />}
              disabled={loading || !!error || busy}
              onClick={() => setEditing({ existing: false, slug: "", source: "starter", drafts: {} })}
            >
              New pipeline
            </Button>
          ) : null
        }
      />

      {!org || !project ? (
        <ProjectChooser purpose="Pipelines" />
      ) : error && !editing ? (
        <EmptyState
          title="Could not load pipelines"
          description={error.message}
          action={<Button onClick={() => void refetch()}>Retry</Button>}
        />
      ) : editing ? (
        <Panel
          title={editing.existing ? `Edit ${editing.slug}` : "New pipeline"}
          description={editing.existing ? "Saving replaces the definition. Runs already started keep the jobs and steps they started with." : undefined}
        >
          <form className={`${form.row} ${styles.editor}`} onSubmit={savePipeline}>
            <FormField
              label="Name"
              htmlFor="pipeline-name"
              hint={duplicate ? (
                <span className={styles.conflict} id="pipeline-conflict" role="alert">That name is already in use.</span>
              ) : editing.existing ? undefined : "Lowercase letters, numbers and dashes."}
            >
              <input
                id="pipeline-name"
                className={`${table.input} mono`}
                value={editing.slug}
                onChange={(e) => setEditing({ ...editing, slug: e.target.value })}
                readOnly={editing.existing}
                autoFocus={!editing.existing}
                aria-invalid={duplicate || undefined}
                aria-describedby={duplicate ? "pipeline-conflict" : undefined}
                required
                pattern="[a-z0-9]([a-z0-9\-]{0,61}[a-z0-9])?"
              />
            </FormField>
            {!editing.existing ? (
              <FormField label="Start from" htmlFor="pipeline-source">
                <Select
                  id="pipeline-source"
                  label="Start from"
                  options={sources}
                  value={editing.source}
                  onChange={(source) => setEditing({ ...editing, source })}
                />
              </FormField>
            ) : null}
            <FormField label="Pipeline YAML" htmlFor="pipeline-yaml">
              <textarea
                id="pipeline-yaml"
                className={table.textarea}
                value={yaml}
                onChange={(e) => setEditing({ ...editing, drafts: { ...editing.drafts, [editing.source]: e.target.value } })}
                rows={16}
                spellCheck={false}
              />
            </FormField>
            <div className={styles.actions}>
              <Button type="button" variant="ghost" disabled={busy} onClick={() => setEditing(null)}>
                Cancel
              </Button>
              <Button type="submit" variant="primary" loading={busy} disabled={!editing.slug.trim() || !yaml.trim() || duplicate}>
                {editing.existing ? "Save changes" : "Create pipeline"}
              </Button>
            </div>
          </form>
        </Panel>
      ) : (
        <>
          <Panel title="Definitions" count={pipelines.length}>
            {loading ? (
              <TableSkeleton />
            ) : pipelines.length === 0 ? (
              <EmptyState title="No pipelines yet" description="Create one from YAML. Webhooks from connected repositories start it too." />
            ) : (
              <DataTable pageSize={4} stacked>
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
                          {p.name && p.name.toLowerCase() !== p.slug ? <span className={table.muted}> · {p.name}</span> : null}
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
                            <Button type="button" variant="ghost" size="compact" disabled={!!starting} onClick={() => setEditing({ existing: true, slug: p.slug, source: p.id, drafts: {} })}>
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

          <Panel
            title="Recent runs"
            count={visible.length === runs.length ? runs.length : `${visible.length} of ${runs.length}`}
            actions={!loading && runs.length ? (
              <div className={styles.filters}>
                <input
                  type="search"
                  className={table.input}
                  value={query}
                  onChange={(e) => filterRuns("q", e.target.value)}
                  placeholder="Search runs…"
                  aria-label="Search runs by pipeline, number, status, ref or commit"
                />
                {refs.length > 1 || ref ? (
                  <Select
                    label="Filter by branch or tag"
                    value={ref}
                    placeholder={formatRef(ref)}
                    onChange={(value) => filterRuns("ref", value)}
                    options={[
                      { value: "", label: "All refs" },
                      ...refs.map((value) => ({ value, label: value.startsWith("refs/tags/") ? `Tag · ${formatRef(value)}` : formatRef(value) })),
                    ]}
                  />
                ) : null}
              </div>
            ) : null}
          >
            {loading ? (
              <TableSkeleton />
            ) : runs.length === 0 ? (
              <EmptyState title="No runs yet" description="Run a pipeline above, or push to a connected repository." />
            ) : !visible.length ? (
              <EmptyState
                title="No matching runs"
                action={<Button variant="secondary" onClick={() => setParams({}, { replace: true })}>Clear filters</Button>}
              />
            ) : (
              <DataTable key={JSON.stringify([ref, query])}>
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
                  {visible.map((run) => (
                    <tr key={run.id} className={table.clickRow}>
                      <td className="mono">
                        <Link to={`/pipelines/runs/${run.id}`}>
                          {slugByID[run.pipeline_id] ?? "pipeline"} #{run.number}
                        </Link>
                        {run.git_ref ? <span className={styles.mobileRef} title={formatRef(run.git_ref)}>{formatRef(run.git_ref)}</span> : null}
                      </td>
                      <td>
                        <RunStatus status={run.status} />
                      </td>
                      <td className={`mono ${table.wide} ${styles.ref}`}>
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
