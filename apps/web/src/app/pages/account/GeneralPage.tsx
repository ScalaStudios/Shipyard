import { useState } from "react";
import { AvatarControls } from "../../components/AvatarControls";
import { PageHeader } from "../../components/PageHeader";
import { UserIdentity } from "../../components/UserIdentity";
import { useWorkspace } from "../../context/WorkspaceContext";
import { api } from "../../api";
import { formatDate } from "../../lib/format";
import { DefinitionList, Section, sectionStyles } from "../settings/Section";

export function GeneralPage() {
  const { user, orgs } = useWorkspace();
  const [avatarVersion, setAvatarVersion] = useState(0);
  const [hasAvatar, setHasAvatar] = useState(false);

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
      <Section title="Organizations" description="Your role in each organization decides what you and your tokens can do there.">
        <DefinitionList
          items={
            orgs.length
              ? orgs.map((o) => ({ label: o.name, value: <span className="mono">{o.role ?? "member"}</span> }))
              : [{ label: "None", value: "You are not a member of any organization yet." }]
          }
        />
      </Section>
    </div>
  );
}
