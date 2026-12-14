-- Dashboard / settings support.

-- Aggregated search terms for "热门搜索". No IP or user data is stored.
CREATE TABLE search_queries (
    query_key     text PRIMARY KEY,
    keyword       text NOT NULL,
    count         int NOT NULL DEFAULT 1,
    last_results  int NOT NULL DEFAULT 0,
    first_at      timestamptz NOT NULL DEFAULT now(),
    last_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX search_queries_hot_idx ON search_queries (last_at DESC, count DESC);

-- Time-series charts read these ranges.
CREATE INDEX resources_created_at_idx ON resources (created_at);
CREATE INDEX resources_content_updated_at_idx ON resources (content_updated_at);
CREATE INDEX crawl_runs_status_started_idx ON crawl_runs (status, started_at DESC);
CREATE INDEX check_records_checked_idx ON check_records (checked_at DESC);
