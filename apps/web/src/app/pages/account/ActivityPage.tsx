import { useQuery } from "@tanstack/react-query";
import { Panel } from "@shipyard/ui";
import { AuditFeed } from "../../components/AuditFeed";
import { PageHeader } from "../../components/PageHeader";
import { TableSkeleton } from "../../components/TableSkeleton";
import { api } from "../../api";

export function ActivityPage() {
  const events = useQuery({ queryKey: ["my-activity"], queryFn: () => api.myActivity() });
  return (
    <div>
      <PageHeader title="Activity" description="The last 100 security-relevant actions taken with your account, newest first." />
      <Panel>{events.isPending ? <TableSkeleton /> : <AuditFeed events={events.data?.events ?? []} />}</Panel>
    </div>
  );
}
