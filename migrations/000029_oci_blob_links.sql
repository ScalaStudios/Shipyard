CREATE TABLE oci_blob_links (
    repository_id UUID NOT NULL REFERENCES oci_repositories(id) ON DELETE CASCADE,
    digest TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (repository_id, digest)
);

INSERT INTO oci_blob_links (repository_id, digest)
SELECT DISTINCT m.repository_id, d[1]
FROM oci_manifests m, regexp_matches(encode(m.raw, 'escape'), '(sha256:[a-f0-9]{64})', 'g') AS d
ON CONFLICT DO NOTHING;
