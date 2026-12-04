import type { Status } from "@shipyard/ui";
import type { Runner } from "../api";

const ALIVE_MS = 15_000;

export function heartbeatAgeMs(iso?: string, now = Date.now()): number | null {
  if (!iso) return null;
  const t = new Date(iso).getTime();
  if (Number.isNaN(t)) return null;
  return Math.max(0, now - t);
}

export function isRunnerAlive(runner: Runner, now = Date.now()): boolean {
  const age = heartbeatAgeMs(runner.last_heartbeat_at, now);
  if (age == null) return false;
  return age <= ALIVE_MS;
}

export function runStatus(status: string): Status {
  switch (status) {
    case "succeeded":
    case "completed":
    case "created":
    case "online":
    case "ready":
    case "idle":
    case "busy":
      return "success";
    case "failed":
    case "offline":
      return "danger";
    case "running":
    case "queued":
    case "pending":
    case "leasing":
    case "leased":
      return "info";
    case "warning":
    case "drained":
    case "draining":
    case "canceled":
    case "cancelled":
    case "skipped":
    case "skipped_exists":
      return "warning";
    default:
      return "neutral";
  }
}

export function notificationStatus(kind: string): Status {
  return runStatus(kind.slice(kind.lastIndexOf(".") + 1));
}

export function slugify(name: string): string {
  return name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/-{2,}/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 63)
    .replace(/-+$/g, "");
}

export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n < 0) return "—";
  if (n < 1024) return `${n} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let v = n;
  let i = -1;
  do {
    v /= 1024;
    i += 1;
  } while (v >= 1024 && i < units.length - 1);
  return `${v.toFixed(v >= 10 || i === 0 ? 0 : 1)} ${units[i]}`;
}

export function formatTime(value?: string): string {
  if (!value) return "—";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  return d.toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

export function timeAgo(value?: string, now = Date.now()): string {
  if (!value) return "—";
  const t = new Date(value).getTime();
  if (Number.isNaN(t)) return value;
  const seconds = Math.max(0, Math.round((now - t) / 1000));
  if (seconds < 45) return "just now";
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes} min ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `${hours} hr ago`;
  const days = Math.round(hours / 24);
  if (days < 30) return days === 1 ? "1 day ago" : `${days} days ago`;
  return formatTime(value);
}

export const defaultPipelineYAML = `pipeline:
  name: hello
jobs:
  greet:
    runner:
      os: linux
    steps:
      - name: echo
        run: echo hello from shipyard
`;

export function formatDate(value?: string | null): string {
  if (!value) return "—";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  return d.toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" });
}

export function timeUntil(value?: string | null, now = Date.now()): string {
  if (!value) return "Never";
  const t = new Date(value).getTime();
  if (Number.isNaN(t)) return value;
  const days = Math.round((t - now) / 86400000);
  if (t <= now) return `Expired ${formatDate(value)}`;
  if (days < 1) return "Today";
  if (days === 1) return "Tomorrow";
  if (days < 60) return `In ${days} days`;
  return formatDate(value);
}

export function describeAgent(ua: string): string {
  if (!ua) return "Unknown client";
  const browser = /Edg\//.test(ua)
    ? "Edge"
    : /Firefox\//.test(ua)
      ? "Firefox"
      : /Chrome\//.test(ua)
        ? "Chrome"
        : /Safari\//.test(ua)
          ? "Safari"
          : ua.split(/[ /]/)[0];
  const os = /Windows/.test(ua)
    ? "Windows"
    : /iPhone|iPad/.test(ua)
      ? "iOS"
      : /Mac OS X/.test(ua)
        ? "macOS"
        : /Android/.test(ua)
          ? "Android"
          : /Linux/.test(ua)
            ? "Linux"
            : "";
  return os ? `${browser} on ${os}` : browser;
}

export function formatRef(ref?: string): string {
  return ref ? ref.replace(/^refs\/(heads|tags)\//, "") : "";
}

export function formatDuration(start?: string | null, end?: string | null, now = Date.now()): string {
  if (!start) return "";
  const ms = (end ? new Date(end).getTime() : now) - new Date(start).getTime();
  if (!Number.isFinite(ms) || ms < 0) return "";
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${s % 60}s`;
  return `${Math.floor(m / 60)}h ${m % 60}m`;
}

export function errorText(err: unknown, fallback: string): string {
  const message = err instanceof Error ? err.message.replace(/ \(\d{3}\)$/, "") : fallback;
  return message.charAt(0).toUpperCase() + message.slice(1);
}
