-- LinkRadar schema v1. Owned exclusively by `linkradar migrate` (internal/db/migrate.go).

CREATE TABLE settings (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE categories (
    slug        text PRIMARY KEY,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    sort        int  NOT NULL DEFAULT 100,
    is_system   boolean NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now()
);

INSERT INTO categories (slug, name, sort, is_system) VALUES
 ('video',    '影视', 10, false),
 ('software', '软件', 20, false),
 ('course',   '课程', 30, false),
 ('book',     '书籍', 40, false),
 ('document', '文档', 50, false),
 ('music',    '音乐', 60, false),
 ('game',     '游戏', 70, false),
 ('comic',    '漫画', 80, false),
 ('dataset',  '数据集', 90, false),
 ('other',    '其他', 95, false),
 ('uncategorized', '未分类', 999, true);

-- A Resource is the unit users browse. Links attach to it.
CREATE TABLE resources (
    id                  bigserial PRIMARY KEY,
    title               text NOT NULL,
    description         text NOT NULL DEFAULT '',
    category            text NOT NULL DEFAULT 'uncategorized' REFERENCES categories(slug) ON UPDATE CASCADE,
    category_confidence real NOT NULL DEFAULT 0,
    tags                text[] NOT NULL DEFAULT '{}',
    meta                jsonb NOT NULL DEFAULT '{}',   -- size, files, files_count, year, cover ...
    status              text NOT NULL DEFAULT 'published'
                        CHECK (status IN ('published','pending','hidden','deleted','merged')),
    status_reason       text NOT NULL DEFAULT '',
    merged_into         bigint REFERENCES resources(id),
    manual_locks        text[] NOT NULL DEFAULT '{}',  -- fields protected from automated overwrite: title, description, category, tags, status
    origin_source       text NOT NULL DEFAULT '',
    origin_key          text NOT NULL DEFAULT '',      -- source_id + page key that created the resource
    is_test_data        boolean NOT NULL DEFAULT false,
    search_tsv          tsvector,
    source_published_at timestamptz,                   -- earliest publish time claimed by an external source
    first_seen_at       timestamptz NOT NULL DEFAULT now(), -- when this system first discovered it
    content_updated_at  timestamptz NOT NULL DEFAULT now(), -- last time automated or manual content changed
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX resources_search_idx ON resources USING gin (search_tsv);
CREATE INDEX resources_status_created_idx ON resources (status, created_at DESC);
CREATE INDEX resources_status_updated_idx ON resources (status, content_updated_at DESC);
CREATE INDEX resources_category_idx ON resources (category, status, created_at DESC);
CREATE INDEX resources_tags_idx ON resources USING gin (tags);
CREATE UNIQUE INDEX resources_origin_idx ON resources (origin_source, origin_key) WHERE origin_key <> '';

CREATE TABLE resource_links (
    id               bigserial PRIMARY KEY,
    resource_id      bigint NOT NULL REFERENCES resources(id),
    provider         text NOT NULL,
    identity         text NOT NULL,           -- verified normalized identity (share id / btih:<hex>)
    canonical_url    text NOT NULL,
    raw_uri          text NOT NULL,           -- first raw URI seen, never rewritten
    share_code       text NOT NULL DEFAULT '',-- currently preferred public extraction code
    code_source      text NOT NULL DEFAULT '',-- manual | consensus | single | url_param
    magnet           jsonb,                   -- MagnetInfo
    status           text NOT NULL DEFAULT 'active' CHECK (status IN ('active','hidden')),
    check_state      text NOT NULL DEFAULT 'unchecked'
                     CHECK (check_state IN ('unchecked','valid','invalid','needs_code','needs_login','restricted','unknown','unsupported')),
    check_reason     text NOT NULL DEFAULT '',
    checked_at       timestamptz,
    check_due_at     timestamptz NOT NULL DEFAULT now(),
    torrent_state    jsonb,                   -- magnets: metadata_fetched_at, peers_observed_at, seeders(observed), source
    first_seen_at    timestamptz NOT NULL DEFAULT now(),
    last_seen_at     timestamptz NOT NULL DEFAULT now(),
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT resource_links_identity_uq UNIQUE (provider, identity)
);
CREATE INDEX resource_links_resource_idx ON resource_links (resource_id);
CREATE INDEX resource_links_check_due_idx ON resource_links (check_due_at) WHERE status = 'active';
CREATE INDEX resource_links_provider_idx ON resource_links (provider, check_state);

-- Every code observed for a link, with where it came from. Conflicts are kept, never overwritten.
CREATE TABLE link_codes (
    link_id      bigint NOT NULL REFERENCES resource_links(id) ON DELETE CASCADE,
    code         text NOT NULL,
    evidence     text NOT NULL DEFAULT '',
    sources      text[] NOT NULL DEFAULT '{}',
    seen_count   int NOT NULL DEFAULT 1,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (link_id, code)
);

CREATE TABLE link_occurrences (
    id                  bigserial PRIMARY KEY,
    link_id             bigint NOT NULL REFERENCES resource_links(id) ON DELETE CASCADE,
    source_id           text NOT NULL,
    page_url            text NOT NULL,      -- source page (or a pseudo-URL such as dht:<hash>)
    source_item_id      text NOT NULL DEFAULT '',
    raw_title           text NOT NULL DEFAULT '',
    raw_uri             text NOT NULL,
    raw_code            text NOT NULL DEFAULT '',
    evidence            text NOT NULL DEFAULT '',
    source_category     text NOT NULL DEFAULT '',
    source_published_at timestamptz,
    first_seen_at       timestamptz NOT NULL DEFAULT now(),
    last_seen_at        timestamptz NOT NULL DEFAULT now(),
    seen_count          int NOT NULL DEFAULT 1,
    CONSTRAINT link_occurrences_uq UNIQUE (link_id, source_id, page_url)
);
CREATE INDEX link_occurrences_source_idx ON link_occurrences (source_id, last_seen_at DESC);

-- Suppression survives hide/delete so later crawls never silently re-publish.
CREATE TABLE suppressions (
    provider   text NOT NULL,
    identity   text NOT NULL,
    reason     text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, identity)
);

CREATE TABLE sources (
    id                  text PRIMARY KEY,
    kind                text NOT NULL,  -- site | rss | sitemap | webcrawl | netsearch | search
    name                text NOT NULL,
    base_url            text NOT NULL DEFAULT '',
    entry_urls          text[] NOT NULL DEFAULT '{}',
    capabilities        text[] NOT NULL DEFAULT '{}',
    config              jsonb NOT NULL DEFAULT '{}',
    enabled             boolean NOT NULL DEFAULT false,
    interval_seconds    int NOT NULL DEFAULT 1800,
    backfill_enabled    boolean NOT NULL DEFAULT false,
    backfill_interval_seconds int NOT NULL DEFAULT 3600,
    request_interval_ms int NOT NULL DEFAULT 2000,
    max_concurrency     int NOT NULL DEFAULT 1,
    page_budget         int NOT NULL DEFAULT 5,     -- list pages per run
    item_budget         int NOT NULL DEFAULT 60,    -- detail fetches per run
    timeout_seconds     int NOT NULL DEFAULT 20,
    max_retries         int NOT NULL DEFAULT 3,
    cooldown_seconds    int NOT NULL DEFAULT 900,
    status              text NOT NULL DEFAULT 'idle', -- idle | ok | degraded | cooldown | error
    consecutive_failures int NOT NULL DEFAULT 0,
    cooldown_until      timestamptz,
    next_run_at         timestamptz NOT NULL DEFAULT now(),
    next_backfill_at    timestamptz NOT NULL DEFAULT now(),
    last_run_at         timestamptz,
    last_success_at     timestamptz,
    last_error          text NOT NULL DEFAULT '',
    last_error_kind     text NOT NULL DEFAULT '',
    last_yield          jsonb NOT NULL DEFAULT '{}',
    backfill_done       boolean NOT NULL DEFAULT false,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);

-- Cursor per (source, lane) guarded by a lease so two workers never advance it concurrently.
CREATE TABLE source_cursors (
    source_id   text NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    lane        text NOT NULL,   -- incremental | backfill
    cursor      jsonb NOT NULL DEFAULT '{}',
    lease_owner text NOT NULL DEFAULT '',
    lease_until timestamptz,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source_id, lane)
);

