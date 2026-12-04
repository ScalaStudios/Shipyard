import { FormEvent, useMemo, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { Button, EmptyState, Icon, Panel } from "@shipyard/ui";
import { DataTable } from "../components/DataTable";
import table from "../components/DataTable.module.css";
import { FormField, formStyles as form } from "../components/FormField";
import { PageHeader } from "../components/PageHeader";
import { TableSkeleton } from "../components/TableSkeleton";
import { useWorkspace } from "../context/WorkspaceContext";
import { api, type Project } from "../api";
import { formatTime, slugify } from "../lib/format";
import { usePageTitle } from "../lib/usePageTitle";

export function ProjectsPage() {
  usePageTitle("Projects");
  const navigate = useNavigate();
  const { orgs, projects, org, project, loading, setOrgID, setProjectID, refreshOrgs, refreshProjects, setError } =
    useWorkspace();
  const [params, setParams] = useSearchParams();
  const creating = !loading && orgs.length === 0 ? "org" : params.get("new");
  const closeForm = () => setParams({}, { replace: true });
  const [orgName, setOrgName] = useState("");
  const [projectName, setProjectName] = useState("");
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState(false);
  const orgURLName = slugify(orgName);
  const projectURLName = slugify(projectName);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    const list = [...projects].sort((a, b) => a.name.localeCompare(b.name));
    if (!q) return list;
    return list.filter(
      (p) =>
        p.name.toLowerCase().includes(q) ||
        p.slug.toLowerCase().includes(q) ||
        (p.description ?? "").toLowerCase().includes(q),
    );
  }, [projects, query]);

  async function createOrg(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    try {
      const res = await api.createOrg({ slug: orgURLName, name: orgName });
      setOrgName("");
      closeForm();
      await refreshOrgs();
      setOrgID(res.organization.id);
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to create organization");
    } finally {
      setBusy(false);
    }
  }

  async function createProject(event: FormEvent) {
    event.preventDefault();
    if (!org) return;
    setBusy(true);
    try {
      const res = await api.createProject(org.id, { slug: projectURLName, name: projectName });
      setProjectName("");
      closeForm();
      await refreshProjects();
      openProject(res.project);
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to create project");
    } finally {
      setBusy(false);
    }
  }

  function openProject(p: Project) {
    setProjectID(p.id);
    navigate("/pipelines");
  }

  return (
    <div className={table.stack}>
      <PageHeader
        title="Projects"
        description={org ? <>Repositories and services in <strong>{org.name}</strong>. Open one to see its pipelines.</> : "Repositories and services in this organization."}
        actions={
          org ? (
            <>
              <Link to="/projects/import">
                <Button type="button" variant="secondary">
                  Import repositories
                </Button>
              </Link>
              <Button type="button" variant="primary" icon={<Icon name="add" />} onClick={() => setParams({ new: "project" })}>
                New project
              </Button>
            </>
          ) : null
        }
      />

      {creating === "org" ? (
        <Panel title="New organization" description="Organizations group projects, members, runners and registries.">
          <form className={form.row} onSubmit={createOrg}>
            <FormField
              label="Name"
              htmlFor="org-name"
              hint={orgURLName ? <>URL name: <span className="mono">{orgURLName}</span></> : null}
            >
              <input id="org-name" className={table.input} value={orgName} onChange={(e) => setOrgName(e.target.value)} required autoFocus />
            </FormField>
            <div className={form.action}>
              {orgs.length ? (
                <Button type="button" variant="ghost" onClick={closeForm}>
                  Cancel
                </Button>
              ) : null}
              <Button type="submit" variant="primary" loading={busy} disabled={!orgURLName}>
                Create organization
              </Button>
            </div>
          </form>
        </Panel>
      ) : null}

      {creating === "project" && org ? (
        <Panel title="New project" description={<>Creates an empty project in {org.name}. To bring in existing repositories, use Import repositories.</>}>
          <form className={form.row} onSubmit={createProject}>
            <FormField
              label="Name"
              htmlFor="project-name"
              hint={projectURLName ? <>URL name: <span className="mono">{projectURLName}</span></> : null}
            >
              <input id="project-name" className={table.input} value={projectName} onChange={(e) => setProjectName(e.target.value)} required autoFocus />
            </FormField>
            <div className={form.action}>
              <Button type="button" variant="ghost" onClick={closeForm}>
                Cancel
              </Button>
              <Button type="submit" variant="primary" loading={busy} disabled={!projectURLName}>
                Create project
              </Button>
            </div>
          </form>
        </Panel>
      ) : null}

      {!org && !loading ? null : (
        <Panel>
          {loading ? (
            <TableSkeleton />
          ) : projects.length === 0 ? (
            <EmptyState
              title="No projects yet"
              description="Import every repository from a connected forge organization in one pass, or create an empty project."
              action={
                <Link to="/projects/import">
                  <Button type="button" variant="secondary">
                    Import repositories
                  </Button>
                </Link>
              }
            />
          ) : (
            <>
              <div className={table.toolbar}>
                <input
                  type="search"
                  className={table.input}
                  placeholder="Search projects"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  aria-label="Search projects"
                />
                <span className={table.muted}>
                  {filtered.length === projects.length ? `${projects.length} ${projects.length === 1 ? "project" : "projects"}` : `${filtered.length} of ${projects.length}`}
                </span>
              </div>
              {filtered.length === 0 ? (
                <EmptyState title="No matching projects" description="No project name or description matches that search." />
              ) : (
                <DataTable>
                  <thead>
                    <tr>
                      <th>Name</th>
                      <th className={table.wide}>URL name</th>
                      <th>Description</th>
                      <th className={table.wide}>Created</th>
                    </tr>
                  </thead>
                  <tbody>
                    {filtered.map((p) => (
                      <tr
                        key={p.id}
                        className={table.clickRow}
                        onClick={() => {
                          setProjectID(p.id);
                          navigate("/pipelines");
                        }}
                      >
                        <td>
                          <Link to="/pipelines" className={table.nowrap} onClick={() => setProjectID(p.id)}>
                            {p.name}
                          </Link>
                          {project?.id === p.id ? <span className={table.muted}> · current</span> : null}
                        </td>
                        <td className={`mono ${table.muted} ${table.wide}`}>{p.slug}</td>
                        <td className={table.muted}>{p.description || "—"}</td>
                        <td className={`${table.muted} ${table.wide}`}>{formatTime(p.created_at)}</td>
                      </tr>
                    ))}
                  </tbody>
                </DataTable>
              )}
            </>
          )}
        </Panel>
      )}
    </div>
  );
}
