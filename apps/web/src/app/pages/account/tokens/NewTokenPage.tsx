import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { PageHeader } from "../../../components/PageHeader";
import { useWorkspace } from "../../../context/WorkspaceContext";
import { api, type CreatedToken } from "../../../api";
import { SecretReveal } from "./SecretReveal";
import { TokenForm } from "./TokenForm";

export function NewTokenPage() {
  const { orgs } = useWorkspace();
  const navigate = useNavigate();
  const [created, setCreated] = useState<CreatedToken | null>(null);

  if (created) {
    return (
      <div>
        <PageHeader title={created.api_token.name} description={`Prefix ${created.prefix}`} />
        <SecretReveal token={created.token} doneLabel="Go to token" onDone={() => navigate(`/account/tokens/${created.api_token.id}`)} />
      </div>
    );
  }

  return (
    <div>
      <PageHeader
        title="New access token"
        description={
          <>
            Grant only what the job needs. <Link to="/docs">API reference</Link> lists the permission each endpoint requires.
          </>
        }
      />
      <TokenForm orgs={orgs} submitLabel="Generate token" onSubmit={async (input) => setCreated(await api.createToken(input))} />
    </div>
  );
}