-- Detail pages known per source (avoid refetching unchanged items within the refresh window).
CREATE TABLE source_items (
    source_id     text NOT NULL,
    item_key      text NOT NULL,
    page_url      text NOT NULL,
    title         text NOT NULL DEFAULT '',
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_fetched_at timestamptz,
    last_listed_at  timestamptz NOT NULL DEFAULT now(),
    fetch_state   text NOT NULL DEFAULT 'pending', -- pending | ok | no_links | failed
    fetch_error   text NOT NULL DEFAULT '',
    PRIMARY KEY (source_id, item_key)
);

-- Durable staging area: discovered candidates are written here in the same transaction that
-- advances the source cursor, then ingested idempotently.
CREATE TABLE staged_items (
    id          bigserial PRIMARY KEY,
    source_id   text NOT NULL,
    item_key    text NOT NULL,
    run_id      bigint,
    payload     jsonb NOT NULL,
    state       text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','done','failed')),
    attempts    int NOT NULL DEFAULT 0,
    last_error  text NOT NULL DEFAULT '',
    result      jsonb,
    created_at  timestamptz NOT NULL DEFAULT now(),
    processed_at timestamptz
);
CREATE INDEX staged_items_pending_idx ON staged_items (id) WHERE state = 'pending';
CREATE INDEX staged_items_failed_idx ON staged_items (id) WHERE state = 'failed';

