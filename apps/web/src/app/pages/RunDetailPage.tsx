import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { Button, EmptyState, Icon, Panel, RunStatus, Segmented } from "@shipyard/ui";
import table from "../components/DataTable.module.css";
import { isErrorLine, LogViewer } from "../components/logs/LogViewer";
import { RunGraph, RunJobList } from "../components/logs/RunGraph";
import { stripAnsi } from "../components/logs/ansi";
import { TableSkeleton } from "../components/TableSkeleton";
import { PageHeader } from "../components/PageHeader";
import { useWorkspace } from "../context/WorkspaceContext";
import { api, Job, LogLine, OrgRun, PipelineRun } from "../api";
import { formatDuration, formatRef, formatTime } from "../lib/format";
import { usePageTitle } from "../lib/usePageTitle";
import styles from "./RunDetailPage.module.css";

const ACTIVE_STATUSES = ["pending", "queued", "running"];
const LIVE_JOB = [...ACTIVE_STATUSES, "leased"];
const FAILED = ["failed", "error", "timed_out"];

function pickJob(list: Job[]) {
  return (list.find((j) => FAILED.includes(j.status)) ?? list.find((j) => LIVE_JOB.includes(j.status)) ?? list[0])?.id ?? null;
}

function readView(): "graph" | "list" {
  let saved: string | null = null;
  try {
    saved = localStorage.getItem("shipyard.run.view");
  } catch {
    saved = null;
  }
  if (saved === "graph" || saved === "list") return saved;
  return window.matchMedia("(max-width: 640px)").matches ? "list" : "graph";
}

export function RunDetailPage() {
  const { runId = "" } = useParams();
  const [params] = useSearchParams();
  const target = params.get("org");
  const { org, orgs, loading, setOrgID } = useWorkspace();
  const switching = target && target !== org?.id;
  const available = orgs.some((item) => item.id === target);

  useEffect(() => {
    if (target && switching && available) setOrgID(target);
  }, [target, switching, available, setOrgID]);

  if (loading || (switching && available)) return <TableSkeleton />;
  if (switching) return <EmptyState title="Organization unavailable" />;
  if (!org) return <EmptyState title="Select an organization" />;
  return <RunDetail key={`${org.id}:${runId}`} runId={runId} />;
}

