-- Bounded restart cache for database aggregates only. Never store rendered
-- pages, user preferences, search results or authentication state here.
CREATE TABLE dashboard_snapshots (
    name text PRIMARY KEY,
    sampled_at timestamptz NOT NULL,
    payload jsonb NOT NULL
);
