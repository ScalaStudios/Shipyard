import { EmptyState } from "@shipyard/ui";
import type { AuditEvent } from "../api";
import { describeAgent, formatTime } from "../lib/format";
import { usePagination } from "./DataTable";
import styles from "./AuditFeed.module.css";

const PHRASES: Record<string, string> = {
  "user.login": "Signed in",
  "user.registered": "Created the account",
  "token.created": "Created token",
  "token.updated": "Renamed token",
  "token.rotated": "Rotated token",
  "token.revoked": "Revoked token",
  "session.revoked": "Revoked a session",
  "organization.created": "Created organization",
  "project.created": "Created project",
  "service_account.created": "Created service account",
  "service_account.deleted": "Deleted service account",
  "service_account.token_created": "Created service account token",
  "service_account.token_revoked": "Revoked service account token",
};

function describe(event: AuditEvent) {
  const phrase = PHRASES[event.action] ?? event.action.replace(/[._]/g, " ");
  const meta = event.metadata ?? {};
  const subject = typeof meta.name === "string" ? meta.name : typeof meta.slug === "string" ? meta.slug : typeof meta.service_account === "string" ? meta.service_account : "";
  return { phrase, subject };
}

export function AuditFeed({ events, showActor }: { events: AuditEvent[]; showActor?: boolean }) {
  const { visible, controls } = usePagination(events);
  if (events.length === 0) {
    return <EmptyState title="No activity yet" description="Sign-ins, token changes and administrative actions appear here." />;
  }
  return (
    <>
      <ol className={styles.feed}>
        {visible.map((event) => {
          const { phrase, subject } = describe(event);
          return (
            <li key={event.id} className={styles.item}>
              <time className={styles.time} dateTime={event.occurred_at}>
                {formatTime(event.occurred_at)}
              </time>
              <span className={styles.text}>
                {showActor ? <strong>{event.actor_name || "System"} </strong> : null}
                {showActor ? phrase.charAt(0).toLowerCase() + phrase.slice(1) : phrase}
                {subject ? <span className={styles.subject}> {subject}</span> : null}
              </span>
              <span className={styles.meta}>
                {event.ip ? <span className="mono">{event.ip}</span> : null}
                {event.user_agent ? <span>{describeAgent(event.user_agent)}</span> : null}
              </span>
            </li>
          );
        })}
      </ol>
      {controls}
    </>
  );
}
