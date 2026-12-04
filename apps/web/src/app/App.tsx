import { useEffect, useState } from "react";
import { BrowserRouter, Navigate, Route, Routes } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { Button, Loader } from "@shipyard/ui";
import { AppShell } from "../shell/AppShell";
import { api, setUnauthorizedHandler, User } from "./api";
import bootStyles from "./BootScreen.module.css";
import { WorkspaceProvider } from "./context/WorkspaceContext";
import { LoginPage } from "./LoginPage";
import { ThemeProvider } from "./theme";
import { OverviewPage } from "./pages/OverviewPage";
import { ProjectsPage } from "./pages/ProjectsPage";
import { ImportPage } from "./pages/ImportPage";
import { PipelinesPage } from "./pages/PipelinesPage";
import { RunDetailPage } from "./pages/RunDetailPage";
import { RegistryPage } from "./pages/RegistryPage";
import { ReleasesPage } from "./pages/ReleasesPage";
import { DeploymentsPage } from "./pages/DeploymentsPage";
import { RunnersPage } from "./pages/RunnersPage";
import { ClusterPage } from "./pages/ClusterPage";
import { AccountLayout, AdminLayout, OrganizationLayout } from "./pages/settings/SettingsLayout";
import { GeneralPage } from "./pages/account/GeneralPage";
import { AppearancePage } from "./pages/account/AppearancePage";
import { SessionsPage } from "./pages/account/SessionsPage";
import { ActivityPage } from "./pages/account/ActivityPage";
import { TokensPage } from "./pages/account/tokens/TokensPage";
import { NewTokenPage } from "./pages/account/tokens/NewTokenPage";
import { DocsPage } from "./pages/docs/DocsPage";
import { TokenDetailPage } from "./pages/account/tokens/TokenDetailPage";
import { ServiceAccountsPage } from "./pages/settings/ServiceAccountsPage";
import { AuditLogPage } from "./pages/settings/AuditLogPage";
import { AuthSettingsPage } from "./pages/settings/AuthSettingsPage";
import { InstanceSettingsPage } from "./pages/settings/InstanceSettingsPage";
import { OnboardingPage } from "./pages/OnboardingPage";
import { MembersSettingsPage } from "./pages/settings/MembersSettingsPage";
import { UsersSettingsPage } from "./pages/settings/UsersSettingsPage";
import { UserDetailPage } from "./pages/settings/UserDetailPage";
import { SecretsSettingsPage } from "./pages/settings/SecretsSettingsPage";
import { IntegrationsSettingsPage } from "./pages/settings/IntegrationsSettingsPage";
import { WebhooksSettingsPage } from "./pages/settings/WebhooksSettingsPage";
import { NotificationsSettingsPage } from "./pages/settings/NotificationsSettingsPage";
import { InboxPage } from "./pages/InboxPage";

type BootState = "loading" | "anon" | "authed" | "offline";

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: false, refetchOnWindowFocus: false },
  },
});

