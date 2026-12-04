ALTER TABLE pipeline_runs ADD COLUMN IF NOT EXISTS concurrency_group TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS pipeline_runs_active_concurrency_idx
    ON pipeline_runs (pipeline_id, concurrency_group)
    WHERE concurrency_group <> '' AND status IN ('pending','queued','running');
