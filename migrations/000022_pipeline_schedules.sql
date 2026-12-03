CREATE TABLE IF NOT EXISTS pipeline_schedule_fires (
    pipeline_id UUID NOT NULL REFERENCES pipeline_definitions(id) ON DELETE CASCADE,
    cron TEXT NOT NULL,
    fire_at TIMESTAMPTZ NOT NULL,
    run_id UUID REFERENCES pipeline_runs(id) ON DELETE SET NULL,
    PRIMARY KEY (pipeline_id, cron, fire_at)
);
