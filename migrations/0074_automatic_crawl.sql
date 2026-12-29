-- The directory stores hints, never permission to visit a resource page.
-- Old verified sites join the ordinary sampling lane only after opt-in.
ALTER TABLE directory_frontier
    ADD COLUMN resource_lead boolean NOT NULL DEFAULT false,
    ADD COLUMN resource_signal smallint NOT NULL DEFAULT 0,
    ADD COLUMN resource_path text NOT NULL DEFAULT '',
    ADD COLUMN probe_due timestamptz NOT NULL DEFAULT '-infinity',
    ADD COLUMN probed_at timestamptz;
ALTER TABLE directory_progress ADD COLUMN site_id bigint NOT NULL DEFAULT 0;
CREATE INDEX directory_probe_due ON directory_frontier (probe_due,host)
    WHERE fetched_at IS NOT NULL AND reason='' AND priority<4;
CREATE INDEX directory_probe_signal ON directory_frontier (resource_signal DESC,probe_due,host)
    WHERE fetched_at IS NOT NULL AND reason='' AND priority<4 AND resource_signal>0;
CREATE INDEX directory_resource_leads ON directory_frontier (next_at,host)
    WHERE resource_lead AND checked_at IS NULL AND priority=2;
CREATE INDEX directory_unchecked ON directory_frontier (queued_at) WHERE checked_at IS NULL;

-- Automatic work must remain distinguishable after restarts and permission changes.
ALTER TABLE crawl_frontier ADD COLUMN automatic boolean NOT NULL DEFAULT false;
CREATE INDEX crawl_automatic_pending ON crawl_frontier (next_at,host)
    WHERE automatic AND state='queued';
