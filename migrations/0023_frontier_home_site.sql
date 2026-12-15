-- Discovering a new inbound link raises the priority of its destination's
-- queued homepage. Avoid scanning every detail page for each graph update.
CREATE INDEX IF NOT EXISTS frontier_home_site_idx ON crawl_frontier (site_id)
    WHERE is_home AND state = 'queued';
