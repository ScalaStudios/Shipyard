import { FormEvent, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Button, EmptyState, HoldToConfirm, Icon, Panel } from "@shipyard/ui";
import { DataTable } from "../../components/DataTable";
import table from "../../components/DataTable.module.css";
import { PageHeader } from "../../components/PageHeader";
import { TableSkeleton } from "../../components/TableSkeleton";
import { useWorkspace } from "../../context/WorkspaceContext";
import { api, type CreatedToken, type ServiceAccount } from "../../api";
import { formatDate, timeAgo, timeUntil } from "../../lib/format";
import { SecretReveal } from "../account/tokens/SecretReveal";
import { TokenForm } from "../account/tokens/TokenForm";
import formStyles from "../account/tokens/TokenForm.module.css";
import { TokenStatus } from "../account/tokens/tokenStatus";
import { Section } from "./Section";

const ROLES = ["viewer", "developer", "maintainer", "admin"];

export function ServiceAccountsPage() {
  const { org, setError } = useWorkspace();
  const client = useQueryClient();
  const canManage = org?.role === "owner" || org?.role === "admin";
  const accounts = useQuery({ queryKey: ["service-accounts", org?.id], queryFn: () => api.listServiceAccounts(org!.id), enabled: Boolean(org) });
  const [selected, setSelected] = useState<ServiceAccount | null>(null);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [role, setRole] = useState("developer");
  const [busy, setBusy] = useState(false);

  async function create(event: FormEvent) {
    event.preventDefault();
    if (!org) return;
    setBusy(true);
    try {
      const res = await api.createServiceAccount(org.id, { name, description, role });
      setName("");
      setDescription("");
      await client.invalidateQueries({ queryKey: ["service-accounts", org.id] });
      setSelected(res.service_account);
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to create service account");
    } finally {
      setBusy(false);
    }
  }

  if (!org) return <EmptyState title="No organization selected" />;
  if (selected) return <ServiceAccountDetail account={selected} onBack={() => setSelected(null)} canManage={canManage} />;

  const list = accounts.data?.service_accounts ?? [];
  return (
    <div className={table.stackTight}>
      <PageHeader
        title="Service accounts"
        description="Machine identities owned by the organization. They hold tokens for CI, deploy bots and integrations, keep working when people leave, and are limited by their role like any member."
      />
      <Panel>
        {accounts.isPending ? (
          <TableSkeleton />
        ) : list.length === 0 ? (
          <EmptyState title="No service accounts" description="Create one for each system that calls Shipyard, so its access can be revoked on its own." />
        ) : (
          <DataTable>
            <thead>
              <tr>
                <th>Name</th>
                <th>Role</th>
                <th>Active tokens</th>
                <th>Last used</th>
                <th>Created</th>
              </tr>
            </thead>
            <tbody>
              {list.map((sa) => (
                <tr key={sa.id} className={table.clickRow} onClick={() => setSelected(sa)}>
                  <td>
                    <button type="button" className={table.rowButton} onClick={() => setSelected(sa)}>
                      {sa.name}
                    </button>
                    {sa.description ? <div className={table.muted}>{sa.description}</div> : null}
                  </td>
                  <td className="mono">{sa.role}</td>
                  <td>{sa.token_count}</td>
                  <td>{sa.last_used_at ? timeAgo(sa.last_used_at) : <span className={table.muted}>Never</span>}</td>
                  <td>{formatDate(sa.created_at)}</td>
                </tr>
              ))}
            </tbody>
          </DataTable>
        )}
      </Panel>
      {canManage ? (
        <Section title="New service account" description="Name it after the system that will use it. The role caps every token it holds.">
          <form className={formStyles.compactForm} onSubmit={create}>
            <label className={formStyles.field}>
              <span>Name</span>
              <input value={name} onChange={(e) => setName(e.target.value.toLowerCase())} pattern="[a-z0-9][a-z0-9-]{1,38}" placeholder="release-bot" required />
              <small>Lowercase letters, digits and dashes.</small>
            </label>
            <label className={formStyles.field}>
              <span>Role</span>
              <select className={table.select} value={role} onChange={(e) => setRole(e.target.value)}>
                {ROLES.map((r) => (
                  <option key={r} value={r}>
                    {r}
                  </option>
                ))}
              </select>
            </label>
            <label className={formStyles.field}>
              <span>
                Description <em>optional</em>
              </span>
              <input value={description} onChange={(e) => setDescription(e.target.value)} maxLength={500} />
            </label>
            <div>
              <Button type="submit" variant="primary" loading={busy}>
                Create service account
              </Button>
            </div>
          </form>
        </Section>
      ) : null}
    </div>
  );
}

