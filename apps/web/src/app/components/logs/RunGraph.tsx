import { useEffect, useRef, useState } from "react";
import { Icon, RunStatus } from "@shipyard/ui";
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

const FAILED = ["failed", "error", "timed_out"];
const RUNNING = ["running", "leased", "leasing"];
const WAITING = ["queued", "pending"];

export function isFailure(job: Job) {
  return FAILED.includes(job.status);
}

export function isLive(job: Job) {
  return RUNNING.includes(job.status) || WAITING.includes(job.status);
}

export function primaryJob(jobs: Job[]) {
  return jobs.find(isFailure)
    ?? jobs.find((job) => RUNNING.includes(job.status))
    ?? jobs.find(isLive)
    ?? jobs.find((job) => ["canceled", "cancelled"].includes(job.status))
    ?? jobs[jobs.length - 1];
}

type JobPickerProps = {
  selected: string;
  onSelect: (id: string) => void;
  now: number;
};

export function RunGraph({ groups, selected, onSelect, now }: JobPickerProps & { groups: Job[][] }) {
  const track = useRef<HTMLOListElement>(null);
  useEffect(() => {
    const el = track.current;
    const active = el?.querySelector<HTMLElement>('[aria-pressed="true"]');
    const stage = active?.parentElement;
    if (el && stage) el.scrollLeft = stage.offsetLeft - (el.clientWidth - stage.offsetWidth) / 2;
  }, [selected]);

  return (
    <ol ref={track} className={styles.graph} aria-label="Jobs in dependency order">
      {groups.map((group) => {
        const first = primaryJob(group);
        const current = group.find((job) => job.id === selected);
        const parallel = group.length > 1;
        const label = parallel ? `${group.length} parallel jobs` : first.name;
        let detail = formatDuration(first.started_at, first.finished_at, now) || first.status;
        if (!parallel && first.runner_name) detail = `${first.runner_name} · ${detail}`;
        if (parallel) {
          const complete = group.filter((job) => !isLive(job)).length;
          const passed = group.filter((job) => job.status === "succeeded").length;
          detail = complete === group.length ? `${passed} passed` : `${complete} of ${group.length} finished`;
        }
        return (
          <li key={group[0].id} className={styles.stage} data-status={first.status}>
            <button
              type="button"
              className={styles.node}
              aria-pressed={!!current}
              onClick={() => onSelect(current?.id ?? first.id)}
              title={label}
            >
              <span className={styles.mark}>
                <RunStatus status={first.status} iconOnly size={32} />
              </span>
              <strong>{label}</strong>
              <span className={styles.detail} title={detail}>{detail}</span>
            </button>
          </li>
        );
      })}
    </ol>
  );
}

export function RunJobList({ jobs, selected, onSelect, now }: JobPickerProps & { jobs: Job[] }) {
  const [filter, setFilter] = useState("");
  const list = useRef<HTMLUListElement>(null);
  const query = filter.trim().toLowerCase();
  const visible = jobs.filter((job) => job.name.toLowerCase().includes(query));

  useEffect(() => {
    const el = list.current;
    const active = el?.querySelector<HTMLElement>('[aria-pressed="true"]');
    if (el && active && !query) el.scrollTop = active.offsetTop - (el.clientHeight - active.offsetHeight) / 2;
  }, [selected, query]);

  return (
    <div className={styles.rail}>
      {jobs.length > 6 ? (
        <label className={styles.filter}>
          <Icon name="search" />
          <input
            aria-label="Filter jobs"
            type="search"
            placeholder="Filter jobs…"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
          />
        </label>
      ) : null}
      <ul ref={list} className={styles.list} aria-label="Jobs">
        {visible.map((job) => (
          <li key={job.id}>
            <button
              type="button"
              className={styles.listRow}
              aria-pressed={selected === job.id}
              title={`${job.name} · ${job.status}${job.runner_name ? " · " + job.runner_name : ""}`}
              onClick={() => onSelect(job.id)}
            >
              <RunStatus status={job.status} iconOnly size={20} />
              <span className={styles.identity}>
                <span className={styles.name}>{job.name}</span>
                {job.runner_name ? <span className={styles.detail}>{job.runner_name}</span> : null}
              </span>
              <span className={styles.detail}>{formatDuration(job.started_at, job.finished_at, now) || job.status}</span>
            </button>
          </li>
        ))}
        {!visible.length ? <li className={styles.empty}>No matching jobs</li> : null}
      </ul>
    </div>
  );
}
