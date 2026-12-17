-- Published category pages read narrow, ordered ID ranges before loading metadata.
CREATE INDEX resources_browse_recent ON resources(category, created_at DESC, id DESC) WHERE status='published';
CREATE INDEX frontier_site_window ON crawl_frontier(site_id,host,created_at DESC) INCLUDE (state) WHERE NOT is_home;
CREATE INDEX search_queries_recent ON search_queries(last_at DESC);
