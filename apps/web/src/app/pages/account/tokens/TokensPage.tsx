import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { Button, EmptyState, Icon, Panel } from "@shipyard/ui";
import { DataTable } from "../../../components/DataTable";
import table from "../../../components/DataTable.module.css";
import { PageHeader } from "../../../components/PageHeader";
import { TableSkeleton } from "../../../components/TableSkeleton";
import { useWorkspace } from "../../../context/WorkspaceContext";
import { api } from "../../../api";
import { timeAgo, timeUntil } from "../../../lib/format";
import { scopeSummary, TokenStatus } from "./tokenStatus";
import styles from "./TokensPage.module.css";

export function TokensPage() {
  const { orgs } = useWorkspace();
  const navigate = useNavigate();
  const [showRevoked, setShowRevoked] = useState(false);
  const [query, setQuery] = useState("");
  const tokens = useQuery({ queryKey: ["tokens", showRevoked], queryFn: () => api.listTokens(showRevoked) });
  const orgName = (id: string) => orgs.find((o) => o.id === id)?.name ?? "Unknown organization";
  const needle = query.trim().toLowerCase();
  const list = (tokens.data?.tokens ?? []).filter(
    (t) => !needle || t.name.toLowerCase().includes(needle) || t.prefix.toLowerCase().includes(needle) || (t.permissions ?? []).some((p) => p.includes(needle)),
  );
  const legacy = (tokens.data?.tokens ?? []).filter((t) => t.status === "legacy").length;

  return (
    <div className={table.stackTight}>
      <PageHeader
        title="Access tokens"
        description="Personal access tokens for the API, CLI, registries and automation. Each token is limited to the organizations, projects and permissions you choose."
        actions={
          <Button variant="primary" icon={<Icon name="add" />} onClick={() => navigate("/account/tokens/new")}>
            New token
          </Button>
        }
      />
      {legacy ? (
        <div className={styles.legacy} role="note">
          <Icon name="warning" />
          <span>
            {legacy === 1 ? "1 legacy token has" : `${legacy} legacy tokens have`} the same access as your account. Replace {legacy === 1 ? "it" : "them"} with a fine-grained token, then revoke the old one.
          </span>
        </div>
      ) : null}
      <Panel>
        <div className={table.toolbar}>
          <input className={`${table.input} ${styles.search}`} type="search" placeholder="Filter by name, prefix or permission" aria-label="Filter tokens" value={query} onChange={(e) => setQuery(e.target.value)} />
          <label className={styles.toggle}>
            <input type="checkbox" checked={showRevoked} onChange={(e) => setShowRevoked(e.target.checked)} />
            Show revoked
          </label>
        </div>
        {tokens.isPending ? (
          <TableSkeleton />
        ) : tokens.isError ? (
          <EmptyState title="Tokens could not be loaded" description={tokens.error instanceof Error ? tokens.error.message : undefined} />
        ) : list.length === 0 ? (
          <EmptyState
            icon="tokens"
            title={needle ? "No tokens match" : "No access tokens"}
            description={needle ? "Try a different name, prefix or permission." : "Create a token to call the API from scripts, CI or the CLI."}
          />
        ) : (
          <DataTable stacked key={`${showRevoked}:${query}`}>
            <thead>
              <tr>
                <th>Token</th>
                <th>Prefix</th>
                <th>Access</th>
                <th>Permissions</th>
                <th>Expires</th>
                <th>Last used</th>
                <th>Status</th>
              </tr>
            </thead>
            <tbody>
              {list.map((t) => (
                <tr key={t.id} className={table.clickRow}>
                  <td>
                    <Link to={`/account/tokens/${t.id}`} className={styles.name}>
                      {t.name}
                    </Link>
                    {t.description ? <div className={styles.desc}>{t.description}</div> : null}
                  </td>
                  <td data-label="Prefix" className="mono">{t.prefix}…</td>
                  <td data-label="Access" className={styles.scope}>{scopeSummary(t, orgName)}</td>
                  <td data-label="Permissions">{t.kind === "legacy" ? <span className={table.muted}>Not limited</span> : <span title={(t.permissions ?? []).join(", ")}>{t.permissions?.length ?? 0}</span>}</td>
                  <td data-label="Expires">{timeUntil(t.expires_at)}</td>
                  <td data-label="Last used" className={table.nowrap}>{t.last_used_at ? timeAgo(t.last_used_at) : <span className={table.muted}>Never</span>}</td>
                  <td>
                    <TokenStatus token={t} />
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