-- Durable job queue (at-least-once, leased).
CREATE TABLE jobs (
    id           bigserial PRIMARY KEY,
    kind         text NOT NULL,
    lane         text NOT NULL DEFAULT 'background', -- background | interactive | check | maintenance
    priority     int NOT NULL DEFAULT 0,
    payload      jsonb NOT NULL DEFAULT '{}',
    dedupe_key   text,
    state        text NOT NULL DEFAULT 'queued'
                 CHECK (state IN ('queued','running','succeeded','partial','failed','dead','cancelled')),
    attempts     int NOT NULL DEFAULT 0,
    max_attempts int NOT NULL DEFAULT 5,
    run_after    timestamptz NOT NULL DEFAULT now(),
    lease_owner  text NOT NULL DEFAULT '',
    lease_until  timestamptz,
    last_error   text NOT NULL DEFAULT '',
    result       jsonb,
    created_at   timestamptz NOT NULL DEFAULT now(),
    started_at   timestamptz,
    finished_at  timestamptz,
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX jobs_dedupe_active_idx ON jobs (dedupe_key) WHERE state IN ('queued','running') AND dedupe_key IS NOT NULL;
CREATE INDEX jobs_ready_idx ON jobs (lane, priority DESC, run_after, id) WHERE state = 'queued';
CREATE INDEX jobs_running_idx ON jobs (lease_until) WHERE state = 'running';
CREATE INDEX jobs_state_finished_idx ON jobs (state, finished_at);

CREATE TABLE crawl_runs (
    id          bigserial PRIMARY KEY,
    job_id      bigint,
    source_id   text NOT NULL,
    mode        text NOT NULL,     -- incremental | backfill | search | sync | reconcile | topics
    status      text NOT NULL DEFAULT 'running'
                CHECK (status IN ('running','completed','partial','timeout','failed','no_updates')),
    zero_reason text NOT NULL DEFAULT '', -- no_updates | structure_changed | login_required | access_restricted | parse_error | network_error
    stats       jsonb NOT NULL DEFAULT '{}',
    error       text NOT NULL DEFAULT '',
    started_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);
CREATE INDEX crawl_runs_source_idx ON crawl_runs (source_id, started_at DESC);
CREATE INDEX crawl_runs_started_idx ON crawl_runs (started_at DESC);

CREATE TABLE classification_rules (
    id         serial PRIMARY KEY,
    category   text NOT NULL REFERENCES categories(slug) ON UPDATE CASCADE ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('keyword','source_hint','extension','upstream_type','tag')),
    pattern    text NOT NULL,
    weight     real NOT NULL DEFAULT 0.5,
    enabled    boolean NOT NULL DEFAULT true,
    note       text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (category, kind, pattern)
);

