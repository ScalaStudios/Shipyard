import { useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Button, EmptyState, Panel, RunStatus, StatusBadge } from "@shipyard/ui";
import { DataTable } from "../components/DataTable";
import table from "../components/DataTable.module.css";
import { PageHeader } from "../components/PageHeader";
import { TableSkeleton } from "../components/TableSkeleton";
import { useWorkspace } from "../context/WorkspaceContext";
import { api, OnboardingStatus, OrgRun, Runner } from "../api";
import { formatRef, isRunnerAlive, runStatus, timeAgo } from "../lib/format";
import { usePageTitle } from "../lib/usePageTitle";
import onboarding from "./OnboardingPage.module.css";
import styles from "./OverviewPage.module.css";

const DAY_MS = 24 * 60 * 60 * 1000;

function isFailure(status: string) {
  return status === "failed" || status === "error";
}

function ageMs(value: string, now: number) {
  const t = new Date(value).getTime();
  return Number.isNaN(t) ? Number.POSITIVE_INFINITY : now - t;
}

export function OverviewPage() {
  const navigate = useNavigate();
  usePageTitle("Overview");
  const { org, user, setError } = useWorkspace();
  const [runners, setRunners] = useState<Runner[]>([]);
  const [runs, setRuns] = useState<OrgRun[]>([]);
  const [loading, setLoading] = useState(true);
  const [setup, setSetup] = useState<OnboardingStatus | null>(null);

  useEffect(() => {
    void api
      .onboarding()
      .then(setSetup)
      .catch(() => setSetup(null));
  }, []);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    void (async () => {
      const [runnerRes, runRes] = await Promise.allSettled([
        api.listRunners(),
        org ? api.listOrgRuns(org.id) : Promise.resolve({ runs: [] as OrgRun[] }),
      ]);
      if (cancelled) return;
      setRunners(runnerRes.status === "fulfilled" ? (runnerRes.value.runners ?? []) : []);
      setRuns(runRes.status === "fulfilled" ? (runRes.value.runs ?? []) : []);
      const failed = [runnerRes.status === "rejected" ? "runners" : "", runRes.status === "rejected" ? "recent runs" : ""].filter(Boolean);
      if (failed.length > 0) setError(`failed to load ${failed.join(", ")}`);
      setLoading(false);
    })();
    return () => {
      cancelled = true;
    };
  }, [org?.id]);

  const now = Date.now();
  const online = runners.filter((r) => isRunnerAlive(r, now)).length;
  const active = runs.filter((r) => r.status === "running" || r.status === "queued" || r.status === "pending").length;
  const failedDay = runs.filter((r) => ageMs(r.created_at, now) <= DAY_MS && isFailure(r.status));
  const attention = failedDay.slice(0, 6);

  return (
    <div className={table.stack}>
      {user.is_admin && setup && !setup.complete ? (
        <div className={onboarding.banner}>
          <span className={onboarding.bannerCopy}>
            {setup.remaining} setup {setup.remaining === 1 ? "step" : "steps"} left before this instance can ship anything.
          </span>
          <Link to="/get-started">
            <Button type="button" variant="primary">
              Finish setup
            </Button>
          </Link>
        </div>
      ) : null}

      <PageHeader
        title="Overview"
        description={
          org ? (
            <>
              What needs attention in <strong>{org.name}</strong> right now.
            </>
          ) : (
            "Delivery activity and platform health across your organizations."
          )
        }
      />

      {org ? (
        <p className={styles.summary} aria-live="polite">
          <span>
            <strong>{loading ? "…" : active}</strong> running or queued
          </span>
          <span data-tone={failedDay.length ? "danger" : undefined}>
            <strong>{loading ? "…" : failedDay.length}</strong> failed in the last 24 hours
          </span>
          <span data-tone={runners.length && online === 0 ? "danger" : undefined}>
            <strong>{loading ? "…" : `${online}/${runners.length}`}</strong> runners online
          </span>
        </p>
      ) : null}

      <div className={styles.layout}>
        <Panel
          title="Recent runs"
          actions={
            <Link className={styles.textLink} to="/pipelines">
              All runs
            </Link>
          }
        >
          {loading ? (
            <TableSkeleton />
          ) : runs.length === 0 ? (
            <EmptyState title="No runs yet" description="Connect a repository or start a run from Pipelines." />
          ) : (
            <DataTable>
              <thead>
                <tr>
                  <th>Project</th>
                  <th className={table.wide}>Pipeline</th>
                  <th>Run</th>
                  <th>Status</th>
                  <th className={table.wide}>Ref</th>
                  <th>When</th>
                </tr>
              </thead>
              <tbody>
                {runs.slice(0, 15).map((run) => (
                  <tr key={run.id} className={table.clickRow} onClick={() => navigate(`/pipelines/runs/${run.id}`)}>
                    <td>{run.project_name}</td>
                    <td className={`mono ${table.wide}`}>{run.pipeline_slug || "—"}</td>
                    <td className="mono">
                      <Link to={`/pipelines/runs/${run.id}`}>#{run.number}</Link>
                    </td>
                    <td>
                      <RunStatus status={run.status} />
                    </td>
                    <td className={`mono ${table.wide}`}>{formatRef(run.git_ref) || "—"}</td>
                    <td className={`${table.muted} ${table.nowrap}`}>{timeAgo(run.created_at, now)}</td>
                  </tr>
                ))}
              </tbody>
            </DataTable>
          )}
        </Panel>
        <div className={styles.aside}>
          <Panel
            title="Needs attention"
          >
            {!org ? (
              <EmptyState
                title="Create an organization"
                description="Create one under Projects, or import an existing forge organization."
                action={
                  <Link to="/projects">
                    <Button type="button" variant="primary">
                      Get started
                    </Button>
                  </Link>
                }
              />
            ) : attention.length === 0 ? (
              <EmptyState title="Nothing needs attention" description="No runs failed in the last 24 hours." />
            ) : (
              <ul className={styles.list}>
                {attention.map((run) => (
                  <li key={run.id} className={styles.row}>
                    <Link className={styles.rowLink} to={`/pipelines/runs/${run.id}`}>
                      <RunStatus status={run.status} label={`${run.project_name} #${run.number}`} />
                    </Link>
                    <span className={styles.rowMeta}>
                      {run.pipeline_slug || "pipeline"} · {timeAgo(run.created_at, now)}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </Panel>

          <Panel
            title="Runner fleet"
            actions={
              <Link className={styles.textLink} to="/runners">
                Manage
              </Link>
            }
          >
            {runners.length === 0 ? (
              <EmptyState title="No runners registered" description="Generate an install command under Runners." />
            ) : (
              <ul className={styles.list}>
                {runners.slice(0, 6).map((runner) => {
                  const alive = isRunnerAlive(runner, now);
                  return (
                    <li key={runner.id} className={styles.row}>
                      <Link className={`${styles.rowTitle} ${styles.rowLink}`} to="/runners">
                        {runner.name}
                      </Link>
                      <span className={`${styles.rowMeta} mono`}>{(runner.labels ?? []).join(", ") || "no labels"}</span>
                      <StatusBadge status={runStatus(alive ? runner.status : "offline")}>{alive ? runner.status : "offline"}</StatusBadge>
                    </li>
                  );
                })}
              </ul>
            )}
          </Panel>
        </div>
      </div>
    </div>
  );
}
