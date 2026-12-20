import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { api, type Organization, type Project, type User } from "../api";

const ORG_KEY = "shipyard.selectedOrgId";
const PROJECT_KEY = "shipyard.selectedProjectId";

type WorkspaceContextValue = {
  user: User;
  orgs: Organization[];
  projects: Project[];
  org: Organization | null;
  project: Project | null;
  loading: boolean;
  error: string;
  setOrgID: (id: string) => void;
  setProjectID: (id: string) => void;
  refreshOrgs: () => Promise<void>;
  refreshProjects: () => Promise<void>;
  clearError: () => void;
  setError: (message: string) => void;
};

const WorkspaceContext = createContext<WorkspaceContextValue | null>(null);

export function WorkspaceProvider({ user, children }: { user: User; children: ReactNode }) {
  const [orgs, setOrgs] = useState<Organization[]>([]);
  const [projects, setProjects] = useState<Project[]>([]);
  const [orgID, setOrgIDState] = useState(() => localStorage.getItem(ORG_KEY) ?? "");
  const [projectID, setProjectIDState] = useState(() => localStorage.getItem(PROJECT_KEY) ?? "");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  const org = useMemo(() => {
    if (orgID) {
      const match = orgs.find((o) => o.id === orgID);
      if (match) return match;
    }
    return orgs[0] ?? null;
  }, [orgs, orgID]);

  const project = useMemo(() => {
    if (!projectID) return null;
    return projects.find((p) => p.id === projectID) ?? null;
  }, [projects, projectID]);

  const refreshOrgs = useCallback(async () => {
    const res = await api.listOrgs();
    setOrgs(res.organizations ?? []);
  }, []);

  const currentOrgID = useRef(org?.id);
  const projectRequest = useRef(0);
  const refreshProjects = useCallback(async () => {
    if (!org || org.id !== currentOrgID.current) return;
    const request = ++projectRequest.current;
    try {
      const res = await api.listProjects(org.id);
      if (request === projectRequest.current && org.id === currentOrgID.current) setProjects(res.projects ?? []);
    } catch (err) {
      if (request === projectRequest.current && org.id === currentOrgID.current) throw err;
    }
  }, [org]);

  useEffect(() => {
    setLoading(true);
    void refreshOrgs()
      .catch((err) => setError(err instanceof Error ? err.message : "failed to load organizations"))
      .finally(() => setLoading(false));
  }, [refreshOrgs]);

  useEffect(() => {
    currentOrgID.current = org?.id;
    if (!org) {
      projectRequest.current++;
      setProjects([]);
      return;
    }
    localStorage.setItem(ORG_KEY, org.id);
    setOrgIDState(org.id);
    void refreshProjects().catch((err) => setError(err instanceof Error ? err.message : "failed to load projects"));
  }, [org, refreshProjects]);

  useEffect(() => {
    if (!projectID) return;
    if (projects.length === 0) return;
    if (!projects.some((p) => p.id === projectID)) {
      setProjectIDState("");
      localStorage.removeItem(PROJECT_KEY);
    }
  }, [projects, projectID]);

  useEffect(() => {
    if (project) localStorage.setItem(PROJECT_KEY, project.id);
  }, [project]);

  const setOrgID = useCallback((id: string) => {
    if (id === currentOrgID.current) return;
    currentOrgID.current = id;
    projectRequest.current++;
    setProjects([]);
    setOrgIDState(id);
    setProjectIDState("");
    localStorage.setItem(ORG_KEY, id);
    localStorage.removeItem(PROJECT_KEY);
  }, []);

  const setProjectID = useCallback((id: string) => {
    setProjectIDState(id);
    if (id) localStorage.setItem(PROJECT_KEY, id);
    else localStorage.removeItem(PROJECT_KEY);
  }, []);

  const value = useMemo<WorkspaceContextValue>(
    () => ({
      user,
      orgs,
      projects,
      org,
      project,
      loading,
      error,
      setOrgID,
      setProjectID,
      refreshOrgs,
      refreshProjects,
      clearError: () => setError(""),
      setError,
    }),
    [user, orgs, projects, org, project, loading, error, setOrgID, setProjectID, refreshOrgs, refreshProjects],
  );

  return <WorkspaceContext.Provider value={value}>{children}</WorkspaceContext.Provider>;
}

export function useWorkspace() {
  const ctx = useContext(WorkspaceContext);
  if (!ctx) throw new Error("useWorkspace requires WorkspaceProvider");
  return ctx;
}
