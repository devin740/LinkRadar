-- Conditional re-fetching (ETag / Last-Modified) and indexes for page data and AI queries.
ALTER TABLE crawl_frontier ADD COLUMN IF NOT EXISTS etag text NOT NULL DEFAULT '';
ALTER TABLE crawl_frontier ADD COLUMN IF NOT EXISTS last_modified text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS crawl_frontier_state_idx ON crawl_frontier (state);
CREATE INDEX IF NOT EXISTS resources_published_created_idx ON resources (created_at DESC) WHERE status = 'published';
CREATE INDEX IF NOT EXISTS resource_links_provider_resource_idx ON resource_links (resource_id, provider) WHERE status = 'active';
CREATE INDEX IF NOT EXISTS jobs_running_idx ON jobs (started_at DESC) WHERE state = 'running';
CREATE INDEX IF NOT EXISTS crawl_runs_finished_idx ON crawl_runs (finished_at DESC) WHERE finished_at IS NOT NULL;
