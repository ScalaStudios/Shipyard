import type { ReactNode } from "react";
import { useEffect, useRef, useState } from "react";
import { Link, NavLink, useLocation, useNavigate } from "react-router-dom";
import { Icon, Menu, type MenuItem } from "@shipyard/ui";
import { Avatar } from "../app/components/Avatar";
import { NotificationBell } from "../app/components/NotificationBell";
import { useWorkspace } from "../app/context/WorkspaceContext";
import { useTheme, type Theme } from "../app/theme";
import { CommandPalette } from "./CommandPalette";
import { NAV_GROUPS } from "./nav";
import { buildPathSegments } from "./path";
import styles from "./AppShell.module.css";

const COLLAPSE_KEY = "shipyard.sidebarCollapsed";

function readCollapsed() {
  try {
    return localStorage.getItem(COLLAPSE_KEY) === "1";
  } catch {
    return false;
  }
}

const PROJECT_SCOPED = /^\/(pipelines(?!\/runs)|releases|deployments|registry|organization\/(secrets|integrations|webhooks|notifications))(\/|$)/;

export function AppShell({ children, onLogout }: { children: ReactNode; onLogout: () => void }) {
  const location = useLocation();
  const navigate = useNavigate();
  const [drawerOpen, setDrawerOpen] = useState(false);
  const menuButton = useRef<HTMLButtonElement>(null);
  const sidebar = useRef<HTMLElement>(null);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [collapsed, setCollapsed] = useState(readCollapsed);
  const { theme, setTheme } = useTheme();
  const { user, orgs, projects, org, project, loading, setOrgID, setProjectID, error, clearError } = useWorkspace();
  const segments = buildPathSegments({ orgSlug: org?.slug, pathname: location.pathname });
  const displayName = user.display_name || user.username;

  useEffect(() => {
    setDrawerOpen(false);
    clearError();
  }, [location.pathname, location.search]);

  useEffect(() => {
    if (!drawerOpen) return;
    sidebar.current?.querySelector<HTMLElement>("a")?.focus();
    const desktop = window.matchMedia("(min-width: 961px)");
    const close = () => setDrawerOpen(false);
    desktop.addEventListener("change", close);
    return () => {
      desktop.removeEventListener("change", close);
      menuButton.current?.focus();
    };
  }, [drawerOpen]);

  useEffect(() => {
    try {
      localStorage.setItem(COLLAPSE_KEY, collapsed ? "1" : "0");
    } catch {
      return;
    }
  }, [collapsed]);

  useEffect(() => {
    function onKey(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setPaletteOpen((open) => !open);
      } else if ((event.metaKey || event.ctrlKey) && event.key === "\\") {
        event.preventDefault();
        setCollapsed((value) => !value);
      } else if (event.key === "Escape" && !event.defaultPrevented) {
        setDrawerOpen(false);
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const themeItem = (value: Theme, label: string, icon: "moon" | "sun" | "monitor"): MenuItem => ({
    id: `theme-${value}`,
    label,
    icon: <Icon name={icon} />,
    checked: theme === value,
    onSelect: () => setTheme(value),
  });

  const accountItems: MenuItem[] = [
    { type: "label", id: "who", label: `@${user.username}` },
    { id: "settings", label: "Settings", icon: <Icon name="settings" />, onSelect: () => navigate("/account") },
    { id: "tokens", label: "Access tokens", icon: <Icon name="tokens" />, onSelect: () => navigate("/account/tokens") },
    { type: "separator", id: "s1" },
    { type: "label", id: "theme", label: "Theme" },
    themeItem("system", "System", "monitor"),
    themeItem("dark", "Dark", "moon"),
    themeItem("light", "Light", "sun"),
    { type: "separator", id: "s2" },
    { id: "logout", label: "Sign out", icon: <Icon name="logout" />, onSelect: onLogout },
  ];

  function changeOrganization(id: string) {
    if (org?.id === id) return;
    if (location.pathname.startsWith("/pipelines/runs/")) navigate("/pipelines");
    setOrgID(id);
  }

  const orgItems: MenuItem[] = [
    { type: "label", id: "orgs", label: "Organizations" },
    ...orgs.map((o) => ({ id: o.id, label: o.name, checked: o.id === org?.id, onSelect: () => changeOrganization(o.id) })),
    { type: "separator", id: "s" },
    { id: "new", label: "New organization", icon: <Icon name="add" />, onSelect: () => navigate("/projects?new=org") },
  ];

  const projectItems: MenuItem[] = [
    { id: "all", label: "All projects", checked: !project, onSelect: () => setProjectID("") },
    { type: "separator", id: "s" },
    ...projects.map((p) => ({ id: p.id, label: p.name, hint: p.slug, checked: p.id === project?.id, onSelect: () => setProjectID(p.id) })),
  ];

  return (
    <div className={styles.shell} data-collapsed={collapsed || undefined}>
      <a className={styles.skip} href="#main" hidden={drawerOpen}>Skip to content</a>
      <aside ref={sidebar} className={styles.sidebar} data-open={drawerOpen || undefined} aria-label="Sidebar">
        <div className={styles.brandRow}>
          <Link className={styles.brand} to="/" aria-label="Shipyard home" onClick={() => setDrawerOpen(false)}>
            <img src="/shipyard-mark.svg" width={32} height={32} alt="" />
            <span className={styles.collapsible}>Shipyard</span>
          </Link>
          <button
            type="button"
            className={styles.collapseButton}
            onClick={() => setCollapsed((value) => !value)}
            aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
            aria-pressed={collapsed}
            title={collapsed ? "Expand sidebar (Ctrl \\)" : "Collapse sidebar (Ctrl \\)"}
          >
            <Icon name="sidebar" />
          </button>
        </div>
        <div className={styles.sideHead}>
          {loading ? null : orgs.length === 0 ? (
            <Link className={styles.orgButton} to="/projects?new=org" aria-label="Create organization">
              <Icon name="organization" size={18} />
              <span className={styles.orgName}>Create organization</span>
            </Link>
          ) : (
            <Menu
              label="Switch organization"
              triggerClassName={styles.orgButton}
              items={orgItems}
              trigger={
                <>
                  <Icon name="organization" size={18} />
                  <span className={styles.orgName}>{org?.name ?? "Shipyard"}</span>
                  <span className={styles.collapsible}>
                    <Icon name="chevronDown" size={14} />
                  </span>
                </>
              }
            />
          )}
        </div>

        <nav className={styles.nav} aria-label="Primary">
          {NAV_GROUPS.map((group) => {
            const items = group.items.filter((item) => !item.adminOnly || user.is_admin);
            if (items.length === 0) return null;
            return (
              <div key={group.id} className={styles.group}>
                <div className={styles.groupLabel}>{group.label}</div>
                {items.map((item) => (
                  <NavLink
                    key={item.id}
                    to={item.to}
                    end={item.to === "/"}
                    aria-label={item.label}
                    onClick={() => setDrawerOpen(false)}
                    title={collapsed ? item.label : undefined}
                    className={({ isActive }) => (isActive ? styles.navActive : styles.navItem)}
                  >
                    {({ isActive }) => (
                      <>
                        <Icon name={item.icon} size={18} variant={isActive ? "Bold" : "Linear"} />
                        <span className={styles.collapsible}>{item.label}</span>
                      </>
                    )}
                  </NavLink>
                ))}
              </div>
            );
          })}
        </nav>

        <div className={styles.sideFoot}>
          <Menu
            label="Account"
            placement={collapsed ? "right-end" : "top-start"}
            triggerClassName={styles.account}
            items={accountItems}
            trigger={
              <>
                <Avatar name={displayName} userID={user.id} />
                <span className={styles.accountText}>
                  <span className={styles.accountName}>{displayName}</span>
                  <span className={styles.accountMeta}>{user.is_admin ? "Instance admin" : `@${user.username}`}</span>
                </span>
              </>
            }
          />
        </div>
      </aside>

      {drawerOpen ? <button type="button" className={styles.scrim} aria-label="Close navigation" onClick={() => setDrawerOpen(false)} /> : null}

      <div className={styles.main} inert={drawerOpen}>
        <header className={styles.topbar}>
          <button
            type="button"
            ref={menuButton}
            className={styles.menuButton}
            aria-label="Open navigation"
            aria-expanded={drawerOpen}
            onClick={() => setDrawerOpen(true)}
          >
            <Icon name="menu" />
          </button>

          <nav className={styles.path} aria-label="Breadcrumb">
            <ol>
              {segments.map((segment, index) => (
                <li key={`${segment.label}-${index}`}>
                  {segment.to && index < segments.length - 1 ? (
                    <Link to={segment.to}>{segment.label}</Link>
                  ) : (
                    <span aria-current="page">{segment.label}</span>
                  )}
                </li>
              ))}
            </ol>
          </nav>

          <div className={styles.actions}>
            {!loading && orgs.length > 0 && projects.length === 0 ? (
              <Link className={styles.contextCta} to="/projects/import">
                Import repositories
              </Link>
            ) : null}
            {projects.length > 0 && PROJECT_SCOPED.test(location.pathname) ? (
              <Menu
                label="Filter by project"
                placement="bottom-end"
                width={280}
                triggerClassName={styles.projectButton}
                items={projectItems}
                trigger={
                  <>
                    <Icon name="projects" />
                    <span className={styles.projectName}>{project?.name ?? "All projects"}</span>
                    <Icon name="chevronDown" size={14} />
                  </>
                }
              />
            ) : null}
            <button type="button" className={styles.search} onClick={() => setPaletteOpen(true)} aria-label="Search" title="Search (Ctrl K)">
              <Icon name="search" />
              <span>Search</span>
              <kbd className={styles.kbd}>Ctrl K</kbd>
            </button>
            <NotificationBell />
          </div>
        </header>

        <main className={styles.content} id="main" tabIndex={-1}>
          {error ? (
            <div className={styles.banner} role="alert">
              <Icon name="danger" />
              <span>{error}</span>
              <button type="button" className={styles.bannerDismiss} onClick={clearError}>
                Dismiss
              </button>
            </div>
          ) : null}
          <div key={location.pathname} className={styles.route}>
            {children}
          </div>
        </main>
      </div>

      <CommandPalette open={paletteOpen} onClose={() => setPaletteOpen(false)} />
    </div>
  );
}
