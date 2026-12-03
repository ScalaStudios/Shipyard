import { FormEvent, useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button, EmptyState, HoldToConfirm, Icon } from "@shipyard/ui";
import table from "../../../components/DataTable.module.css";
import { PageHeader } from "../../../components/PageHeader";
import { TableSkeleton } from "../../../components/TableSkeleton";
import { useWorkspace } from "../../../context/WorkspaceContext";
import { api, type CreatedToken } from "../../../api";
import { formatDate, formatTime, timeAgo, timeUntil } from "../../../lib/format";
import { DefinitionList, Section } from "../../settings/Section";
import { SecretReveal } from "./SecretReveal";
import { expand } from "./TokenForm";
import formStyles from "./TokenForm.module.css";
import { TokenStatus } from "./tokenStatus";

export function TokenDetailPage() {
  const { tokenId = "" } = useParams();
  const { orgs, setError } = useWorkspace();
  const navigate = useNavigate();
  const client = useQueryClient();
  const query = useQuery({ queryKey: ["token", tokenId], queryFn: () => api.getToken(tokenId) });
  const defs = useQuery({ queryKey: ["permissions"], queryFn: () => api.listPermissions(), staleTime: Infinity });
  const token = query.data?.token;
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [saving, setSaving] = useState(false);
  const [rotating, setRotating] = useState(false);
  const [rotated, setRotated] = useState<CreatedToken | null>(null);

  useEffect(() => {
    if (token) {
      setName(token.name);
      setDescription(token.description);
    }
  }, [token]);

  const orgIDs = token?.organization_ids ?? [];
  const projectQueries = useQueries({
    queries: (token && !token.all_projects ? orgIDs : []).map((id) => ({ queryKey: ["projects", id], queryFn: () => api.listProjects(id) })),
  });
  const projectNames = new Map(projectQueries.flatMap((q) => q.data?.projects ?? []).map((p) => [p.id, p.name]));

  if (rotated) {
    return (
      <div>
        <PageHeader title={rotated.api_token.name} description={`New prefix ${rotated.prefix}. The previous token stopped working immediately.`} />
        <SecretReveal
          token={rotated.token}
          doneLabel="Go to token"
          onDone={() => {
            setRotated(null);
            navigate(`/account/tokens/${rotated.api_token.id}`, { replace: true });
          }}
        />
      </div>
    );
  }

  if (query.isPending) return <TableSkeleton />;
  if (!token) {
    return <EmptyState title="Token not found" description="It may belong to another account." action={<Link to="/account/tokens">Back to tokens</Link>} />;
  }

  const active = token.status === "active" || token.status === "legacy";
  const effective = [...expand(defs.data?.permissions ?? [], token.permissions ?? [])].sort();
  const orgName = (id: string) => orgs.find((o) => o.id === id)?.name ?? id;

  async function save(event: FormEvent) {
    event.preventDefault();
    setSaving(true);
    try {
      await api.updateToken(tokenId, { name, description });
      await client.invalidateQueries({ queryKey: ["token", tokenId] });
      await client.invalidateQueries({ queryKey: ["tokens"] });
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to save token");
    } finally {
      setSaving(false);
    }
  }

  async function rotate() {
    setRotating(true);
    try {
      const res = await api.rotateToken(tokenId);
      await client.invalidateQueries({ queryKey: ["tokens"] });
      setRotated(res);
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to rotate token");
    } finally {
      setRotating(false);
    }
  }

  async function revoke() {
    try {
      await api.revokeToken(tokenId);
      await client.invalidateQueries({ queryKey: ["tokens"] });
      navigate("/account/tokens");
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to revoke token");
    }
  }

  return (
    <div>
      <div className={table.backRow}>
        <Link to="/account/tokens">
          <Icon name="chevronLeft" size={14} /> Access tokens
        </Link>
      </div>
      <PageHeader title={token.name} description={token.description || undefined} actions={<TokenStatus token={token} />} />

      <Section title="Details">
        <DefinitionList
          items={[
            { label: "Prefix", value: <span className="mono">{token.prefix}…</span> },
            { label: "Type", value: token.kind === "legacy" ? "Legacy, created before fine-grained tokens" : "Fine-grained" },
            { label: "Created", value: formatTime(token.created_at) },
            { label: "Expires", value: token.expires_at ? `${formatDate(token.expires_at)} (${timeUntil(token.expires_at).toLowerCase()})` : "Never" },
            {
              label: "Last used",
              value: token.last_used_at ? `${timeAgo(token.last_used_at)}${token.last_used_ip ? ` from ${token.last_used_ip}` : ""}` : "Never used",
            },
            ...(token.rotated_from ? [{ label: "Replaces", value: <Link to={`/account/tokens/${token.rotated_from}`}>Previous token</Link> }] : []),
            ...(token.revoked_at ? [{ label: "Revoked", value: formatTime(token.revoked_at) }] : []),
          ]}
        />
      </Section>

      <Section
        title="Access"
        description={
          token.kind === "legacy"
            ? "Legacy tokens act with your full account access, including instance administration if you have it."
            : "The token's limits. What it can do is also capped by your current role in each organization."
        }
      >
        {token.kind === "legacy" ? (
          <DefinitionList items={[{ label: "Scopes", value: token.scopes?.length ? token.scopes.join(", ") : "Everything your account can do" }]} />
        ) : (
          <DefinitionList
            items={[
              { label: "Organizations", value: orgIDs.map(orgName).join(", ") },
              {
                label: "Projects",
                value: token.all_projects ? "All projects, including ones created later" : (token.project_ids ?? []).map((id) => projectNames.get(id) ?? id).join(", "),
              },
              { label: "Environments", value: token.environment_ids?.length ? `${token.environment_ids.length} selected` : "All in the selected projects" },
              { label: "Granted", value: <span className="mono">{(token.permissions ?? []).join(", ")}</span> },
              { label: "Effective", value: <span className="mono">{effective.join(", ")}</span> },
            ]}
          />
        )}
      </Section>

      {active ? (
        <Section title="Name and description">
          <form className={formStyles.compactForm} onSubmit={save}>
            <label className={formStyles.field}>
              <span>Name</span>
              <input value={name} onChange={(e) => setName(e.target.value)} maxLength={120} required />
            </label>
            <label className={formStyles.field}>
              <span>Description</span>
              <textarea value={description} onChange={(e) => setDescription(e.target.value)} maxLength={500} rows={2} />
            </label>
            <div>
              <Button type="submit" loading={saving} disabled={name.trim() === token.name && description === token.description}>
                Save
              </Button>
            </div>
          </form>
        </Section>
      ) : null}

      {active ? (
        <Section
          title={token.kind === "legacy" ? "Replace or revoke" : "Rotate or revoke"}
          description={
            token.kind === "legacy"
              ? "Legacy tokens cannot be rotated. Create a fine-grained token for the same job, switch the job over, then revoke this one."
              : "Rotating issues a new secret with the same access and lifetime, and revokes this one at once. Revoking is permanent."
          }
        >
          <div className={table.formRow}>
            {token.kind === "legacy" ? (
              <Button variant="secondary" icon={<Icon name="add" />} onClick={() => navigate("/account/tokens/new")}>
                New fine-grained token
              </Button>
            ) : (
              <Button variant="secondary" icon={<Icon name="rotate" />} loading={rotating} onClick={() => void rotate()}>
                Rotate token
              </Button>
            )}
            <HoldToConfirm doneLabel="Revoked" onConfirm={() => void revoke()}>
              Hold to revoke
            </HoldToConfirm>
          </div>
        </Section>
      ) : null}
    </div>
  );
}
