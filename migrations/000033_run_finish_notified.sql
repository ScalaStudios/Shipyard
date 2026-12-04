ALTER TABLE pipeline_runs ADD COLUMN IF NOT EXISTS finish_notified_at TIMESTAMPTZ;

UPDATE pipeline_runs SET finish_notified_at = finished_at
WHERE status IN ('succeeded','failed','canceled') AND finish_notified_at IS NULL;