function RunDetail({ runId }: { runId: string }) {
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const { org, setProjectID, setError } = useWorkspace();
  const [run, setRun] = useState<PipelineRun | null>(null);
  const [info, setInfo] = useState<OrgRun | null>(null);
  const [missing, setMissing] = useState(false);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [jobID, setJobID] = useState<string | null>(null);
  const [logs, setLogs] = useState<LogLine[]>([]);
  const [busy, setBusy] = useState(false);
  const [rerunning, setRerunning] = useState(false);
  const [view, setView] = useState<"graph" | "list">(readView);
  const [copied, setCopied] = useState(false);
  const jobRef = useRef<string | null>(null);
  const inFlight = useRef(false);
  const lastSeq = useRef(0);
  const wanted = useRef(params.get("job"));
  const [focusLine] = useState(() => Number(params.get("line")) || undefined);

  const runProjectID = info?.project_id ?? "";
  const active = !run || ACTIVE_STATUSES.includes(run.status);
  const pipelineLabel = info?.pipeline_name || info?.pipeline_slug || "Run";

  usePageTitle(run ? `${pipelineLabel} #${run.number}` : "Run");

  async function loadLogs(projectID: string, id: string, cancelled?: () => boolean) {
    if (!org) return;
    for (;;) {
      const res = await api.jobLogs(org.id, projectID, id, lastSeq.current);
      const lines = res.logs ?? [];
      if (cancelled?.() || jobRef.current !== id || lines.length === 0) return;
      lastSeq.current = lines.reduce((max, l) => (typeof l.seq === "number" && l.seq > max ? l.seq : max), lastSeq.current);
      setLogs((prev) => [...prev, ...lines]);
      if (!res.has_more) return;
    }
  }

  function selectJob(id: string | null) {
    jobRef.current = id;
    lastSeq.current = 0;
    setJobID(id);
    setLogs([]);
  }

  async function load(projectID: string, cancelled?: () => boolean) {
    if (!org || !projectID || !runId) return;
    inFlight.current = true;
    try {
      const detail = await api.getRun(org.id, projectID, runId);
      if (cancelled?.()) return;
      const list = detail.jobs ?? [];
      setRun(detail.run);
      setJobs(list);
      const byName = wanted.current ? list.find((j) => j.name === wanted.current)?.id : undefined;
      if (byName) wanted.current = null;
      const current = byName ?? (list.some((j) => j.id === jobRef.current) ? jobRef.current : pickJob(list));
      if (current !== jobRef.current) selectJob(current);
      if (current) await loadLogs(projectID, current, cancelled);
    } finally {
      inFlight.current = false;
    }
  }

  useEffect(() => {
    if (!org || !runId) return;
    let cancelled = false;
    selectJob(null);
    setRun(null);
    setInfo(null);
    setJobs([]);
    setMissing(false);
    void (async () => {
      let owner: OrgRun | null = null;
      try {
        owner = (await api.getOrgRun(org.id, runId)).run;
      } catch {
        owner = null;
      }
      if (cancelled) return;
      if (!owner?.project_id) {
        setMissing(true);
        return;
      }
      setInfo(owner);
      setProjectID(owner.project_id);
      await load(owner.project_id, () => cancelled).catch((err) => {
        if (!cancelled) setError(err instanceof Error ? err.message : "failed to load run");
      });
    })();
    return () => {
      cancelled = true;
    };
  }, [org?.id, runId]);

  useEffect(() => {
    if (!active || !runProjectID) return;
    let cancelled = false;
    const timer = window.setInterval(() => {
      if (inFlight.current) return;
      void load(runProjectID, () => cancelled).catch((err) => {
        if (!cancelled) setError(err instanceof Error ? err.message : "failed to load run");
      });
    }, 2500);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [org?.id, runProjectID, runId, active]);

  function updateParams(job: string, line?: number) {
    const next = new URLSearchParams(params);
    next.set("job", job);
    if (line) next.set("line", String(line));
    else next.delete("line");
    setParams(next, { replace: true });
  }

  async function openJob(id: string) {
    if (!org || !runProjectID) return;
    const picked = jobs.find((j) => j.id === id);
    if (picked) updateParams(picked.name);
    selectJob(id);
    try {
      await loadLogs(runProjectID, id);
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to load logs");
    }
  }

  async function cancel() {
    if (!org || !runProjectID || !run) return;
    setBusy(true);
    try {
      await api.cancelRun(org.id, runProjectID, run.id);
      await load(runProjectID);
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to cancel run");
    } finally {
      setBusy(false);
    }
  }

  async function rerun() {
    if (!org || !runProjectID || !run) return;
    setRerunning(true);
    try {
      const res = await api.startRun(org.id, runProjectID, run.pipeline_id, { git_ref: run.git_ref, git_sha: run.git_sha });
      navigate(`/pipelines/runs/${res.run.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to start run");
    } finally {
      setRerunning(false);
    }
  }

  async function copySha() {
    if (!run?.git_sha) return;
    try {
      await navigator.clipboard.writeText(run.git_sha);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
    } catch {
      setCopied(false);
    }
  }

  function changeView(next: "graph" | "list") {
    setView(next);
    try {
      localStorage.setItem("shipyard.run.view", next);
    } catch {
      return;
    }
  }

  const job = jobs.find((j) => j.id === jobID) ?? null;
  const failedJobs = jobs.filter((j) => FAILED.includes(j.status));
  const firstError = useMemo(() => {
    const index = logs.findIndex((l) => isErrorLine(stripAnsi(l.line ?? "")));
    return index < 0 ? null : { line: index + 1, text: stripAnsi(logs[index].line ?? "").trim() };
  }, [logs]);
  const [jump, setJump] = useState<{ job: string; line: number } | null>(null);
  const now = Date.now();

  if (!org) {
    return <EmptyState title="Select an organization" />;
  }

  const ref = formatRef(run?.git_ref);
  const showFailure = run && FAILED.includes(run.status);
  const failedSelected = job && FAILED.includes(job.status);

  return (
    <div className={table.stack}>
      <PageHeader
        title={run ? `${pipelineLabel} #${run.number}` : "Run"}
        status={run ? <RunStatus status={run.status} /> : null}
        description={
          run ? (
            <span className={styles.facts}>
              {info?.project_name ? <span>{info.project_name}</span> : null}
              {ref ? <span className={styles.mono}>{ref}</span> : null}
              {run.git_sha ? (
                <button type="button" className={styles.sha} onClick={() => void copySha()} title="Copy full commit SHA">
                  {run.git_sha.slice(0, 7)}
                  <Icon name={copied ? "success" : "copy"} size={12} />
                  <span className="sr-only">{copied ? "Copied" : "Copy commit SHA"}</span>
                </button>
              ) : null}
              <span>
                {run.trigger_type || "manual"}
                {info?.triggered_by ? ` by ${info.triggered_by}` : ""}
              </span>
              {run.started_at ? <span>{formatDuration(run.started_at, run.finished_at, now)}</span> : null}
              <span>{formatTime(run.started_at ?? run.created_at)}</span>
            </span>
          ) : undefined
        }
        actions={
          run ? (
            active ? (
              <Button variant="secondary" onClick={() => void cancel()} loading={busy}>
                Cancel run
              </Button>
            ) : (
              <Button variant="secondary" icon={<Icon name="rotate" />} onClick={() => void rerun()} loading={rerunning}>
                Re-run
              </Button>
            )
          ) : null
        }
      />

      {missing ? (
        <EmptyState title="Run not found" description="It is not in this organization, or you no longer have access to it." />
      ) : !run ? (
        <TableSkeleton />
      ) : (
        <>
          {showFailure ? (
            <div className={styles.failure} role="status">
              <Icon name="danger" size={16} />
              <div className={styles.failureText}>
                <strong>
                  {failedJobs.length
                    ? `${failedJobs.map((j) => j.name).join(", ")} failed`
                    : "Run failed"}
                </strong>
                {failedSelected && firstError ? (
                  <span className={styles.mono}>
                    line {firstError.line}: {firstError.text}
                  </span>
                ) : job?.error_message || run.error_message ? (
                  <span>{job?.error_message || run.error_message}</span>
                ) : null}
              </div>
              {failedSelected && firstError ? (
                <Button
                  variant="ghost"
                  size="compact"
                  onClick={() => {
                    setJump({ job: job.id, line: firstError.line });
                    updateParams(job.name, firstError.line);
                  }}
                >
                  Show line
                </Button>
              ) : null}
            </div>
          ) : null}
          <Panel
            title="Jobs"
            count={jobs.length}
            actions={
              jobs.length > 1 ? (
                <Segmented
                  label="Job view"
                  value={view}
                  onChange={changeView}
                  options={[
                    { value: "graph", label: "Graph" },
                    { value: "list", label: "List" },
                  ]}
                />
              ) : null
            }
          >
            {!jobs.length ? (
              <EmptyState title="No jobs yet" description="Jobs appear once the pipeline is planned." />
            ) : view === "graph" ? (
              <RunGraph jobs={jobs} selected={jobID} onSelect={(id) => void openJob(id)} now={now} />
            ) : (
              <RunJobList jobs={jobs} selected={jobID} onSelect={(id) => void openJob(id)} now={now} />
            )}
          </Panel>
          {job ? (
            <section className={styles.job} aria-labelledby="job-title">
              <div className={styles.jobHead}>
                <h2 id="job-title" className={styles.jobTitle}>
                  {job.name}
                </h2>
                <RunStatus status={job.status} />
                <span className={styles.jobMeta}>
                  {job.runner_name ? (
                    <>
                      ran on <Link to="/runners">{job.runner_name}</Link>
                    </>
                  ) : job.runner_labels?.length ? (
                    `waiting for ${job.runner_labels.join(", ")}`
                  ) : null}
                  {job.started_at ? ` · ${formatDuration(job.started_at, job.finished_at, now)}` : null}
                </span>
              </div>
              {job.error_message && !showFailure ? <div className={table.error}>{job.error_message}</div> : null}
              <LogViewer
                key={`${job.id}:${jump?.job === job.id ? jump.line : ""}`}
                lines={logs}
                fileName={`${pipelineLabel}-${run.number}-${job.name}.log`}
                live={LIVE_JOB.includes(job.status)}
                focusLine={jump?.job === job.id ? jump.line : wanted.current === null && params.get("job") === job.name ? focusLine : undefined}
                onLineLink={(line) => updateParams(job.name, line)}
              />
            </section>
          ) : null}
        </>
      )}
    </div>
  );
}
