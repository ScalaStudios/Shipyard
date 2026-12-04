import { useEffect, useRef } from "react";
import { NavLink, Outlet, useLocation } from "react-router-dom";
import { Icon, type IconName } from "@shipyard/ui";
import { useWorkspace } from "../../context/WorkspaceContext";
import { usePageTitle } from "../../lib/usePageTitle";
import styles from "./SettingsLayout.module.css";

type SettingsLink = { to: string; label: string; icon: IconName; end?: boolean };

function SettingsShell({ title, heading, links }: { title: string; heading: string; links: SettingsLink[] }) {
  usePageTitle(title);
  const nav = useRef<HTMLElement>(null);
  const { pathname } = useLocation();

  useEffect(() => {
    nav.current?.querySelector('[aria-current="page"]')?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [pathname]);

  return (
    <div className={styles.layout}>
      <nav ref={nav} className={styles.nav} aria-label={heading}>
        <div className={styles.heading}>{heading}</div>
        {links.map((link) => (
          <NavLink key={link.to} to={link.to} end={link.end} className={({ isActive }) => (isActive ? styles.linkActive : styles.link)}>
            <Icon name={link.icon} />
            <span>{link.label}</span>
          </NavLink>
        ))}
      </nav>
      <div className={styles.main}>
        <Outlet />
      </div>
    </div>
  );
}

export function AccountLayout() {
  return (
    <SettingsShell
      title="Settings"
      heading="Personal settings"
      links={[
        { to: "/account", end: true, label: "General", icon: "user" },
        { to: "/account/appearance", label: "Appearance", icon: "monitor" },
        { to: "/account/sessions", label: "Sessions", icon: "lock" },
        { to: "/account/tokens", label: "Access tokens", icon: "tokens" },
        { to: "/account/activity", label: "Activity", icon: "activity" },
      ]}
    />
  );
}

export function OrganizationLayout() {
  const { org } = useWorkspace();

  return (
    <SettingsShell
      title={org ? org.name : "Organization"}
      heading={org ? org.name : "Organization"}
      links={[
        { to: "/organization", end: true, label: "Members", icon: "members" },
        { to: "/organization/service-accounts", label: "Service accounts", icon: "runners" },
        { to: "/organization/secrets", label: "Secrets", icon: "lock" },
        { to: "/organization/integrations", label: "Integrations", icon: "link" },
        { to: "/organization/webhooks", label: "Webhooks", icon: "external" },
        { to: "/organization/notifications", label: "Notifications", icon: "notifications" },
        { to: "/organization/audit", label: "Audit log", icon: "activity" },
      ]}
    />
  );
}

export function AdminLayout() {
  return (
    <SettingsShell
      title="Instance"
      heading="Instance"
      links={[
        { to: "/admin", end: true, label: "General", icon: "settings" },
        { to: "/admin/authentication", label: "Authentication", icon: "lock" },
        { to: "/admin/users", label: "Users", icon: "people" },
      ]}
    />
  );
}
