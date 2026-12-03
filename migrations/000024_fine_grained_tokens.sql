ALTER TABLE users ADD COLUMN IF NOT EXISTS service_account_org_id UUID REFERENCES organizations(id) ON DELETE CASCADE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS service_account_description TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS service_account_created_by UUID REFERENCES users(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS users_service_account_org_idx ON users (service_account_org_id) WHERE service_account_org_id IS NOT NULL;

ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'legacy';
ALTER TABLE api_tokens ALTER COLUMN kind SET DEFAULT 'fine_grained';
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_kind_check CHECK (kind IN ('legacy', 'fine_grained'));
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS permissions TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS organization_ids UUID[] NOT NULL DEFAULT '{}';
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS project_ids UUID[] NOT NULL DEFAULT '{}';
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS all_projects BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS environment_ids UUID[] NOT NULL DEFAULT '{}';
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS rotated_from UUID REFERENCES api_tokens(id) ON DELETE SET NULL;
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS created_by UUID REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS last_used_ip INET;
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS revoked_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_description_len CHECK (char_length(description) <= 500);
CREATE INDEX IF NOT EXISTS api_tokens_prefix_idx ON api_tokens (token_prefix);

ALTER TABLE sessions ADD COLUMN IF NOT EXISTS ip INET;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS user_agent TEXT NOT NULL DEFAULT '';
