import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { Button, EmptyState, Panel, Segmented, StatusIcon } from "@shipyard/ui";
import { usePagination } from "../components/DataTable";
import table from "../components/DataTable.module.css";
import { PageHeader } from "../components/PageHeader";
import { TableSkeleton } from "../components/TableSkeleton";
import { useWorkspace } from "../context/WorkspaceContext";
import { api, AppNotification } from "../api";
import { formatTime, notificationStatus, timeAgo } from "../lib/format";
import { notificationHref } from "../lib/notificationHref";
import { usePageTitle } from "../lib/usePageTitle";
import styles from "./InboxPage.module.css";

export function InboxPage() {
  usePageTitle("Inbox");
  const { setError } = useWorkspace();
  const [items, setItems] = useState<AppNotification[]>([]);
  const [unread, setUnread] = useState(0);
  const [filter, setFilter] = useState<"all" | "unread">("all");
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);

  async function refresh() {
    try {
      const res = await api.listNotifications();
      setItems(res.notifications ?? []);
      setUnread(res.unread_count ?? 0);
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void refresh().catch((err) => setError(err instanceof Error ? err.message : "failed to load notifications"));
  }, [setError]);

  async function markAll() {
    setBusy(true);
    try {
      await api.markAllNotificationsRead();
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to mark notifications read");
    } finally {
      setBusy(false);
    }
  }

  function open(n: AppNotification) {
    if (n.read_at) return;
    void api
      .markNotificationRead(n.id)
      .then(() => refresh())
      .catch(() => undefined);
  }

  const shown = filter === "unread" ? items.filter((n) => !n.read_at) : items;

  const { visible, controls, reset } = usePagination(shown);

  return (
    <div className={table.stack}>
      <PageHeader
        title="Inbox"
        description="Run and deployment events from your organizations. Opening one marks it read."
        actions={
          <Button type="button" variant="secondary" loading={busy} disabled={unread === 0} onClick={() => void markAll()}>
            Mark all read
          </Button>
        }
      />
      <Panel
        title={filter === "unread" ? "Unread" : "All notifications"}
        count={filter === "unread" ? unread : items.length}
        actions={
          <Segmented
            label="Show"
            value={filter}
            onChange={(value) => {
              setFilter(value);
              reset();
            }}
            options={[
              { value: "all", label: "All" },
              { value: "unread", label: "Unread" },
            ]}
          />
        }
      >
        {loading ? (
          <TableSkeleton />
        ) : shown.length === 0 ? (
          <EmptyState
            title={filter === "unread" ? "Nothing unread" : "No notifications yet"}
            description={filter === "unread" ? "You have read everything in your inbox." : "Pipeline runs and deployments in your organizations show up here."}
          />
        ) : (
          <ul className={styles.list}>
            {visible.map((n) => (
              <li key={n.id}>
                <Link to={notificationHref(n)} className={styles.row} data-unread={!n.read_at || undefined} onClick={() => open(n)}>
                  <StatusIcon status={notificationStatus(n.kind)} />
                  <span className={styles.copy}>
                    <span className={styles.title}>{n.title}</span>
                    {n.body ? <span className={styles.body}>{n.body}</span> : null}
                  </span>
                  <time className={styles.time} dateTime={n.created_at} title={formatTime(n.created_at)}>
                    {timeAgo(n.created_at)}
                  </time>
                  {n.read_at ? null : (
                    <span className={styles.dot}>
                      <span className="sr-only">Unread</span>
                    </span>
                  )}
                </Link>
              </li>
            ))}
          </ul>
        )}
        {!loading && controls}
      </Panel>
    </div>
  );
}
