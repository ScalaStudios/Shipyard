DO $$
DECLARE
    duplicates TEXT;
BEGIN
    SELECT string_agg(format('%s (organizations %s)', installation_id, orgs), '; ')
    INTO duplicates
    FROM (
        SELECT installation_id, string_agg(DISTINCT organization_id::text, ', ') AS orgs
        FROM forge_credentials
        WHERE installation_id <> ''
        GROUP BY installation_id
        HAVING count(*) > 1
    ) d;
    IF duplicates IS NOT NULL THEN
        RAISE EXCEPTION 'migration 000026: GitHub App installations are linked by more than one forge credential: %. Decide which organization owns each installation, delete the other forge_credentials rows for it, then restart Shipyard.', duplicates;
    END IF;
END $$;

DROP INDEX IF EXISTS forge_credentials_installation_idx;
CREATE UNIQUE INDEX forge_credentials_installation_uidx ON forge_credentials (installation_id) WHERE installation_id <> '';

CREATE TABLE github_app_install_states (
    state_hash TEXT PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    session_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ
);

CREATE INDEX github_app_install_states_expires_idx ON github_app_install_states (expires_at);
