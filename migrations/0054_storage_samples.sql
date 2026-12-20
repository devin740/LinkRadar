-- At most one aggregate per UTC day. No paths, query text or link data.
CREATE TABLE storage_samples (
    day date PRIMARY KEY,
    sampled_at timestamptz NOT NULL,
    db_bytes bigint NOT NULL,
    backup_bytes bigint NOT NULL
);
