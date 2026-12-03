import { RunStatus } from "@shipyard/ui";
import type { Job } from "../../api";
import { formatDuration } from "../../lib/format";
import styles from "./RunGraph.module.css";

export function stages(jobs: Job[]): Job[][] {
  const byName = new Map(jobs.map((j) => [j.name, j]));
  const depth = new Map<string, number>();
  const visit = (job: Job, seen: Set<string>): number => {
    const known = depth.get(job.name);
    if (known !== undefined) return known;
    if (seen.has(job.name)) return 0;
    seen.add(job.name);
    const parents = (job.needs ?? []).map((n) => byName.get(n)).filter((j): j is Job => !!j);
    const d = parents.length ? Math.max(...parents.map((p) => visit(p, seen) + 1)) : 0;
    depth.set(job.name, d);
    return d;
  };
  const out: Job[][] = [];
  for (const job of jobs) (out[visit(job, new Set())] ??= []).push(job);
  return out.filter(Boolean);
}

export function RunGraph({ jobs, selected, onSelect, now }: { jobs: Job[]; selected: string | null; onSelect: (id: string) => void; now: number }) {
  const columns = stages(jobs);
  return (
    <div className={styles.graph} role="list" aria-label="Jobs by stage">
      {columns.map((column, i) => (
        <div key={i} className={styles.stage} role="listitem">
          <span className={styles.stageLabel}>Stage {i + 1}</span>
          {column.map((job) => (
            <button key={job.id} type="button" className={styles.node} aria-pressed={selected === job.id} onClick={() => onSelect(job.id)}>
              <RunStatus status={job.status} label={job.name} />
              <span className={styles.duration}>{formatDuration(job.started_at, job.finished_at, now)}</span>
            </button>
          ))}
        </div>
      ))}
    </div>
  );
}
