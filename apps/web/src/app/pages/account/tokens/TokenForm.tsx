import { FormEvent, useMemo, useState } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";
import { Button, Icon } from "@shipyard/ui";
import { api, type Organization, type PermissionDefinition, type TokenInput } from "../../../api";
import { formatDate } from "../../../lib/format";
import styles from "./TokenForm.module.css";

const EXPIRY_PRESETS = [7, 30, 60, 90, 180, 365];

const PRESETS: { id: string; label: string; permissions: string[] }[] = [
  { id: "read", label: "Read only", permissions: ["projects:read", "pipelines:read", "logs:read", "releases:read", "deployments:read", "registry:read"] },
  { id: "ci", label: "Trigger pipelines", permissions: ["pipelines:run", "logs:read"] },
  { id: "registry", label: "Publish packages", permissions: ["registry:write"] },
  { id: "deploy", label: "Deploy releases", permissions: ["releases:write", "deployments:write"] },
];

export function expand(defs: PermissionDefinition[], granted: string[]): Set<string> {
  const byID = new Map(defs.map((d) => [d.id, d]));
  const out = new Set<string>();
  const walk = (id: string) => {
    if (out.has(id) || !byID.has(id)) return;
    out.add(id);
    byID.get(id)?.implies?.forEach(walk);
  };
  granted.forEach(walk);
  return out;
}

