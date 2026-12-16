-- Routing hints only. A frontier row can never become live search evidence.
ALTER TABLE crawl_frontier ADD COLUMN origin_terms tsvector;
CREATE INDEX crawl_origin_terms ON crawl_frontier USING gin(origin_terms)
 WHERE origin_terms IS NOT NULL;

-- Preserve all prior per-source selections. External keyword dispatch additionally
-- needs the administrator's opt-in, including on upgrades and on background runs.
CREATE VIEW enabled_search_sources AS
SELECT s.id, s.cooldown_until
FROM sources s
WHERE s.kind='search' AND s.enabled AND
 CASE WHEN s.id='search-origin' THEN EXISTS (
   SELECT FROM sources w WHERE w.id='webcrawl' AND w.enabled
    AND (w.cooldown_until IS NULL OR w.cooldown_until<=now()))
 ELSE EXISTS (
   SELECT FROM sources n WHERE n.id='netsearch' AND n.config @> '{"external_search":true}')
 END;
