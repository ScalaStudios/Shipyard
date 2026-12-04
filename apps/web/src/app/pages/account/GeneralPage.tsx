import { useEffect, useState } from "react";
import { Alert, Button, Icon } from "@shipyard/ui";
import { AvatarControls } from "../../components/AvatarControls";
import { PageHeader } from "../../components/PageHeader";
import { UserIdentity } from "../../components/UserIdentity";
import { useWorkspace } from "../../context/WorkspaceContext";
import { api, LinkedIdentity, OIDCProvider } from "../../api";
import { errorText, formatDate } from "../../lib/format";
import { DefinitionList, Section, sectionStyles } from "../settings/Section";
import styles from "./GeneralPage.module.css";

function sentence(value: string) {
  return value.charAt(0).toUpperCase() + value.slice(1);
}

export function GeneralPage() {
  const { user, orgs } = useWorkspace();
  const [avatarVersion, setAvatarVersion] = useState(0);
  const [hasAvatar, setHasAvatar] = useState(false);
  const [providers, setProviders] = useState<OIDCProvider[] | null>(null);
  const [linked, setLinked] = useState<LinkedIdentity[]>([]);
  const [linking, setLinking] = useState("");
  const [linkError, setLinkError] = useState("");

  useEffect(() => {
    Promise.all([api.oidcProviders(), api.listIdentities()])
      .then(([p, i]) => {
        setProviders(p.providers ?? []);
        setLinked(i.identities ?? []);
      })
      .catch((err) => {
        setProviders([]);
        setLinkError(errorText(err, "Sign-in methods could not be loaded."));
      });
  }, []);

  async function link(provider: string) {
    setLinking(provider);
    setLinkError("");
    try {
      const res = await api.linkIdentity(provider);
      window.location.assign(res.authorize_url);
    } catch (err) {
      setLinkError(errorText(err, "Linking could not start."));
      setLinking("");
    }
  }

  return (
    <div>
      <PageHeader title="General" description="Your identity across Shipyard. Profile fields come from your sign-in provider or an instance admin." />
      <Section title="Profile">
        <div className={sectionStyles.head}>
          <UserIdentity
            name={user.display_name || user.username}
            meta={`@${user.username} · ${user.email}`}
            userID={user.id}
            size="lg"
            version={avatarVersion}
            onStatus={setHasAvatar}
          />
          <AvatarControls
            hasAvatar={hasAvatar}
            upload={(file) => api.uploadMyAvatar(file)}
            remove={() => api.removeMyAvatar()}
            onChanged={() => setAvatarVersion((v) => v + 1)}
          />
        </div>
        <DefinitionList
          items={[
            { label: "Username", value: <span className="mono">{user.username}</span> },
            { label: "Email", value: user.email },
            { label: "Display name", value: user.display_name || "Not set" },
            { label: "Instance role", value: user.is_admin ? "Administrator" : "Member" },
            { label: "Member since", value: formatDate(user.created_at) },
          ]}
        />
      </Section>
      <Section title="Sign-in methods" description="Link a provider to sign in with it instead of your password. You confirm the link on the provider's page.">
        {linkError ? <Alert>{linkError}</Alert> : null}
        {providers === null ? (
          <p className={styles.muted}>Loading sign-in methods…</p>
        ) : providers.length === 0 ? (
          <p className={styles.muted}>This instance has no sign-in providers. An instance admin can add one under Instance › Authentication.</p>
        ) : (
          <DefinitionList
            items={providers.map((p) => {
              const match = linked.find((l) => l.provider === p.name);
              return {
                label: p.name,
                value: match ? (
                  <span className={styles.linked}>
                    <Icon name="success" />
                    Linked {formatDate(match.created_at)}
                  </span>
                ) : (
                  <span className={styles.unlinked}>
                    <span className={styles.muted}>Not linked</span>
                    <Button type="button" variant="secondary" size="compact" loading={linking === p.name} disabled={!!linking} onClick={() => void link(p.name)}>
                      Link
                    </Button>
                  </span>
                ),
              };
            })}
          />
        )}
      </Section>
      <Section title="Organizations" description="Your role in each organization decides what you and your tokens can do there.">
        <DefinitionList
          items={
            orgs.length
              ? orgs.map((o) => ({ label: o.name, value: sentence(o.role ?? "member") }))
              : [{ label: "None", value: "You are not a member of any organization yet." }]
          }
        />
      </Section>
    </div>
  );
}
