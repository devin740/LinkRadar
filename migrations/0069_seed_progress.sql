-- Directory probes and publisher requests do not lease crawl_frontier rows.
-- Keep their in-flight domains separate from the durable page history.
CREATE TABLE site_activity (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    host text NOT NULL,
    engine text NOT NULL CHECK(engine IN ('directory','webcrawl')),
    started_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX site_activity_recent ON site_activity(started_at);

-- Attribute a link to its referring page, even when the file is on a CDN.
-- Include historical occurrences and avoid indexing paths or query strings.
CREATE INDEX occurrence_site_link ON link_occurrences
 ((regexp_replace(lower(split_part(page_url,'/',3)), '^www[.]', '')),link_id)
 WHERE source_id='webcrawl' OR source_id LIKE 'web:%';
CREATE INDEX occurrence_user_recent ON link_occurrences(first_seen_at DESC) INCLUDE(link_id)
 WHERE source_id LIKE 'web:%';
