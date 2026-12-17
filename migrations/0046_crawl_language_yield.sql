-- Multilingual works count once per language. Retention follows the daily
-- site counters. No titles, URLs or queries are retained.
CREATE TABLE crawl_language_yield (
    day date NOT NULL,
    site_id bigint NOT NULL,
    code text NOT NULL,
    hits bigint NOT NULL CHECK (hits > 0),
    PRIMARY KEY(code,day,site_id),
    FOREIGN KEY(day,site_id) REFERENCES crawl_site_yield(day,site_id) ON DELETE CASCADE
);
CREATE INDEX crawl_language_yield_site ON crawl_language_yield(day,site_id);
