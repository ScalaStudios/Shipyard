import { useEffect, useLayoutEffect, useRef, useState } from "react";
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

const nodeWidth = 148;
const nodeHeight = 88;
const columnGap = 32;
const rowGap = 12;

export function RunGraph({ groups, selected, onSelect, now }: JobPickerProps & { groups: Job[][] }) {
  const track = useRef<HTMLElement>(null);
  const rows = Math.max(...groups.map((group) => group.length));
  const width = groups.length * (nodeWidth + columnGap) - columnGap;
  const height = rows * (nodeHeight + rowGap) - rowGap;
  const nodes = groups.flatMap((group, column) =>
    group.map((job, row) => ({
      job,
      left: column * (nodeWidth + columnGap),
      top: (row + (rows - group.length) / 2) * (nodeHeight + rowGap),
    })),
  );
  const byName = new Map(nodes.map((node) => [node.job.name, node]));

  useLayoutEffect(() => {
    const el = track.current;
    const active = el?.querySelector<HTMLElement>('[aria-pressed="true"]');
    if (!el || !active) return;
    const box = el.getBoundingClientRect();
    const card = active.getBoundingClientRect();
    if (card.left < box.left || card.right > box.right) el.scrollLeft += card.left - box.left - (box.width - card.width) / 2;
    if (card.top < box.top || card.bottom > box.bottom) el.scrollTop += card.top - box.top - (box.height - card.height) / 2;
  }, [selected, width, height]);

  return (
    <section ref={track} className={styles.graph} aria-label="Jobs in dependency order">
      <div className={styles.canvas} style={{ width, height }}>
        <svg width={width} height={height} fill="none" aria-hidden="true">
          {nodes.map(({ job, left, top }) => job.needs?.map((name) => {
            const parent = byName.get(name);
            if (!parent) return null;
            const x = parent.left + nodeWidth;
            const y = parent.top + nodeHeight / 2;
            const end = top + nodeHeight / 2;
            const mid = columnGap / 2;
            const path = left - x === columnGap
              ? `M${x} ${y} C${x + mid} ${y} ${left - mid} ${end} ${left} ${end}`
              : `M${x} ${y} h${mid} V-12 H${left - mid} V${end} H${left}`;
            return (
              <path
                key={name}
                d={path}
                data-selected={selected === job.id || selected === parent.job.id || undefined}
                data-active={RUNNING.includes(job.status) || undefined}
              />
            );
          }))}
        </svg>
        {nodes.map(({ job, left, top }) => (
          <button
            key={job.id}
            type="button"
            className={styles.node}
            style={{ left, top, width: nodeWidth, height: nodeHeight }}
            data-status={job.status}
            aria-pressed={selected === job.id}
            onClick={() => onSelect(job.id)}
            title={job.name}
          >
            <strong>{job.name}</strong>
            <RunStatus status={job.status} label={job.status.replaceAll("_", " ")} />
            {job.runner_name || job.started_at ? (
              <span className={styles.meta}>
                <span className={styles.detail} title={job.runner_name}>{job.runner_name}</span>
                <span className={styles.detail}>{formatDuration(job.started_at, job.finished_at, now)}</span>
              </span>
            ) : null}
          </button>
        ))}
      </div>
    </section>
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
