-- Homepages only. These URLs must never be claimed by the resource crawler.
CREATE TABLE directory_frontier (
    host text PRIMARY KEY,
    url text NOT NULL,
    origin text NOT NULL,
    priority smallint NOT NULL,
    queued_at timestamptz NOT NULL DEFAULT now(),
    next_at timestamptz NOT NULL DEFAULT now(),
    fetched_at timestamptz,
    failures int NOT NULL DEFAULT 0
);
CREATE INDEX directory_due ON directory_frontier(next_at,priority DESC);
CREATE INDEX directory_recent ON directory_frontier(fetched_at) WHERE fetched_at IS NOT NULL;
CREATE TABLE directory_progress(singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton), repo_id bigint NOT NULL);
INSERT INTO directory_progress(repo_id) VALUES(0);
