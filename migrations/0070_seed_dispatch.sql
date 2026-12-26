-- Cheap wake-up probe even with hundreds of thousands of ordinary pages.
CREATE INDEX frontier_submitted_due ON crawl_frontier(next_at)
 WHERE depth=0 AND priority=110 AND state='queued';
