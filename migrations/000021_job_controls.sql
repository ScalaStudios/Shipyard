ALTER TABLE pipeline_runs ADD COLUMN IF NOT EXISTS event TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS concurrency_group TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS jobs_concurrency_group_idx ON jobs (concurrency_group) WHERE concurrency_group <> '';
