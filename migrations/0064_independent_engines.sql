-- Preserve explicit opt-outs. A new install has no webcrawl yet and uses seed.Sources.
INSERT INTO sources(id,kind,name,enabled,capabilities,config,interval_seconds,request_interval_ms,page_budget,max_concurrency)
SELECT 'directory','directory','网站发现',enabled AND COALESCE(config->'directory_enabled'='true', NOT config @> '{"no_builtin_seeds":true}'),
 ARRAY['directory'],jsonb_strip_nulls(jsonb_build_object('directory_seeds',config->'directory_seeds','exclude_hosts',config->'exclude_hosts',
 'recrawl_hours',config->'recrawl_hours','queue_cap',config->'queue_cap','site_pages',2,'max_depth',4)),
 greatest(60,interval_seconds),greatest(1000,request_interval_ms),least(400,page_budget),least(16,max_concurrency)
FROM sources WHERE id='webcrawl' AND kind='webcrawl' ON CONFLICT DO NOTHING;

ALTER TABLE directory_frontier
 ADD COLUMN depth smallint NOT NULL DEFAULT 0,
 ADD COLUMN checked_at timestamptz,
 ADD COLUMN reason text NOT NULL DEFAULT '',
 ADD COLUMN quality smallint NOT NULL DEFAULT 0,
 ADD COLUMN fingerprint text NOT NULL DEFAULT '',
 ADD COLUMN region text NOT NULL DEFAULT '';
UPDATE directory_frontier SET depth=1 WHERE priority=2;
CREATE INDEX directory_fingerprint ON directory_frontier(fingerprint) WHERE fingerprint<>'';
CREATE INDEX directory_first_due ON directory_frontier(priority DESC,next_at,host) WHERE fetched_at IS NULL;
CREATE INDEX directory_parent ON directory_frontier(origin);
CREATE INDEX IF NOT EXISTS link_created_window ON resource_links(created_at);
CREATE INDEX IF NOT EXISTS directory_recent_check ON directory_frontier(checked_at);
