import { useEffect, useMemo, useRef, useState } from "react";
import { Button, Icon } from "@shipyard/ui";
import type { LogLine } from "../../api";
import { parseAnsi, stripAnsi } from "./ansi";
import styles from "./LogViewer.module.css";

const ROW = 20;
const OVERSCAN = 30;
const WRAP_LIMIT = 20000;
const ERROR = /\bFAIL(ED)?\b|\bERROR\b|^\s*(error|fatal|panic)(\[[^\]]*\])?:|\bpanic:|^\s*Error:/;

export function isErrorLine(text: string) {
  return ERROR.test(text);
}

function stamp(value?: string) {
  if (!value) return "";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return "";
  return `${d.toLocaleTimeString([], { hour12: false })}.${String(d.getMilliseconds()).padStart(3, "0")}`;
}

function readPref(key: string) {
  try {
    return localStorage.getItem(key) === "1";
  } catch {
    return false;
  }
}

function writePref(key: string, on: boolean) {
  try {
    localStorage.setItem(key, on ? "1" : "0");
  } catch {
    return;
  }
}

export function LogViewer({
  lines,
  fileName,
  live,
  focusLine,
  onLineLink,
}: {
  lines: LogLine[];
  fileName: string;
  live: boolean;
  focusLine?: number;
  onLineLink?: (line: number) => void;
}) {
  const viewport = useRef<HTMLDivElement | null>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const [height, setHeight] = useState(480);
  const [follow, setFollow] = useState(live && !focusLine);
  const [query, setQuery] = useState("");
  const [cursor, setCursor] = useState(0);
  const [errorCursor, setErrorCursor] = useState(-1);
  const [wrap, setWrap] = useState(() => readPref("shipyard.log.wrap"));
  const [times, setTimes] = useState(() => readPref("shipyard.log.times"));
  const [full, setFull] = useState(false);
  const [copied, setCopied] = useState(false);
  const [target, setTarget] = useState(focusLine ? focusLine - 1 : -1);

  const plain = useMemo(() => lines.map((l) => stripAnsi(l.line ?? "")), [lines]);
  const errors = useMemo(() => plain.flatMap((text, i) => (isErrorLine(text) ? [i] : [])), [plain]);
  const hasTimes = useMemo(() => lines.some((l) => l.created_at), [lines]);
  const needle = query.trim().toLowerCase();
  const matches = useMemo(() => (needle ? plain.flatMap((text, i) => (text.toLowerCase().includes(needle) ? [i] : [])) : []), [plain, needle]);
  const current = matches.length ? matches[Math.min(cursor, matches.length - 1)] : -1;
  const wrapped = wrap && lines.length <= WRAP_LIMIT;

  useEffect(() => {
    const el = viewport.current;
    if (!el) return;
    const observer = new ResizeObserver(() => setHeight(el.clientHeight));
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    const el = viewport.current;
    if (el && follow) el.scrollTop = el.scrollHeight;
  }, [lines.length, follow, wrapped]);

  useEffect(() => setCursor(0), [needle]);

  useEffect(() => {
    if (!live) setFollow(false);
  }, [live]);

  useEffect(() => {
    if (!full) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setFull(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [full]);

  function reveal(index: number) {
    const el = viewport.current;
    if (!el || index < 0) return;
    setFollow(false);
    if (wrapped) {
      el.querySelector<HTMLElement>(`[data-index="${index}"]`)?.scrollIntoView({ block: "center" });
    } else {
      el.scrollTop = Math.max(0, index * ROW - el.clientHeight / 2);
    }
  }

  useEffect(() => reveal(current), [current]);

  useEffect(() => {
    if (target >= 0 && target < lines.length) reveal(target);
  }, [target, lines.length >= target + 1, wrapped]);

  function onScroll() {
    const el = viewport.current;
    if (!el) return;
    setScrollTop(el.scrollTop);
    if (!live) return;
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight <= ROW;
    if (atBottom !== follow) setFollow(atBottom);
  }

  function step(delta: number) {
    if (matches.length) setCursor((c) => (c + delta + matches.length) % matches.length);
  }

  function nextError() {
    if (!errors.length) return;
    const next = (errorCursor + 1) % errors.length;
    setErrorCursor(next);
    setTarget(errors[next]);
    reveal(errors[next]);
  }

  function linkLine(index: number) {
    setTarget(index);
    onLineLink?.(index + 1);
  }

  function download() {
    const url = URL.createObjectURL(new Blob([plain.join("\n")], { type: "text/plain" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = fileName;
    a.click();
    URL.revokeObjectURL(url);
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(plain.join("\n"));
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
    } catch {
      setCopied(false);
    }
  }

  function toggleWrap() {
    writePref("shipyard.log.wrap", !wrap);
    setWrap(!wrap);
  }

  function toggleTimes() {
    writePref("shipyard.log.times", !times);
    setTimes(!times);
  }

  const showTimes = times && hasTimes;
  const first = wrapped ? 0 : Math.max(0, Math.floor(scrollTop / ROW) - OVERSCAN);
  const last = wrapped ? lines.length : Math.min(lines.length, Math.ceil((scrollTop + height) / ROW) + OVERSCAN);
  const columns = [`calc(${String(lines.length).length}ch + 24px)`, showTimes ? "13ch" : "", "auto"].filter(Boolean).join(" ");
  const errorSet = useMemo(() => new Set(errors), [errors]);

  return (
    <div className={styles.viewer} data-full={full || undefined} role={full ? "dialog" : undefined} aria-label={full ? "Job log, full screen" : undefined}>
      <div className={styles.toolbar}>
        <label className={styles.search}>
          <Icon name="search" size={14} />
          <input
            type="search"
            placeholder="Search log"
            aria-label="Search log"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                step(e.shiftKey ? -1 : 1);
              }
            }}
          />
          {needle ? (
            <span className={styles.count} aria-live="polite">
              {matches.length ? `${Math.min(cursor, matches.length - 1) + 1}/${matches.length}` : "0/0"}
            </span>
          ) : null}
        </label>
        <button type="button" className={styles.tool} aria-label="Previous match" disabled={!matches.length} onClick={() => step(-1)}>
          <Icon name="chevronUp" size={16} />
        </button>
        <button type="button" className={styles.tool} aria-label="Next match" disabled={!matches.length} onClick={() => step(1)}>
          <Icon name="chevronDown" size={16} />
        </button>
        {errors.length ? (
          <button type="button" className={`${styles.tool} ${styles.errorTool}`} onClick={nextError} title="Jump to the next error line">
            <Icon name="danger" size={14} />
            <span>
              {errorCursor >= 0 ? `${errorCursor + 1}/${errors.length}` : errors.length} {errors.length === 1 ? "error" : "errors"}
            </span>
          </button>
        ) : null}
        <span className={styles.spacer} />
        <span className={styles.meta}>{lines.length.toLocaleString()} lines</span>
        {live ? (
          <button type="button" className={styles.tool} aria-pressed={follow} onClick={() => setFollow(!follow)}>
            {follow ? "Following" : "Follow"}
          </button>
        ) : null}
        {hasTimes ? (
          <button type="button" className={styles.tool} aria-pressed={times} aria-label="Show timestamps" title="Timestamps" onClick={toggleTimes}>
            <Icon name="clock" size={16} />
          </button>
        ) : null}
        <button
          type="button"
          className={styles.tool}
          aria-pressed={wrapped}
          aria-label="Wrap lines"
          title={lines.length > WRAP_LIMIT ? "Too many lines to wrap" : "Wrap lines"}
          disabled={lines.length > WRAP_LIMIT}
          onClick={toggleWrap}
        >
          <Icon name="wrap" size={16} />
        </button>
        <button type="button" className={styles.tool} aria-label={copied ? "Copied" : "Copy log"} title={copied ? "Copied" : "Copy log"} disabled={!lines.length} onClick={() => void copy()}>
          <Icon name={copied ? "success" : "copy"} size={16} />
        </button>
        <button type="button" className={styles.tool} aria-label="Download log" title="Download log" disabled={!lines.length} onClick={download}>
          <Icon name="download" size={16} />
        </button>
        <button type="button" className={styles.tool} aria-pressed={full} aria-label={full ? "Exit full screen" : "Full screen"} title={full ? "Exit full screen (Esc)" : "Full screen"} onClick={() => setFull(!full)}>
          <Icon name="maximize" size={16} />
        </button>
      </div>
      <div
        ref={viewport}
        className={styles.viewport}
        style={full ? undefined : { height: `min(640px, 70vh, ${Math.max(lines.length, 4) * ROW + 16}px)` }}
        role="log"
        aria-label="Job log"
        tabIndex={0}
        onScroll={onScroll}
      >
        {lines.length === 0 ? (
          <div className={styles.empty}>{live ? "Waiting for output…" : "This job produced no output."}</div>
        ) : (
          <div className={styles.canvas} data-wrap={wrapped || undefined} style={wrapped ? undefined : { height: lines.length * ROW }}>
            {lines.slice(first, last).map((line, offset) => {
              const index = first + offset;
              return (
                <div
                  key={index}
                  data-index={index}
                  className={styles.row}
                  style={{ top: wrapped ? undefined : index * ROW, gridTemplateColumns: columns }}
                  data-match={index === current ? "current" : needle && plain[index].toLowerCase().includes(needle) ? "match" : undefined}
                  data-target={index === target || undefined}
                  data-error={errorSet.has(index) || undefined}
                  data-stream={line.stream === "stderr" ? "stderr" : undefined}
                >
                  <a
                    className={styles.number}
                    href={`#L${index + 1}`}
                    aria-label={`Line ${index + 1}`}
                    onClick={(e) => {
                      e.preventDefault();
                      linkLine(index);
                    }}
                  >
                    {index + 1}
                  </a>
                  {showTimes ? <span className={styles.time}>{stamp(line.created_at)}</span> : null}
                  <span className={styles.text}>
                    {parseAnsi(line.line ?? "").map((seg, i) => (
                      <span
                        key={i}
                        className={seg.fg ? styles[`fg${seg.fg}`] : undefined}
                        data-bold={seg.bold || undefined}
                        data-dim={seg.dim || undefined}
                        data-italic={seg.italic || undefined}
                        data-underline={seg.underline || undefined}
                      >
                        {seg.text}
                      </span>
                    ))}
                  </span>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
