-- Seven UTC calendar days of scheduling evidence. No URLs or user queries.
CREATE TABLE crawl_site_yield (
    day date NOT NULL,
    site_id bigint NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    attempts bigint NOT NULL,
    successes bigint NOT NULL,
    elapsed_ms bigint NOT NULL,
    new_searchable bigint NOT NULL,
    preferred_turns bigint NOT NULL,
    PRIMARY KEY (day, site_id)
);
CREATE INDEX crawl_site_yield_site ON crawl_site_yield (site_id);
