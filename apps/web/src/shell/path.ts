import { NAV_ITEMS } from "./nav";

export type PathSegment = {
  label: string;
  to?: string;
};

const LABELS: Record<string, string> = {
  account: "Settings",
  organization: "Organization",
  admin: "Instance",
  tokens: "Access tokens",
  new: "New token",
  sessions: "Sessions",
  appearance: "Appearance",
  activity: "Activity",
  "service-accounts": "Service accounts",
  audit: "Audit log",
  secrets: "Secrets",
  integrations: "Integrations",
  webhooks: "Webhooks",
  notifications: "Notifications",
  authentication: "Authentication",
  users: "Users",
  import: "Import",
  "get-started": "Get started",
  inbox: "Inbox",
};

const ID = /^[0-9a-f]{8}-[0-9a-f-]{27,}$/i;

export function buildPathSegments({ orgSlug, pathname }: { orgSlug?: string; pathname: string }): PathSegment[] {
  const parts = pathname.split("/").filter(Boolean);
  const personal = parts[0] === "account" || parts[0] === "admin" || parts[0] === "inbox";
  const segments: PathSegment[] = personal ? [] : [{ label: orgSlug || "Shipyard", to: orgSlug ? "/projects" : undefined }];
  if (parts.length === 0) return [...segments, { label: "Overview" }];
  let path = "";
  parts.forEach((part, index) => {
    path += `/${part}`;
    if (part === "runs" && ID.test(parts[index + 1] ?? "")) return;
    const nav = index === 0 ? NAV_ITEMS.find((item) => item.to === path) : undefined;
    const label = nav?.label ?? LABELS[part] ?? (ID.test(part) ? (parts[index - 1] === "runs" ? "Run" : "Details") : part.replace(/-/g, " "));
    segments.push({ label, to: path });
  });
  return segments;
}
