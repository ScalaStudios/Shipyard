import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { Button, EmptyState, Icon, RunStatus, Segmented } from "@shipyard/ui";
import { isErrorLine, LogViewer } from "../components/logs/LogViewer";
import { isFailure, isLive, primaryJob, RunGraph, RunJobList, stages } from "../components/logs/RunGraph";
import { stripAnsi } from "../components/logs/ansi";
import { TableSkeleton } from "../components/TableSkeleton";
import { PageHeader } from "../components/PageHeader";
import { useWorkspace } from "../context/WorkspaceContext";
import { api, Job, LogLine, OrgRun, PipelineRun } from "../api";
import { formatDuration, formatRef, formatTime } from "../lib/format";
import { usePageTitle } from "../lib/usePageTitle";
import styles from "./RunDetailPage.module.css";

const ACTIVE_STATUSES = ["pending", "queued", "running"];
function readView(): "graph" | "list" {
  let saved: string | null = null;
  try {
    saved = localStorage.getItem("shipyard.run.view");
  } catch {
    saved = null;
  }
  if (saved === "graph" || saved === "list") return saved;
  return "graph";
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
  const [busy, setBusy] = useState(false);
  const [rerunning, setRerunning] = useState(false);
  const [view, setView] = useState<"graph" | "list">(readView);
  const [copied, setCopied] = useState(false);
  const inFlight = useRef(false);
  const selectedName = params.get("job");
  const lineNumber = Number(params.get("line"));
  const focusLine = Number.isSafeInteger(lineNumber) && lineNumber > 0 ? lineNumber : undefined;

  const runProjectID = info?.project_id ?? "";
  const active = !run || ACTIVE_STATUSES.includes(run.status);
  const pipelineLabel = info?.pipeline_name || info?.pipeline_slug || "Run";

  usePageTitle(run ? `${pipelineLabel} #${run.number}` : "Run");

  const groups = useMemo(() => stages(jobs), [jobs]);
  const ordered = useMemo(() => groups.flat(), [groups]);
  const job = ordered.find((item) => item.name === selectedName) ?? primaryJob(ordered);

  async function load(projectID: string, cancelled?: () => boolean) {
    if (!org || !projectID || !runId) return;
    inFlight.current = true;
    try {
      const detail = await api.getRun(org.id, projectID, runId);
      if (cancelled?.()) return;
      setRun(detail.run);
      setJobs(detail.jobs ?? []);
    } finally {
      inFlight.current = false;
    }
  }

  useEffect(() => {
    if (!org || !runId) return;
    let cancelled = false;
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

  function jobSearch(name: string, line?: number) {
    const next = new URLSearchParams(params);
    if (org) next.set("org", org.id);
    next.set("job", name);
    if (line) next.set("line", String(line));
    else next.delete("line");
    return next;
  }

  function openJob(id: string) {
    const picked = jobs.find((item) => item.id === id);
    if (picked) setParams(jobSearch(picked.name), { replace: true });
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

  const failedJobs = ordered.filter(isFailure);
  const finished = jobs.filter((item) => !isLive(item)).length;
  const group = groups.find((items) => items.includes(job)) ?? [];
  const rail = view === "list" ? ordered : group;
  const showRail = rail.length > 1;
  const now = Date.now();

  if (!org) {
    return <EmptyState title="Select an organization" />;
  }

  const ref = formatRef(run?.git_ref);
  const live = job && isLive(job);

  return (
    <div className={styles.page}>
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
      ) : job ? (
        <div className={styles.workspace}>
          <div className={styles.summary}>
            <h2>Jobs</h2>
            <span>{finished} of {jobs.length} finished</span>
            {failedJobs.length ? (
              <button type="button" className={styles.failedCount} onClick={() => openJob(failedJobs[0].id)}>
                <Icon name="failure" /> {failedJobs.length} failed
              </button>
            ) : null}
            {groups.length > 1 ? (
              <Segmented
                label="Job view"
                value={view}
                onChange={changeView}
                options={[
                  { value: "graph", label: "Graph" },
                  { value: "list", label: "List" },
                ]}
              />
            ) : null}
          </div>
          {view === "graph" && groups.length > 1 ? (
            <RunGraph groups={groups} selected={job.id} onSelect={openJob} now={now} />
          ) : null}
          <div className={styles.inspector} data-rail={showRail || undefined}>
            {showRail ? (
              <RunJobList key={view === "list" ? "list" : group[0].id} jobs={rail} selected={job.id} onSelect={openJob} now={now} />
            ) : null}
            <section className={styles.job} aria-labelledby="job-title">
              <div className={styles.jobHead}>
                <h2 id="job-title">{job.name}</h2>
                <RunStatus status={job.status} />
                {job.started_at ? <span>{formatDuration(job.started_at, job.finished_at, now)}</span> : null}
                {job.runner_name ? (
                  <Link to="/runners"><Icon name="runners" />{job.runner_name}</Link>
                ) : live && job.runner_labels?.length ? (
                  <span>Waiting for {job.runner_labels.join(", ")}</span>
                ) : null}
              </div>
              {job.needs?.length ? (
                <details key={job.id} className={styles.needs}>
                  <summary>Depends on {job.needs.length === 1 ? job.needs[0] : `${job.needs.length} jobs`}</summary>
                  {ordered.filter((item) => job.needs?.includes(item.name)).map((item) => (
                    <button type="button" key={item.id} onClick={() => openJob(item.id)}>
                      <RunStatus status={item.status} label={item.name} />
                    </button>
                  ))}
                </details>
              ) : null}
              <JobConsole
                key={job.id}
                job={job}
                orgID={org.id}
                projectID={runProjectID}
                runError={failedJobs.length === 0 ? run.error_message : undefined}
                fileName={`${pipelineLabel}-${run.number}-${job.name}.log`}
                focusLine={job.name === selectedName ? focusLine : undefined}
                lineHref={(line) => `?${jobSearch(job.name, line)}`}
                onLineLink={(line) => setParams(jobSearch(job.name, line), { replace: true })}
              />
            </section>
          </div>
        </div>
      ) : (
        <EmptyState title="No jobs yet" description={run.error_message || "Jobs appear once the pipeline is planned."} />
      )}
    </div>
  );
}

function JobConsole({ job, orgID, projectID, runError, fileName, focusLine, lineHref, onLineLink }: {
  job: Job;
  orgID: string;
  projectID: string;
  runError?: string;
  fileName: string;
  focusLine?: number;
  lineHref: (line: number) => string;
  onLineLink: (line: number) => void;
}) {
  const live = isLive(job);
  const [logs, setLogs] = useState<LogLine[]>([]);
  const [logError, setLogError] = useState("");
  const [logLoading, setLogLoading] = useState(true);
  const [retry, setRetry] = useState(0);
  const [jump, setJump] = useState(0);
  const cursor = useRef(0);

  useEffect(() => {
    let cancelled = false;
    let timer: number;
    async function readLogs() {
      if (!cursor.current) setLogLoading(true);
      try {
        for (;;) {
          const res = await api.jobLogs(orgID, projectID, job.id, cursor.current);
          if (cancelled) return;
          setLogError("");
          const lines = res.logs ?? [];
          if (!lines.length) break;
          const next = lines[lines.length - 1].seq;
          setLogs((prev) => [...prev, ...lines]);
          if (!next || next <= cursor.current) break;
          cursor.current = next;
          if (!res.has_more) break;
        }
      } catch (err) {
        if (!cancelled) setLogError(err instanceof Error ? err.message : "Could not load the log");
      } finally {
        if (!cancelled) {
          setLogLoading(false);
          if (live) timer = window.setTimeout(readLogs, 2500);
        }
      }
    }
    void readLogs();
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [orgID, projectID, job.id, live, retry]);

  const firstError = useMemo(() => {
    const index = logs.findIndex((l) => isErrorLine(stripAnsi(l.line ?? "")));
    return index < 0 ? null : { line: index + 1, text: stripAnsi(logs[index].line ?? "").trim() };
  }, [logs]);
  const failed = isFailure(job);
  const problem = job.error_message || (failed ? firstError?.text : "") || runError;

  return (
    <>
      {problem ? (
        <div className={styles.failure} data-failed={failed || undefined}>
          <Icon name={failed ? "danger" : "info"} />
          <span>{problem}</span>
          {firstError ? (
            <Button
              variant="ghost"
              size="compact"
              onClick={() => {
                setJump((value) => value + 1);
                onLineLink(firstError.line);
              }}
            >
              Line {firstError.line}
            </Button>
          ) : null}
        </div>
      ) : null}
      {logError ? (
        <div className={styles.failure} data-failed role="alert">
          <span>{logError}</span>
          <Button variant="secondary" size="compact" onClick={() => setRetry((count) => count + 1)}>Retry</Button>
        </div>
      ) : null}
      {(!logError || logs.length > 0) && (
        <LogViewer
          lines={logs}
          loading={logLoading}
          fileName={fileName}
          live={live}
          focusLine={focusLine ?? (failed ? firstError?.line : undefined)}
          jump={jump}
          lineHref={lineHref}
          onLineLink={onLineLink}
        />
      )}
    </>
  );
}
