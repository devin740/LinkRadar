-- Only the GitHub collector writes this small, independently refreshed cache.
-- A null result records a checked repository with no suitable desktop release.
CREATE TABLE shop_releases (
    repo_id bigint PRIMARY KEY REFERENCES repos(id) ON DELETE CASCADE,
    checked_at timestamptz NOT NULL DEFAULT now(),
    app jsonb
);
