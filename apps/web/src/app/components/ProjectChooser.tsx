import { Link } from "react-router-dom";
import { Button, EmptyState, Panel } from "@shipyard/ui";
import { useWorkspace } from "../context/WorkspaceContext";
import { DataTable } from "./DataTable";
import table from "./DataTable.module.css";

export function ProjectChooser({ purpose }: { purpose: string }) {
  const { org, projects, setProjectID } = useWorkspace();
  if (!org || projects.length === 0) {
    return (
      <EmptyState
        title="No projects yet"
        description={`${purpose} belong to a project. Import a repository to create one.`}
        action={
          <Link to="/projects/import">
            <Button variant="primary">Import repositories</Button>
          </Link>
        }
      />
    );
  }
  return (
    <Panel title="Choose a project" description={`${purpose} belong to a project. Pick one, or use the project filter in the top bar.`}>
      <DataTable>
        <thead>
          <tr>
            <th>Project</th>
            <th>URL name</th>
            <th>Description</th>
          </tr>
        </thead>
        <tbody>
          {projects.map((p) => (
            <tr key={p.id} className={table.clickRow} onClick={() => setProjectID(p.id)}>
              <td>
                <button type="button" className={table.rowButton} onClick={() => setProjectID(p.id)}>
                  {p.name}
                </button>
              </td>
              <td className="mono">{p.slug}</td>
              <td className={table.muted}>{p.description || "—"}</td>
            </tr>
          ))}
        </tbody>
      </DataTable>
    </Panel>
  );
}
