-- 代码: open-source repositories collected from GitHub and classified (internal/codecat).
CREATE TABLE repos (
    id            bigint PRIMARY KEY,               -- GitHub repository id
    full_name     text NOT NULL UNIQUE,
    description   text NOT NULL DEFAULT '',
    homepage      text NOT NULL DEFAULT '',
    language      text NOT NULL DEFAULT '',
    topics        text[] NOT NULL DEFAULT '{}',
    license       text NOT NULL DEFAULT '',
    stars         int NOT NULL DEFAULT 0,
    forks         int NOT NULL DEFAULT 0,
    open_issues   int NOT NULL DEFAULT 0,
    archived      boolean NOT NULL DEFAULT false,
    is_fork       boolean NOT NULL DEFAULT false,
    gh_created_at timestamptz,
    pushed_at     timestamptz,
    category      text NOT NULL DEFAULT '',          -- most specific taxonomy slug ('' = unclassified)
    cat_path      text[] NOT NULL DEFAULT '{}',      -- slugs from the top level down
    cat_score     int NOT NULL DEFAULT 0,
    cat_version   text NOT NULL DEFAULT '',
    stars_7d      int NOT NULL DEFAULT 0,            -- growth over the last week
    search_tsv    tsvector,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    synced_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX repos_stars_idx ON repos (stars DESC);
CREATE INDEX repos_cat_path_idx ON repos USING gin (cat_path);
CREATE INDEX repos_language_idx ON repos (language, stars DESC);
CREATE INDEX repos_topics_idx ON repos USING gin (topics);
CREATE INDEX repos_search_idx ON repos USING gin (search_tsv);
CREATE INDEX repos_pushed_idx ON repos (pushed_at DESC);
CREATE INDEX repos_growth_idx ON repos (stars_7d DESC);
CREATE INDEX repos_first_seen_idx ON repos (first_seen_at DESC);

CREATE TABLE repo_star_history (
    repo_id bigint NOT NULL REFERENCES repos(id) ON DELETE CASCADE,
    day     date NOT NULL,
    stars   int NOT NULL,
    PRIMARY KEY (repo_id, day)
);

-- Off here (tests, offline installs); `linkradar migrate` switches it on once (internal/seed).
INSERT INTO sources (id, kind, name, enabled, interval_seconds, capabilities, request_interval_ms)
VALUES ('github', 'github', 'GitHub 开源项目', false, 120, '{incremental}', 6500)
ON CONFLICT (id) DO NOTHING;
