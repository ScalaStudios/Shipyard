import { useEffect, useState } from "react";
import { Panel } from "@shipyard/ui";
import table from "../components/DataTable.module.css";
import { PageHeader } from "../components/PageHeader";
import { TableSkeleton } from "../components/TableSkeleton";
import { useWorkspace } from "../context/WorkspaceContext";
import { api, SystemInfo } from "../api";
import { formatTime } from "../lib/format";
import { usePageTitle } from "../lib/usePageTitle";
import { DefinitionList } from "./settings/Section";
import styles from "./ClusterPage.module.css";

export function ClusterPage() {
  usePageTitle("Cluster");
  const { setError } = useWorkspace();
  const [info, setInfo] = useState<SystemInfo | null>(null);

  useEffect(() => {
    void api
      .systemInfo()
      .then(setInfo)
      .catch((err) => setError(err instanceof Error ? err.message : "failed to load system info"));
  }, [setError]);

  return (
    <div className={table.stack}>
      <PageHeader title="Cluster" description="The control-plane node serving this instance and the features it has turned on." />
      <Panel title="Control plane">
        {!info ? (
          <TableSkeleton />
        ) : (
          <div className={styles.body}>
            <DefinitionList
              items={[
                { label: "Node", value: <span className="mono">{info.node_id ?? "—"}</span> },
                { label: "Up since", value: formatTime(info.started_at) },
                { label: "Release phase", value: info.phase },
                { label: "Single sign-on", value: info.oidc ? "Enabled" : "Off" },
                { label: "Secrets encryption", value: info.secrets ? "Configured" : "Not configured" },
                { label: "Open registration", value: info.allow_register ? "Anyone can sign up" : "Invite only" },
              ]}
            />
          </div>
        )}
      </Panel>
    </div>
  );
}
