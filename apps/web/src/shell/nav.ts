import type { IconName } from "@shipyard/ui";

export type NavItem = {
  id: string;
  label: string;
  to: string;
  icon: IconName;
  summary: string;
  adminOnly?: boolean;
};

export type NavGroup = { id: string; label: string; items: NavItem[] };

export const NAV_GROUPS: NavGroup[] = [
  {
    id: "workspace",
    label: "Workspace",
    items: [
      { id: "overview", label: "Overview", to: "/", icon: "overview", summary: "Delivery health and what needs attention." },
      { id: "projects", label: "Projects", to: "/projects", icon: "projects", summary: "Organizations, projects and forge imports." },
    ],
  },
  {
    id: "delivery",
    label: "Delivery",
    items: [
      { id: "pipelines", label: "Pipelines", to: "/pipelines", icon: "pipelines", summary: "Pipeline definitions, runs and job logs." },
      { id: "registry", label: "Registry", to: "/registry", icon: "registry", summary: "Artifacts, OCI images and Maven or npm packages." },
      { id: "releases", label: "Releases", to: "/releases", icon: "releases", summary: "Versioned bundles of artifacts and images." },
      { id: "deployments", label: "Deployments", to: "/deployments", icon: "deployments", summary: "Rollouts to environments and their history." },
    ],
  },
  {
    id: "infrastructure",
    label: "Infrastructure",
    items: [
      { id: "runners", label: "Runners", to: "/runners", icon: "runners", summary: "Build agents, heartbeats and install tokens." },
      { id: "cluster", label: "Cluster", to: "/cluster", icon: "cluster", summary: "Control-plane nodes and their state." },
    ],
  },
  {
    id: "administration",
    label: "Administration",
    items: [
      { id: "organization", label: "Organization", to: "/organization", icon: "organization", summary: "Members, secrets, integrations and webhooks." },
      { id: "admin", label: "Instance", to: "/admin", icon: "instance", summary: "Instance settings, authentication and users.", adminOnly: true },
    ],
  },
  {
    id: "developer",
    label: "Developer",
    items: [
      { id: "docs", label: "API reference", to: "/docs", icon: "api", summary: "REST API endpoints, authentication and examples." },
      { id: "tokens", label: "Access tokens", to: "/account/tokens", icon: "tokens", summary: "Personal access tokens for the API and CLI." },
    ],
  },
];

export const NAV_ITEMS: NavItem[] = NAV_GROUPS.flatMap((group) => group.items);