function ServiceAccountDetail({ account, onBack, canManage }: { account: ServiceAccount; onBack: () => void; canManage: boolean }) {
  const { org, setError } = useWorkspace();
  const client = useQueryClient();
  const orgID = org!.id;
  const tokens = useQuery({ queryKey: ["sa-tokens", account.id], queryFn: () => api.listServiceAccountTokens(orgID, account.id), enabled: canManage });
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState<CreatedToken | null>(null);

  async function remove() {
    try {
      await api.deleteServiceAccount(orgID, account.id);
      await client.invalidateQueries({ queryKey: ["service-accounts", orgID] });
      onBack();
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to delete service account");
    }
  }

  async function revoke(tokenID: string) {
    try {
      await api.revokeServiceAccountToken(orgID, account.id, tokenID);
      await client.invalidateQueries({ queryKey: ["sa-tokens", account.id] });
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to revoke token");
    }
  }

  return (
    <div className={table.stackTight}>
      <div className={table.backRow}>
        <button type="button" className={table.rowButton} onClick={onBack}>
          <Icon name="chevronLeft" size={14} /> Service accounts
        </button>
      </div>
      <PageHeader title={account.name} description={`${account.username} · ${account.role}`} />
      {created ? (
        <SecretReveal
          token={created.token}
          onDone={() => {
            setCreated(null);
            setCreating(false);
          }}
        />
      ) : creating ? (
        <TokenForm
          orgs={org ? [org] : []}
          fixedOrg={org ?? undefined}
          submitLabel="Generate token"
          onSubmit={async (input) => {
            const { organization_ids: _ignored, ...rest } = input;
            setCreated(await api.createServiceAccountToken(orgID, account.id, rest));
            await client.invalidateQueries({ queryKey: ["sa-tokens", account.id] });
          }}
        />
      ) : (
        <>
          <Panel
            title="Tokens"
            actions={
              canManage ? (
                <Button size="compact" variant="primary" icon={<Icon name="add" />} onClick={() => setCreating(true)}>
                  New token
                </Button>
              ) : null
            }
          >
            {tokens.isPending ? (
              <TableSkeleton />
            ) : (tokens.data?.tokens ?? []).length === 0 ? (
              <EmptyState title="No tokens" description="Generate a token and store it in the system that acts as this account." />
            ) : (
              <DataTable>
                <thead>
                  <tr>
                    <th>Token</th>
                    <th>Prefix</th>
                    <th>Permissions</th>
                    <th>Expires</th>
                    <th>Last used</th>
                    <th>Status</th>
                    <th aria-label="Actions" />
                  </tr>
                </thead>
                <tbody>
                  {(tokens.data?.tokens ?? []).map((t) => (
                    <tr key={t.id}>
                      <td>{t.name}</td>
                      <td className="mono">{t.prefix}…</td>
                      <td className="mono" title={(t.permissions ?? []).join(", ")}>
                        {(t.permissions ?? []).join(", ")}
                      </td>
                      <td>{timeUntil(t.expires_at)}</td>
                      <td>{t.last_used_at ? timeAgo(t.last_used_at) : "Never"}</td>
                      <td>
                        <TokenStatus token={t} />
                      </td>
                      <td className={table.actionCol}>
                        <Button size="compact" variant="dangerOutline" onClick={() => void revoke(t.id)}>
                          Revoke
                        </Button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </DataTable>
            )}
          </Panel>
          {canManage ? (
            <Section title="Delete service account" description="Deletes the account and every token it holds. Systems using its tokens fail on their next request.">
              <div>
                <HoldToConfirm doneLabel="Deleted" onConfirm={() => void remove()}>
                  Hold to delete
                </HoldToConfirm>
              </div>
            </Section>
          ) : null}
        </>
      )}
    </div>
  );
}
