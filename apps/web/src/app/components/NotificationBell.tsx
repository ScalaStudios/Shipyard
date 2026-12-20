import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Link } from "react-router-dom";
import { Icon, StatusIcon } from "@shipyard/ui";
import { api, AppNotification } from "../api";
import { notificationStatus } from "../lib/format";
import { notificationHref } from "../lib/notificationHref";
import styles from "./NotificationBell.module.css";

export function NotificationBell() {
  const [open, setOpen] = useState(false);
  const [items, setItems] = useState<AppNotification[]>([]);
  const [count, setCount] = useState(0);
  const [failed, setFailed] = useState(false);
  const [panelPos, setPanelPos] = useState({ top: 48, right: 12 });
  const buttonRef = useRef<HTMLButtonElement>(null);

  async function refresh() {
    try {
      const res = await api.listNotifications(true);
      const unread = res.notifications ?? [];
      setItems(unread.slice(0, 8));
      setCount(res.unread_count ?? 0);
      setFailed(unread.some((n) => notificationStatus(n.kind) === "danger"));
    } catch {
      /* ignore while offline */
    }
  }

  useEffect(() => {
    void refresh();
    const id = window.setInterval(() => void refresh(), 20000);
    return () => window.clearInterval(id);
  }, []);

  useEffect(() => {
    if (!open) return;
    function place() {
      const rect = buttonRef.current?.getBoundingClientRect();
      if (!rect) return;
      setPanelPos({
        top: Math.round(rect.bottom + 8),
        right: Math.round(Math.max(12, window.innerWidth - rect.right)),
      });
    }
    function onDoc(e: MouseEvent) {
      const target = e.target as Node;
      if (buttonRef.current?.contains(target)) return;
      const panel = document.querySelector(`[data-notification-panel="true"]`);
      if (panel?.contains(target)) return;
      setOpen(false);
    }
    place();
    window.addEventListener("resize", place);
    document.addEventListener("mousedown", onDoc);
    return () => {
      window.removeEventListener("resize", place);
      document.removeEventListener("mousedown", onDoc);
    };
  }, [open]);

  const panel =
    open && typeof document !== "undefined"
      ? createPortal(
          <div
            className={styles.panel}
            role="dialog"
            aria-label="Notifications"
            data-notification-panel="true"
            style={{ top: panelPos.top, right: panelPos.right }}
          >
            <div className={styles.head}>
              <strong>Notifications</strong>
              <Link to="/inbox" onClick={() => setOpen(false)}>
                Open inbox
              </Link>
            </div>
            {items.length === 0 ? <div className={styles.empty}>No unread notifications</div> : null}
            <ul className={styles.list}>
              {items.map((n) => (
                <li key={n.id}>
                  <Link
                    to={notificationHref(n)}
                    className={styles.item}
                    onClick={() => {
                      void api
                        .markNotificationRead(n.id)
                        .then(() => refresh())
                        .catch(() => undefined);
                      setOpen(false);
                    }}
                  >
                    <StatusIcon status={notificationStatus(n.kind)} />
                    <span className={styles.itemCopy}>
                      <strong>{n.title}</strong>
                      <span>{n.body}</span>
                    </span>
                  </Link>
                </li>
              ))}
            </ul>
          </div>,
          document.body,
        )
      : null;

  return (
    <div className={styles.wrap}>
      <button
        ref={buttonRef}
        type="button"
        className={styles.button}
        aria-label={count > 0 ? `Notifications, ${count} unread` : "Notifications"}
        aria-expanded={open}
        onClick={() => {
          setOpen((v) => !v);
          void refresh();
        }}
      >
        <Icon name="notifications" />
        {count > 0 ? (
          <span className={styles.badge} data-failed={failed || undefined} aria-hidden="true">
            {count > 9 ? "9+" : count}
          </span>
        ) : null}
      </button>
      {panel}
    </div>
  );
}
