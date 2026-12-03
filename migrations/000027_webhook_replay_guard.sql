CREATE TABLE webhook_replay_guard (
    connection_id UUID NOT NULL REFERENCES scm_connections(id) ON DELETE CASCADE,
    delivery_key TEXT NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (connection_id, delivery_key)
);

CREATE INDEX webhook_replay_guard_received_idx ON webhook_replay_guard (received_at);
