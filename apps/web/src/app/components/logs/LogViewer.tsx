import { useEffect, useMemo, useRef, useState } from "react";
import { Button, Icon } from "@shipyard/ui";
import type { LogLine } from "../../api";
import { parseAnsi, stripAnsi } from "./ansi";
import styles from "./LogViewer.module.css";

const ROW = 20;
const OVERSCAN = 30;

export function LogViewer({ lines, fileName, live }: { lines: LogLine[]; fileName: string; live: boolean }) {
  const viewport = useRef<HTMLDivElement | null>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const [height, setHeight] = useState(480);
  const [follow, setFollow] = useState(true);
  const [query, setQuery] = useState("");
  const [cursor, setCursor] = useState(0);

  const plain = useMemo(() => lines.map((l) => stripAnsi(l.line ?? "")), [lines]);
  const needle = query.trim().toLowerCase();
  const matches = useMemo(() => (needle ? plain.flatMap((text, i) => (text.toLowerCase().includes(needle) ? [i] : [])) : []), [plain, needle]);
  const current = matches.length ? matches[Math.min(cursor, matches.length - 1)] : -1;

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
  }, [lines.length, follow]);

  useEffect(() => setCursor(0), [needle]);

  useEffect(() => {
    const el = viewport.current;
    if (!el || current < 0) return;
    setFollow(false);
    el.scrollTop = Math.max(0, current * ROW - el.clientHeight / 2);
  }, [current]);

  function onScroll() {
    const el = viewport.current;
    if (!el) return;
    setScrollTop(el.scrollTop);
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight <= ROW;
    if (atBottom !== follow) setFollow(atBottom);
  }

  function step(delta: number) {
    if (matches.length) setCursor((c) => (c + delta + matches.length) % matches.length);
  }

  function download() {
    const url = URL.createObjectURL(new Blob([plain.join("\n")], { type: "text/plain" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = fileName;
    a.click();
    URL.revokeObjectURL(url);
  }

  const first = Math.max(0, Math.floor(scrollTop / ROW) - OVERSCAN);
  const last = Math.min(lines.length, Math.ceil((scrollTop + height) / ROW) + OVERSCAN);
  const gutter = `calc(${String(lines.length).length}ch + 24px)`;

  return (
    <div className={styles.viewer}>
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
        <Button variant="ghost" size="compact" icon={<Icon name="chevronUp" />} aria-label="Previous match" disabled={!matches.length} onClick={() => step(-1)} />
        <Button variant="ghost" size="compact" icon={<Icon name="chevronDown" />} aria-label="Next match" disabled={!matches.length} onClick={() => step(1)} />
        <span className={styles.spacer} />
        <span className={styles.meta}>{lines.length.toLocaleString()} lines</span>
        <Button variant="ghost" size="compact" aria-pressed={follow} onClick={() => setFollow(!follow)}>
          {follow ? "Following" : "Follow"}
        </Button>
        <Button variant="ghost" size="compact" icon={<Icon name="download" />} aria-label="Download log" title="Download log" disabled={!lines.length} onClick={download} />
      </div>
      <div
        ref={viewport}
        className={styles.viewport}
        style={{ height: `min(640px, 70vh, ${Math.max(lines.length, 4) * ROW + 16}px)` }}
        role="log"
        aria-label="Job log"
        tabIndex={0}
        onScroll={onScroll}
      >
        {lines.length === 0 ? (
          <div className={styles.empty}>{live ? "Waiting for output…" : "This job produced no output."}</div>
        ) : (
          <div className={styles.canvas} style={{ height: lines.length * ROW }}>
            {lines.slice(first, last).map((line, offset) => {
              const index = first + offset;
              return (
                <div
                  key={index}
                  className={styles.row}
                  style={{ top: index * ROW, gridTemplateColumns: `${gutter} auto` }}
                  data-match={index === current ? "current" : needle && plain[index].toLowerCase().includes(needle) ? "match" : undefined}
                  data-stream={line.stream === "stderr" ? "stderr" : undefined}
                >
                  <span className={styles.number}>{index + 1}</span>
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
