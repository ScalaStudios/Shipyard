import { useQuery } from "@tanstack/react-query";
import { EmptyState, Panel } from "@shipyard/ui";
import { AuditFeed } from "../../components/AuditFeed";
import { PageHeader } from "../../components/PageHeader";
import { TableSkeleton } from "../../components/TableSkeleton";
import { useWorkspace } from "../../context/WorkspaceContext";
import { api } from "../../api";

export function AuditLogPage() {
  const { org } = useWorkspace();
  const canRead = org?.role === "owner" || org?.role === "admin";
  const events = useQuery({ queryKey: ["org-audit", org?.id], queryFn: () => api.orgAudit(org!.id), enabled: Boolean(org) && canRead });

  return (
    <div>
      <PageHeader title="Audit log" description="Administrative changes in this organization, newest first. Only owners and admins can read it." />
      <Panel>
        {!canRead ? (
          <EmptyState title="Owners and admins only" description="Ask an organization owner for access to the audit log." />
        ) : events.isPending ? (
          <TableSkeleton />
        ) : (
          <AuditFeed events={events.data?.events ?? []} showActor />
        )}
      </Panel>
    </div>
  );
}
