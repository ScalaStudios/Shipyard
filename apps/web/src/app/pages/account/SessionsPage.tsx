import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button, Panel, Tag } from "@shipyard/ui";
import { DataTable } from "../../components/DataTable";
import table from "../../components/DataTable.module.css";
import { PageHeader } from "../../components/PageHeader";
import { TableSkeleton } from "../../components/TableSkeleton";
import { useWorkspace } from "../../context/WorkspaceContext";
import { api } from "../../api";
import { describeAgent, formatDate, timeAgo } from "../../lib/format";

export function SessionsPage() {
  const { setError } = useWorkspace();
  const client = useQueryClient();
  const sessions = useQuery({ queryKey: ["sessions"], queryFn: () => api.listSessions() });
  const revoke = useMutation({
    mutationFn: (id: string) => api.revokeSession(id),
    onSuccess: () => client.invalidateQueries({ queryKey: ["sessions"] }),
    onError: (err) => setError(err instanceof Error ? err.message : "failed to revoke session"),
  });
  const list = sessions.data?.sessions ?? [];

  return (
    <div>
      <PageHeader title="Sessions" description="Browsers signed in to your account. Revoking a session signs that browser out on its next request." />
      <Panel>
        {sessions.isPending ? (
          <TableSkeleton />
        ) : (
          <DataTable stacked>
            <thead>
              <tr>
                <th>Client</th>
                <th>IP address</th>
                <th>Signed in</th>
                <th>Expires</th>
                <th aria-label="Actions" />
              </tr>
            </thead>
            <tbody>
              {list.map((s) => (
                <tr key={s.id}>
                  <td>
                    {describeAgent(s.user_agent)} {s.current ? <Tag>This browser</Tag> : null}
                  </td>
                  <td data-label="IP address" className="mono">{s.ip || "—"}</td>
                  <td data-label="Signed in" className={table.nowrap}>{timeAgo(s.created_at)}</td>
                  <td data-label="Expires" className={table.nowrap}>{formatDate(s.expires_at)}</td>
                  <td className={table.actionCol}>
                    {s.current ? null : (
                      <Button size="compact" variant="dangerOutline" loading={revoke.isPending && revoke.variables === s.id} onClick={() => revoke.mutate(s.id)}>
                        Revoke
                      </Button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </DataTable>
        )}
      </Panel>
    </div>
  );
}
