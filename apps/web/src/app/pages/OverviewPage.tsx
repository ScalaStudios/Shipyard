import { useQuery } from "@tanstack/react-query";
import { Link, useSearchParams } from "react-router-dom";
import { Button, EmptyState, Icon, Panel, RunStatus, Segmented } from "@shipyard/ui";
import { DataTable } from "../components/DataTable";
import table from "../components/DataTable.module.css";
import { Harbor } from "../components/Harbor";
import { PageHeader } from "../components/PageHeader";
import { TableSkeleton } from "../components/TableSkeleton";
import { useWorkspace } from "../context/WorkspaceContext";
import { api } from "../api";
import { formatDuration, formatRef, formatTime, isRunnerAlive, timeAgo } from "../lib/format";
import { usePageTitle } from "../lib/usePageTitle";
import styles from "./OverviewPage.module.css";

const DAY_MS = 24 * 60 * 60 * 1000;

export function OverviewPage() {
  usePageTitle("Overview");
  const { org, user, projects, loading } = useWorkspace();
  const [params, setParams] = useSearchParams();
  const filter = params.get("runs");
  const setup = useQuery({ queryKey: ["onboarding", user.id], queryFn: () => api.onboarding(), enabled: user.is_admin });
  const fleet = useQuery({
    queryKey: ["runners", user.id],
    queryFn: () => api.listRunners(),
    enabled: Boolean(org),
    refetchInterval: 10_000,
  });
  const recent = useQuery({
    queryKey: ["recentRuns", user.id, org?.id],
    queryFn: () => api.listOrgRuns(org!.id),
    enabled: Boolean(org),
    refetchInterval: 10_000,
  });

  const runners = fleet.data?.runners ?? [];
  const runs = recent.data?.runs ?? [];
  const now = Math.max(recent.dataUpdatedAt, fleet.dataUpdatedAt);
  const online = runners.filter((r) => isRunnerAlive(r, now)).length;
  let runnerSummary = "No runners";
  if (fleet.isError) runnerSummary = "Runners unavailable";
  else if (fleet.isPending) runnerSummary = "Checking runners…";
  else if (runners.length) runnerSummary = `${online}/${runners.length} ${runners.length === 1 ? "runner" : "runners"} online`;

  const active = runs.filter((r) => ["running", "queued", "pending"].includes(r.status));
  const failed = runs.filter((r) => ["failed", "error", "timed_out"].includes(r.status) && now - Date.parse(r.created_at) <= DAY_MS);
  const view = filter === "active" || filter === "failed" ? filter : "all";
  const visible = view === "active" ? active : view === "failed" ? failed : runs;

  return (
    <div className={table.stack}>
      <div className={styles.heading}>
        <div className={styles.art}>
          <Harbor />
        </div>
        <PageHeader
          title="Overview"
          description={org && (
            <span className={styles.summary}>
              <Link to="/projects">
                <Icon name="projects" />
                {projects.length} {projects.length === 1 ? "project" : "projects"}
              </Link>
              <Link to="/runners" data-offline={(runners.length > 0 && !online) || undefined}>
                <Icon name="runners" />
                {runnerSummary}
              </Link>
              {user.is_admin && setup.data && !setup.data.complete ? (
                <Link to="/get-started" className={styles.setup}>
                  Finish setup ({setup.data.remaining} left)
                  <Icon name="chevronRight" size={12} />
                </Link>
              ) : null}
            </span>
          )}
        />
      </div>

      {loading ? <TableSkeleton /> : !org ? (
        <EmptyState
          title="Create an organization"
          description="Group your projects, runners and registries in one workspace."
          action={<Link to="/projects?new=org">New organization</Link>}
        />
      ) : (
        <Panel
          title="Recent runs"
          meta={
            <Link className={styles.pipelines} to="/pipelines" aria-label="Open pipelines" title="Open pipelines">
              <Icon name="chevronRight" />
            </Link>
          }
          actions={runs.length ? (
            <Segmented
              label="Filter recent runs"
              value={view}
              onChange={(value) => setParams(value === "all" ? {} : { runs: value })}
              options={[
                { value: "all", label: "All" },
                { value: "active", label: <>Active <span className={styles.active}>{active.length}</span></> },
                { value: "failed", label: <>Failed · 24h <span className={styles.failed} data-alert={failed.length > 0 || undefined}>{failed.length}</span></> },
              ]}
            />
          ) : null}
        >
          {recent.isPending ? (
            <TableSkeleton />
          ) : recent.isError ? (
            <EmptyState
              title="Couldn't load recent runs"
              action={<Button loading={recent.isFetching} onClick={() => void recent.refetch()}>Retry</Button>}
            />
          ) : !runs.length ? (
            <EmptyState
              title="No runs yet"
              action={projects.length ? <Link to="/pipelines">Open pipelines</Link> : <Link to="/projects/import">Import repositories</Link>}
            />
          ) : !visible.length ? (
            <EmptyState title={view === "failed" ? "No failures in the last 24 hours" : "No runs in progress"} />
          ) : (
            <DataTable key={view} pageSize={7}>
              <thead>
                <tr>
                  <th>Project</th>
                  <th>Status</th>
                  <th className={table.wide}>Branch or tag</th>
                  <th className={table.wide}>Duration</th>
                  <th>Created</th>
                </tr>
              </thead>
              <tbody>
                {visible.map((run) => (
                  <tr key={run.id} className={`${table.clickRow} ${styles.run}`}>
                    <td>
                      <Link to={`/pipelines/runs/${run.id}`}>{run.project_name}</Link>
                      <span className={styles.pipeline}>{run.pipeline_slug} #{run.number}</span>
                    </td>
                    <td><RunStatus status={run.status} /></td>
                    <td className={`mono ${table.wide}`}>{formatRef(run.git_ref) || "—"}</td>
                    <td className={`${table.muted} ${table.wide} ${table.nowrap}`}>
                      {formatDuration(run.started_at, run.finished_at, now) || "—"}
                    </td>
                    <td className={table.muted}>
                      <time dateTime={run.created_at} title={formatTime(run.created_at)}>{timeAgo(run.created_at, now)}</time>
                    </td>
                  </tr>
                ))}
              </tbody>
            </DataTable>
          )}
        </Panel>
      )}
    </div>
  );
}