export function TokenForm({
  orgs,
  fixedOrg,
  submitLabel,
  onSubmit,
}: {
  orgs: Organization[];
  fixedOrg?: Organization;
  submitLabel: string;
  onSubmit: (input: TokenInput) => Promise<void>;
}) {
  const defs = useQuery({ queryKey: ["permissions"], queryFn: () => api.listPermissions(), staleTime: Infinity });
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [days, setDays] = useState<number | "custom">(30);
  const [customDate, setCustomDate] = useState("");
  const [orgIDs, setOrgIDs] = useState<string[]>(fixedOrg ? [fixedOrg.id] : orgs.length === 1 ? [orgs[0].id] : []);
  const [allProjects, setAllProjects] = useState(false);
  const [projectIDs, setProjectIDs] = useState<string[]>([]);
  const [restrictEnvs, setRestrictEnvs] = useState(false);
  const [envIDs, setEnvIDs] = useState<string[]>([]);
  const [granted, setGranted] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const permissions = defs.data?.permissions ?? [];
  const effective = useMemo(() => expand(permissions, granted), [permissions, granted]);
  const groups = useMemo(() => {
    const out = new Map<string, PermissionDefinition[]>();
    permissions.forEach((d) => out.set(d.group, [...(out.get(d.group) ?? []), d]));
    return [...out.entries()];
  }, [permissions]);

  const selectableOrgs = fixedOrg ? [fixedOrg] : orgs;
  const projectQueries = useQueries({
    queries: orgIDs.map((id) => ({ queryKey: ["projects", id], queryFn: () => api.listProjects(id) })),
  });
  const projectsByOrg = orgIDs.map((id, i) => ({
    org: selectableOrgs.find((o) => o.id === id),
    projects: projectQueries[i]?.data?.projects ?? [],
  }));
  const allProjectRows = projectsByOrg.flatMap((g) => g.projects.map((p) => ({ ...p, orgID: g.org?.id ?? "" })));
  const envScoped = ["deployments:write", "secrets:write"].some((p) => effective.has(p));
  const envProjects = allProjects ? allProjectRows : allProjectRows.filter((p) => projectIDs.includes(p.id));
  const envQueries = useQueries({
    queries: (envScoped && restrictEnvs ? envProjects : []).map((p) => ({
      queryKey: ["environments", p.id],
      queryFn: () => api.listEnvironments(p.orgID, p.id),
    })),
  });
  const envRows = envProjects.flatMap((p, i) => (envQueries[i]?.data?.environments ?? []).map((e) => ({ ...e, projectName: p.name })));

  const expiresAt = useMemo(() => {
    if (days === "custom") return customDate ? new Date(`${customDate}T23:59:59`) : null;
    return new Date(Date.now() + days * 86400000);
  }, [days, customDate]);

  const problems = [
    !name.trim() ? "Name the token" : "",
    granted.length === 0 ? "Choose at least one permission" : "",
    orgIDs.length === 0 ? "Choose an organization" : "",
    !allProjects && projectIDs.length === 0 ? "Choose projects or allow all projects" : "",
    !expiresAt || expiresAt.getTime() <= Date.now() ? "Pick an expiration date in the future" : "",
    envScoped && restrictEnvs && envIDs.length === 0 ? "Choose at least one environment" : "",
  ].filter(Boolean);

  function toggle(list: string[], id: string, set: (v: string[]) => void) {
    set(list.includes(id) ? list.filter((x) => x !== id) : [...list, id]);
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (problems.length || !expiresAt) return;
    setBusy(true);
    setError("");
    try {
      await onSubmit({
        name: name.trim(),
        description: description.trim(),
        permissions: granted,
        organization_ids: orgIDs,
        project_ids: allProjects ? [] : projectIDs,
        all_projects: allProjects,
        environment_ids: envScoped && restrictEnvs ? envIDs : [],
        expires_at: expiresAt.toISOString(),
      });
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to create token");
      setBusy(false);
    }
  }

  const sensitive = permissions.filter((d) => d.sensitive && effective.has(d.id));
  const orgNames = orgIDs.map((id) => selectableOrgs.find((o) => o.id === id)?.name ?? id);

  return (
    <form className={styles.layout} onSubmit={submit}>
      <div className={styles.form}>
        <fieldset className={styles.block}>
          <legend>Token</legend>
          <label className={styles.field}>
            <span>Name</span>
            <input value={name} onChange={(e) => setName(e.target.value)} maxLength={120} placeholder="release-bot on ci.example.com" required />
          </label>
          <label className={styles.field}>
            <span>
              Description <em>optional</em>
            </span>
            <textarea value={description} onChange={(e) => setDescription(e.target.value)} maxLength={500} rows={2} placeholder="What uses this token and who to ask before revoking it." />
          </label>
          <div className={styles.field}>
            <span id="expiry-label">Expiration</span>
            <div className={styles.segmented} role="radiogroup" aria-labelledby="expiry-label">
              {EXPIRY_PRESETS.map((d) => (
                <button key={d} type="button" role="radio" aria-checked={days === d} onClick={() => setDays(d)}>
                  {d === 365 ? "1 year" : `${d} days`}
                </button>
              ))}
              <button type="button" role="radio" aria-checked={days === "custom"} onClick={() => setDays("custom")}>
                Custom
              </button>
            </div>
            {days === "custom" ? (
              <input
                type="date"
                aria-label="Expiration date"
                value={customDate}
                min={new Date(Date.now() + 86400000).toISOString().slice(0, 10)}
                max={new Date(Date.now() + 365 * 86400000).toISOString().slice(0, 10)}
                onChange={(e) => setCustomDate(e.target.value)}
              />
            ) : null}
            <small>{expiresAt ? `Expires ${formatDate(expiresAt.toISOString())}.` : "Pick a date."} Tokens cannot outlive one year.</small>
          </div>
        </fieldset>

        <fieldset className={styles.block}>
          <legend>Resource access</legend>
          {fixedOrg ? null : (
            <div className={styles.field}>
              <span>Organizations</span>
              <div className={styles.checkList}>
                {orgs.map((o) => (
                  <label key={o.id} className={styles.check}>
                    <input type="checkbox" checked={orgIDs.includes(o.id)} onChange={() => toggle(orgIDs, o.id, setOrgIDs)} />
                    <span>{o.name}</span>
                    <small className="mono">{o.role}</small>
                  </label>
                ))}
              </div>
            </div>
          )}
          <div className={styles.field}>
            <span id="project-mode">Projects</span>
            <div className={styles.radioList} role="radiogroup" aria-labelledby="project-mode">
              <label className={styles.check}>
                <input type="radio" name="projects" checked={!allProjects} onChange={() => setAllProjects(false)} />
                <span>Only selected projects</span>
              </label>
              <label className={styles.check}>
                <input type="radio" name="projects" checked={allProjects} onChange={() => setAllProjects(true)} />
                <span>All projects, including projects created later</span>
              </label>
            </div>
            {allProjects ? null : orgIDs.length === 0 ? (
              <small>Choose an organization first.</small>
            ) : (
              <div className={styles.checkList}>
                {projectsByOrg.map((g) =>
                  g.projects.map((p) => (
                    <label key={p.id} className={styles.check}>
                      <input type="checkbox" checked={projectIDs.includes(p.id)} onChange={() => toggle(projectIDs, p.id, setProjectIDs)} />
                      <span>{p.name}</span>
                      <small className="mono">
                        {g.org?.slug}/{p.slug}
                      </small>
                    </label>
                  )),
                )}
              </div>
            )}
          </div>
          {envScoped ? (
            <div className={styles.field}>
              <span id="env-mode">Environments</span>
              <div className={styles.radioList} role="radiogroup" aria-labelledby="env-mode">
                <label className={styles.check}>
                  <input type="radio" name="envs" checked={!restrictEnvs} onChange={() => setRestrictEnvs(false)} />
                  <span>All environments in the selected projects</span>
                </label>
                <label className={styles.check}>
                  <input type="radio" name="envs" checked={restrictEnvs} onChange={() => setRestrictEnvs(true)} />
                  <span>Only selected environments</span>
                </label>
              </div>
              {restrictEnvs ? (
                envRows.length === 0 ? (
                  <small>No environments in the selected projects.</small>
                ) : (
                  <div className={styles.checkList}>
                    {envRows.map((e) => (
                      <label key={e.id} className={styles.check}>
                        <input type="checkbox" checked={envIDs.includes(e.id)} onChange={() => toggle(envIDs, e.id, setEnvIDs)} />
                        <span>{e.name}</span>
                        <small>{e.projectName}</small>
                      </label>
                    ))}
                  </div>
                )
              ) : null}
            </div>
          ) : null}
        </fieldset>

        <fieldset className={styles.block}>
          <legend>Permissions</legend>
          <div className={styles.presets}>
            <span>Start from</span>
            {PRESETS.map((p) => (
              <button key={p.id} type="button" onClick={() => setGranted(p.permissions)}>
                {p.label}
              </button>
            ))}
            {granted.length ? (
              <button type="button" onClick={() => setGranted([])}>
                Clear
              </button>
            ) : null}
          </div>
          {groups.map(([group, items]) => (
            <div key={group} className={styles.group}>
              <h3>{group}</h3>
              {items.map((d) => {
                const direct = granted.includes(d.id);
                const implied = !direct && effective.has(d.id);
                return (
                  <label key={d.id} className={styles.permission} data-implied={implied || undefined}>
                    <input type="checkbox" checked={direct || implied} disabled={implied} onChange={() => toggle(granted, d.id, setGranted)} />
                    <span className={styles.permText}>
                      <span className={styles.permLabel}>
                        {d.label}
                        {d.sensitive ? <span className={styles.sensitive}>Sensitive</span> : null}
                      </span>
                      <span className={styles.permDesc}>{implied ? "Included by another permission you selected." : d.description}</span>
                    </span>
                    <code>{d.id}</code>
                  </label>
                );
              })}
            </div>
          ))}
        </fieldset>
      </div>

      <aside className={styles.summary} aria-label="Summary">
        <h2>Summary</h2>
        <dl>
          <dt>Name</dt>
          <dd>{name.trim() || "—"}</dd>
          <dt>Expires</dt>
          <dd>{expiresAt ? formatDate(expiresAt.toISOString()) : "—"}</dd>
          <dt>Organizations</dt>
          <dd>{orgNames.length ? orgNames.join(", ") : "—"}</dd>
          <dt>Projects</dt>
          <dd>{allProjects ? "All, including future projects" : projectIDs.length ? `${projectIDs.length} selected` : "—"}</dd>
          {envScoped ? (
            <>
              <dt>Environments</dt>
              <dd>{restrictEnvs ? `${envIDs.length} selected` : "All"}</dd>
            </>
          ) : null}
          <dt>Permissions</dt>
          <dd>
            {effective.size ? (
              <ul className={styles.permSummary}>
                {[...effective].sort().map((id) => (
                  <li key={id} className="mono">
                    {id}
                  </li>
                ))}
              </ul>
            ) : (
              "—"
            )}
          </dd>
        </dl>
        {sensitive.length ? (
          <p className={styles.warning}>
            <Icon name="warning" />
            <span>Grants {sensitive.map((d) => d.label.toLowerCase()).join(", ")}. Store it in a secret manager.</span>
          </p>
        ) : null}
        <p className={styles.note}>The token can never do more than your own role allows, and loses access when your role changes.</p>
        {error ? (
          <p className={styles.error} role="alert">
            {error}
          </p>
        ) : null}
        {problems.length ? <p className={styles.todo}>{problems[0]}.</p> : null}
        <Button type="submit" variant="primary" loading={busy} disabled={problems.length > 0}>
          {submitLabel}
        </Button>
      </aside>
    </form>
  );
}
