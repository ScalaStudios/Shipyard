ALTER TABLE environments
    ADD COLUMN IF NOT EXISTS protected BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS allowed_refs TEXT[] NOT NULL DEFAULT '{}';

UPDATE environments SET protected = TRUE WHERE slug IN ('production', 'prod', 'live');

UPDATE secrets s SET project_id = e.project_id
FROM environments e
WHERE s.environment_id = e.id AND s.project_id IS NULL;

UPDATE secrets s SET organization_id = p.organization_id
FROM projects p
WHERE s.project_id = p.id AND s.organization_id IS NULL;

ALTER TABLE secrets ALTER COLUMN organization_id SET NOT NULL;
ALTER TABLE secrets ADD CONSTRAINT secrets_environment_project_check CHECK (environment_id IS NULL OR project_id IS NOT NULL);
ALTER TABLE secrets ADD COLUMN scope TEXT GENERATED ALWAYS AS (
    CASE
        WHEN environment_id IS NOT NULL THEN 'environment'
        WHEN project_id IS NOT NULL THEN 'project'
        ELSE 'organization'
    END
) STORED;

ALTER TABLE pipeline_definitions ADD COLUMN IF NOT EXISTS protected_editor BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE pipeline_runs
    ADD COLUMN IF NOT EXISTS untrusted BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS protected_authorized BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS trigger_environment_ids UUID[] NOT NULL DEFAULT '{}';

UPDATE pipeline_runs SET untrusted = TRUE
WHERE (event = 'pull_request' OR scm_pr_number > 0) AND status IN ('pending', 'queued', 'running');

ALTER TABLE jobs
    ADD COLUMN IF NOT EXISTS spec JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS secret_ids UUID[] NOT NULL DEFAULT '{}';

UPDATE jobs j SET spec = d.parsed->'Jobs'->j.name
FROM pipeline_runs r
JOIN pipeline_definitions d ON d.id = r.pipeline_id
WHERE r.id = j.run_id
  AND j.status IN ('pending', 'queued', 'leased', 'running')
  AND d.parsed->'Jobs'->j.name IS NOT NULL;
