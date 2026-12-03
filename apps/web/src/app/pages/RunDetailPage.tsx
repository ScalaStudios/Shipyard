import { useEffect, useRef, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { Button, EmptyState, Icon, Panel, RunStatus } from "@shipyard/ui";
import table from "../components/DataTable.module.css";
import { LogViewer } from "../components/logs/LogViewer";
import { RunGraph } from "../components/logs/RunGraph";
import { TableSkeleton } from "../components/TableSkeleton";
import { PageHeader } from "../components/PageHeader";
import { useWorkspace } from "../context/WorkspaceContext";
import { api, Job, LogLine, PipelineRun } from "../api";
import { formatDuration, formatTime } from "../lib/format";
import { usePageTitle } from "../lib/usePageTitle";

const ACTIVE_STATUSES = ["pending", "queued", "running"];

export function RunDetailPage() {
  const { runId = "" } = useParams();
  const { org, setProjectID, setError } = useWorkspace();
  const [run, setRun] = useState<PipelineRun | null>(null);
  const [runProjectID, setRunProjectID] = useState("");
  const [missing, setMissing] = useState(false);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [jobID, setJobID] = useState<string | null>(null);
  const [logs, setLogs] = useState<LogLine[]>([]);
  const [busy, setBusy] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const jobRef = useRef<string | null>(null);
  const inFlight = useRef(false);
  const lastSeq = useRef(0);

  const active = !run || ACTIVE_STATUSES.includes(run.status);

  usePageTitle(run ? `Run #${run.number}` : "Run detail");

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
      const current = list.some((j) => j.id === jobRef.current) ? jobRef.current : (list[0]?.id ?? null);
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
    setJobs([]);
    setRunProjectID("");
    setMissing(false);
    void (async () => {
      let owner = "";
      try {
        const res = await api.getOrgRun(org.id, runId);
        owner = res.run.project_id ?? "";
      } catch {
        owner = "";
      }
      if (cancelled) return;
      if (!owner) {
        setMissing(true);
        return;
      }
      setRunProjectID(owner);
      setProjectID(owner);
      await load(owner, () => cancelled).catch((err) => {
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

  async function refresh() {
    setRefreshing(true);
    try {
      await load(runProjectID);
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to load run");
    } finally {
      setRefreshing(false);
    }
  }

  async function openJob(id: string) {
    if (!org || !runProjectID) return;
    selectJob(id);
    setBusy(true);
    try {
      await loadLogs(runProjectID, id);
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to load logs");
    } finally {
      setBusy(false);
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

  const job = jobs.find((j) => j.id === jobID) ?? null;
  const now = Date.now();

  if (!org) {
    return <EmptyState title="Select an organization" />;
  }

  return (
    <div className={table.stack}>
      <div className={table.backRow}>
        <Link to="/pipelines">
          <Icon name="chevronLeft" size={14} /> Pipelines
        </Link>
      </div>
      <PageHeader
        title={run ? `Run #${run.number}` : "Run"}
        description={
          run
            ? [
                run.git_ref?.replace(/^refs\/(heads|tags)\//, ""),
                run.git_sha?.slice(0, 7),
                run.trigger_type,
                `started ${formatTime(run.started_at ?? run.created_at)}`,
                run.started_at ? formatDuration(run.started_at, run.finished_at, now) : "",
              ]
                .filter(Boolean)
                .join(" · ")
            : undefined
        }
        actions={
          <>
            {run ? <RunStatus status={run.status} /> : null}
            {run && active ? (
              <Button variant="secondary" onClick={() => void cancel()} loading={busy}>
                Cancel run
              </Button>
            ) : null}
            {active ? null : (
              <Button variant="ghost" icon={<Icon name="refresh" />} onClick={() => void refresh()} loading={refreshing}>
                Refresh
              </Button>
            )}
          </>
        }
      />

      {missing ? (
        <EmptyState title="Run not found" description="It is not in this organization, or you no longer have access to it." />
      ) : !run ? (
        <TableSkeleton />
      ) : (
        <>
          {run.error_message ? <div className={table.error}>{run.error_message}</div> : null}
          <Panel title="Jobs" meta={<span className={table.muted}>{jobs.length}</span>}>
            {jobs.length ? (
              <RunGraph jobs={jobs} selected={jobID} onSelect={(id) => void openJob(id)} now={now} />
            ) : (
              <EmptyState title="No jobs yet" description="Jobs appear once the pipeline is planned." />
            )}
          </Panel>
          {job ? (
            <Panel
              title={job.name}
              meta={<RunStatus status={job.status} />}
              description={[
                job.runner_labels?.length ? `runs on ${job.runner_labels.join(", ")}` : "",
                job.started_at ? `${formatDuration(job.started_at, job.finished_at, now)}` : "",
              ]
                .filter(Boolean)
                .join(" · ")}
            >
              <div className={table.stackTight} style={{ padding: "0 20px 20px" }}>
                {job.error_message ? <div className={table.error}>{job.error_message}</div> : null}
                <LogViewer key={job.id} lines={logs} fileName={`run-${run.number}-${job.name}.log`} live={ACTIVE_STATUSES.includes(job.status) || job.status === "leased"} />
              </div>
            </Panel>
          ) : null}
        </>
      )}
    </div>
  );
}