CREATE TABLE classifications (
    id          bigserial PRIMARY KEY,
    resource_id bigint NOT NULL REFERENCES resources(id) ON DELETE CASCADE,
    category    text NOT NULL,
    tags        text[] NOT NULL DEFAULT '{}',
    confidence  real NOT NULL DEFAULT 0,
    method      text NOT NULL,   -- rules | model | manual
    version     text NOT NULL,
    input_hash  text NOT NULL,
    evidence    jsonb NOT NULL DEFAULT '{}',
    applied     boolean NOT NULL DEFAULT true,  -- false when a manual lock prevented applying it
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX classifications_resource_idx ON classifications (resource_id, created_at DESC);

-- Model results cache: same input + same classifier version => no repeat model call.
CREATE TABLE classify_cache (
    input_hash text NOT NULL,
    version    text NOT NULL,
    result     jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (input_hash, version)
);

CREATE TABLE check_records (
    id         bigserial PRIMARY KEY,
    link_id    bigint NOT NULL REFERENCES resource_links(id) ON DELETE CASCADE,
    state      text NOT NULL,
    reason     text NOT NULL DEFAULT '',
    checker    text NOT NULL,
    checker_version text NOT NULL DEFAULT '',
    raw        jsonb,
    applied    boolean NOT NULL DEFAULT true,
    checked_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX check_records_link_idx ON check_records (link_id, checked_at DESC);

CREATE TABLE integration_state (
    key        text PRIMARY KEY,
    state      jsonb NOT NULL DEFAULT '{}',
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE search_tasks (
    id          uuid PRIMARY KEY,
    query_key   text NOT NULL,
    keyword     text NOT NULL,
    filters     jsonb NOT NULL DEFAULT '{}',
    status      text NOT NULL DEFAULT 'queued'
                CHECK (status IN ('queued','running','partial','completed','timeout','failed')),
    progress    jsonb NOT NULL DEFAULT '{}',   -- per-source state, polls, counts
    found       int NOT NULL DEFAULT 0,
    new_links   int NOT NULL DEFAULT 0,
    job_id      bigint,
    error       text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    expires_at  timestamptz NOT NULL DEFAULT now() + interval '30 minutes'
);
CREATE INDEX search_tasks_query_idx ON search_tasks (query_key, created_at DESC);

CREATE TABLE search_task_results (
    task_id     uuid NOT NULL REFERENCES search_tasks(id) ON DELETE CASCADE,
    resource_id bigint NOT NULL REFERENCES resources(id) ON DELETE CASCADE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, resource_id)
);

CREATE TABLE admin_users (
    id            serial PRIMARY KEY,
    username      text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_login_at timestamptz
);

CREATE TABLE sessions (
    token_hash text PRIMARY KEY,
    user_id    int NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
    csrf_token text NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Cross-process per-host politeness: next allowed request time.
CREATE TABLE host_throttle (
    host          text PRIMARY KEY,
    next_at       timestamptz NOT NULL DEFAULT now(),
    blocked_until timestamptz,
    block_reason  text NOT NULL DEFAULT ''
);

-- Fixed-window counters for public rate limiting.
CREATE TABLE rate_counters (
    key          text NOT NULL,
    window_start timestamptz NOT NULL,
    count        int NOT NULL DEFAULT 0,
    PRIMARY KEY (key, window_start)
);

-- Bounded raw samples (for diagnosing structure changes); pruned by retention job.
CREATE TABLE raw_samples (
    id          bigserial PRIMARY KEY,
    source_id   text NOT NULL,
    url         text NOT NULL,
    status_code int NOT NULL DEFAULT 0,
    reason      text NOT NULL DEFAULT '',
    body        bytea,
    captured_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX raw_samples_captured_idx ON raw_samples (captured_at);

CREATE TABLE events (
    id         bigserial PRIMARY KEY,
    level      text NOT NULL DEFAULT 'info',
    kind       text NOT NULL,
    source_id  text NOT NULL DEFAULT '',
    message    text NOT NULL,
    data       jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX events_created_idx ON events (created_at DESC);
CREATE INDEX events_kind_idx ON events (kind, created_at DESC);

-- Idempotency for the versioned ingest/import API.
CREATE TABLE idempotency_keys (
    key          text PRIMARY KEY,
    request_hash text NOT NULL,
    response     jsonb NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE worker_heartbeats (
    worker_id  text PRIMARY KEY,
    role       text NOT NULL,
    version    text NOT NULL DEFAULT '',
    started_at timestamptz NOT NULL,
    seen_at    timestamptz NOT NULL DEFAULT now(),
    info       jsonb NOT NULL DEFAULT '{}'
);
