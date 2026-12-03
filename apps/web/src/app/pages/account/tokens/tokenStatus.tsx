import { StatusBadge, type Status } from "@shipyard/ui";
import type { ApiToken } from "../../../api";

const TONE: Record<ApiToken["status"], Status> = { active: "success", legacy: "warning", expired: "neutral", revoked: "danger" };
const LABEL: Record<ApiToken["status"], string> = { active: "Active", legacy: "Legacy", expired: "Expired", revoked: "Revoked" };

export function TokenStatus({ token }: { token: ApiToken }) {
  return <StatusBadge status={TONE[token.status]}>{LABEL[token.status]}</StatusBadge>;
}

export function scopeSummary(token: ApiToken, orgName: (id: string) => string) {
  if (token.kind === "legacy") return token.scopes?.length ? "Registry, all organizations" : "Full account access";
  const orgs = (token.organization_ids ?? []).map(orgName).join(", ");
  const projects = token.all_projects ? "all projects" : `${token.project_ids?.length ?? 0} project${token.project_ids?.length === 1 ? "" : "s"}`;
  return `${orgs} · ${projects}`;
}