function AuthedApp({ user, onLogout }: { user: User; onLogout: () => void }) {
  return (
    <WorkspaceProvider user={user}>
      <AppShell onLogout={onLogout}>
        <Routes>
          <Route path="/" element={<OverviewPage />} />
          <Route path="/projects" element={<ProjectsPage />} />
          <Route path="/projects/import" element={<ImportPage />} />
          <Route path="/pipelines" element={<PipelinesPage />} />
          <Route path="/pipelines/runs/:runId" element={<RunDetailPage />} />
          <Route path="/artifacts" element={<Navigate to="/registry" replace />} />
          <Route path="/registry" element={<RegistryPage />} />
          <Route path="/releases" element={<ReleasesPage />} />
          <Route path="/deployments" element={<DeploymentsPage />} />
          <Route path="/runners" element={<RunnersPage />} />
          <Route path="/cluster" element={<ClusterPage />} />
          <Route path="/get-started" element={<OnboardingPage />} />
          <Route path="/docs" element={<DocsPage />} />
          <Route path="/inbox" element={<InboxPage />} />
          <Route path="/account" element={<AccountLayout />}>
            <Route index element={<GeneralPage />} />
            <Route path="appearance" element={<AppearancePage />} />
            <Route path="sessions" element={<SessionsPage />} />
            <Route path="tokens" element={<TokensPage />} />
            <Route path="tokens/new" element={<NewTokenPage />} />
            <Route path="tokens/:tokenId" element={<TokenDetailPage />} />
            <Route path="activity" element={<ActivityPage />} />
          </Route>
          <Route path="/organization" element={<OrganizationLayout />}>
            <Route index element={<MembersSettingsPage />} />
            <Route path="secrets" element={<SecretsSettingsPage />} />
            <Route path="integrations" element={<IntegrationsSettingsPage />} />
            <Route path="webhooks" element={<WebhooksSettingsPage />} />
            <Route path="notifications" element={<NotificationsSettingsPage />} />
            <Route path="service-accounts" element={<ServiceAccountsPage />} />
            <Route path="audit" element={<AuditLogPage />} />
          </Route>
          <Route path="/admin" element={<AdminLayout />}>
            <Route index element={<InstanceSettingsPage />} />
            <Route path="authentication" element={<AuthSettingsPage />} />
            <Route path="users" element={<UsersSettingsPage />} />
            <Route path="users/:userId" element={<UserDetailPage />} />
          </Route>
          <Route path="/settings" element={<Navigate to="/account" replace />} />
          <Route path="/settings/members" element={<Navigate to="/organization" replace />} />
          <Route path="/settings/secrets" element={<Navigate to="/organization/secrets" replace />} />
          <Route path="/settings/integrations" element={<Navigate to="/organization/integrations" replace />} />
          <Route path="/settings/webhooks" element={<Navigate to="/organization/webhooks" replace />} />
          <Route path="/settings/notifications" element={<Navigate to="/organization/notifications" replace />} />
          <Route path="/settings/instance" element={<Navigate to="/admin" replace />} />
          <Route path="/settings/authentication" element={<Navigate to="/admin/authentication" replace />} />
          <Route path="/settings/users" element={<Navigate to="/admin/users" replace />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </AppShell>
    </WorkspaceProvider>
  );
}

export function App() {
  return (
    <ThemeProvider>
      <Boot />
    </ThemeProvider>
  );
}

function Boot() {
  const [boot, setBoot] = useState<BootState>("loading");
  const [user, setUser] = useState<User | null>(null);
  const [allowRegister, setAllowRegister] = useState(false);
  const [firstRun, setFirstRun] = useState(false);

  async function bootstrap() {
    setBoot("loading");
    try {
      const info = await api.systemInfo();
      setAllowRegister(Boolean(info.allow_register));
      setFirstRun(Boolean(info.first_run));
      try {
        const me = await api.me();
        setUser(me.user);
        setBoot("authed");
      } catch {
        setUser(null);
        setBoot("anon");
      }
    } catch {
      setUser(null);
      setBoot("offline");
    }
  }

  useEffect(() => {
    void bootstrap();
  }, []);

  useEffect(() => {
    setUnauthorizedHandler(() => {
      setUser(null);
      setBoot("anon");
    });
    return () => setUnauthorizedHandler(null);
  }, []);

  async function logout() {
    try {
      await api.logout();
    } finally {
      setUser(null);
      setBoot("anon");
    }
  }

  if (boot === "loading") {
    return (
      <div className={bootStyles.screen}>
        <div className={bootStyles.card}>
          <img className={bootStyles.mark} src="/shipyard-mark.svg" width={40} height={40} alt="" />
          <h1 className={bootStyles.title}>Shipyard</h1>
          <Loader label="Connecting to control plane" />
        </div>
      </div>
    );
  }

  if (boot === "offline") {
    return (
      <div className={bootStyles.screen}>
        <div className={bootStyles.card}>
          <img className={bootStyles.mark} src="/shipyard-mark.svg" width={40} height={40} alt="" />
          <h1 className={bootStyles.title}>Control plane offline</h1>
          <p className={bootStyles.copy}>Start shipyard-server and PostgreSQL, then retry.</p>
          <Button variant="primary" onClick={() => void bootstrap()}>
            Retry
          </Button>
        </div>
      </div>
    );
  }

  if (boot === "anon") {
    return (
      <LoginPage
        allowRegister={allowRegister}
        firstRun={firstRun}
        onAuthed={() => {
          void bootstrap();
        }}
      />
    );
  }

  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        {user ? <AuthedApp user={user} onLogout={() => void logout()} /> : null}
      </BrowserRouter>
    </QueryClientProvider>
  );
}
