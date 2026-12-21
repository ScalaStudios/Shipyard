import { FormEvent, useEffect, useMemo, useState } from "react";
import { Button, EmptyState, HoldToConfirm, Panel, Select, Tag } from "@shipyard/ui";
import { DataTable } from "../../components/DataTable";
import table from "../../components/DataTable.module.css";
import { FormField, FormToggle, formStyles as form } from "../../components/FormField";
import { PageHeader } from "../../components/PageHeader";
import { UserIdentity } from "../../components/UserIdentity";
import { useWorkspace } from "../../context/WorkspaceContext";
import { api, Member } from "../../api";
import { formatTime } from "../../lib/format";

const ROLES = ["owner", "admin", "maintainer", "developer", "viewer"];

export function MembersSettingsPage() {
  const { org, user, setError } = useWorkspace();
  const [members, setMembers] = useState<Member[]>([]);
  const [login, setLogin] = useState("");
  const [role, setRole] = useState("developer");
  const [query, setQuery] = useState("");
  const [creating, setCreating] = useState(false);
  const [busy, setBusy] = useState(false);
  const canManage = org?.role === "owner" || org?.role === "admin";

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return members;
    return members.filter(
      (m) => m.username.toLowerCase().includes(q) || (m.display_name ?? "").toLowerCase().includes(q),
    );
  }, [members, query]);

  function showMemberForm(open: boolean) {
    setCreating(open);
    setLogin("");
    setRole("developer");
  }

  async function refresh() {
    if (!org) {
      setMembers([]);
      return;
    }
    const res = await api.listMembers(org.id);
    setMembers(res.members ?? []);
  }

  useEffect(() => {
    showMemberForm(false);
    void refresh().catch((err) => setError(err instanceof Error ? err.message : "failed to load members"));
  }, [org?.id]);

  async function invite(event: FormEvent) {
    event.preventDefault();
    if (!org) return;
    setBusy(true);
    try {
      await api.addMember(org.id, { login, role });
      showMemberForm(false);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to add member");
    } finally {
      setBusy(false);
    }
  }

  async function changeRole(member: Member, next: string) {
    if (!org) return;
    setBusy(true);
    try {
      await api.addMember(org.id, { login: member.username, role: next });
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to change role");
    } finally {
      setBusy(false);
    }
  }

  async function remove(member: Member) {
    if (!org) return;
    setBusy(true);
    try {
      await api.removeMember(org.id, member.user_id);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to remove member");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className={table.stack}>
      <PageHeader
        title="Members"
        actions={canManage && (
          <FormToggle label="Add member" open={creating} disabled={busy} onToggle={showMemberForm} />
        )}
      />
      <Panel>
        {canManage && creating ? (
          <form className={form.row} onSubmit={invite}>
            <FormField label="Username or email" htmlFor="member-login">
              <input
                id="member-login"
                className={table.input}
                value={login}
                onChange={(e) => setLogin(e.target.value)}
                required
                disabled={!org}
              />
            </FormField>
            <FormField label="Role" htmlFor="member-role">
              <Select id="member-role" label="Role" value={role} onChange={setRole} disabled={!org} options={ROLES.map((r) => ({ value: r, label: r }))} />
            </FormField>
            <div className={form.action}>
              <Button type="submit" variant="primary" loading={busy} disabled={!org}>
                Add member
              </Button>
            </div>
          </form>
        ) : null}
        {!org ? (
          <EmptyState title="Select an organization" />
        ) : members.length === 0 ? (
          <EmptyState title="No members" />
        ) : (
          <>
            <div className={table.toolbar}>
              <input
                className={table.input}
                placeholder="Search members…"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                aria-label="Search members"
              />
              <span className={table.muted}>
                {filtered.length === members.length
                  ? `${members.length} ${members.length === 1 ? "member" : "members"}`
                  : `${filtered.length} of ${members.length}`}
              </span>
            </div>
            {filtered.length === 0 ? (
              <EmptyState title="No matching members" description="No username or display name matches that search." />
            ) : (
              <DataTable key={query} stacked>
                <thead>
                  <tr>
                    <th>User</th>
                    <th>Role</th>
                    <th>Joined</th>
                    <th className={table.actionCol} />
                  </tr>
                </thead>
                <tbody>
                  {filtered.map((m) => {
                    const self = m.user_id === user.id;
                    return (
                      <tr key={m.user_id}>
                        <td>
                          <UserIdentity name={m.display_name || m.username} meta={`@${m.username}`} userID={m.user_id} />
                        </td>
                        <td>
                          {canManage && !self ? (
                            <Select label={`Role for ${m.username}`} value={m.role} disabled={busy} onChange={(v) => void changeRole(m, v)} options={ROLES.map((r) => ({ value: r, label: r }))} />
                          ) : (
                            <div className={table.formRow}>
                              <span>{m.role}</span>
                              {self ? <Tag>You</Tag> : null}
                            </div>
                          )}
                        </td>
                        <td data-label="Joined" className={`${table.muted} ${table.nowrap}`}>{formatTime(m.created_at)}</td>
                        <td className={table.actionCol}>
                          {canManage && !self ? (
                            <HoldToConfirm size="sm" doneLabel="Removed" disabled={busy} onConfirm={() => void remove(m)}>
                              Hold to remove
                            </HoldToConfirm>
                          ) : null}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </DataTable>
            )}
          </>
        )}
      </Panel>
    </div>
  );
}
