ALTER TABLE resource_links ADD COLUMN manual_check_at timestamptz;
CREATE INDEX manual_checks ON resource_links(manual_check_at) WHERE manual_check_at IS NOT NULL;
ALTER TABLE harvest_topics ADD COLUMN prior_origin text, ADD COLUMN claimed_until timestamptz;
CREATE TABLE search_buckets (
 bucket timestamptz NOT NULL DEFAULT date_trunc('minute',now()),
 term text NOT NULL DEFAULT '', submissions bigint DEFAULT 0, requests bigint DEFAULT 0,
 started bigint DEFAULT 0, offline bigint DEFAULT 0, replays bigint DEFAULT 0, hits bigint DEFAULT 0,
 PRIMARY KEY(bucket,term)
);
CREATE TABLE search_coverage(started timestamptz DEFAULT now());
INSERT INTO search_coverage DEFAULT VALUES;
CREATE VIEW search_window AS SELECT sum(submissions)::bigint AS submissions,
 count(DISTINCT nullif(term,'')) AS terms,sum(requests)::bigint AS requests,sum(started)::bigint AS started,
 sum(offline)::bigint AS offline,sum(replays)::bigint AS replays
 FROM search_buckets WHERE bucket>=date_trunc('minute',now())-interval '1439 minutes';
CREATE FUNCTION record_search_window() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='INSERT' THEN
 INSERT INTO search_buckets(term,submissions)
 SELECT encode(sha256(convert_to(key||NEW.query_key,'UTF8')),'hex'),1 FROM search_key
 ON CONFLICT(bucket,term) DO UPDATE SET submissions=search_buckets.submissions+1;
 ELSIF NEW.finished_at IS NOT NULL AND OLD.finished_at IS NULL THEN
 INSERT INTO search_buckets(offline) VALUES((NEW.scope='offline')::int)
 ON CONFLICT(bucket,term) DO UPDATE SET offline=search_buckets.offline+excluded.offline;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER search_meter AFTER INSERT OR UPDATE OF finished_at ON search_tasks FOR EACH ROW EXECUTE FUNCTION record_search_window();
CREATE TABLE hot_minutes(bucket timestamptz DEFAULT date_trunc('minute',now()),query_key text NOT NULL, uses bigint DEFAULT 1,PRIMARY KEY(bucket,query_key));
CREATE VIEW recent_hot AS SELECT q.keyword,q.query_key,sum(m.uses) AS uses,max(m.bucket) last_seen
 FROM hot_minutes m JOIN search_queries q USING(query_key)
 WHERE m.bucket>now()-interval '7 days' AND q.last_results>0 GROUP BY q.keyword,q.query_key;
ALTER TABLE search_tasks ADD COLUMN requests int NOT NULL DEFAULT 0;
CREATE VIEW core_diagnostics AS
SELECT jsonb_build_object(
 'coverage_start',(SELECT started FROM search_coverage),
 'search_1440_minutes',(SELECT to_jsonb(w) FROM search_window w),
 'reclassification',(SELECT to_jsonb(p) FROM classifier_progress p),
 'oldest_pending_seconds',(SELECT extract(epoch FROM now()-min(created_at)) FROM staged_items WHERE state='pending'),
 'due_unchecked',(SELECT count(*) FROM resource_links WHERE status='active' AND check_state='unchecked' AND check_due_at<=now()),
 'collection',(SELECT jsonb_object_agg(hours,stats) FROM (
 SELECT hours,jsonb_build_object('candidates',sum((r.stats->>'candidates')::bigint),
 'created',sum((r.stats->>'created')::bigint),'duplicates',sum((r.stats->>'unchanged')::bigint),
 'rejected',sum((r.stats->>'rejected')::bigint),'failed_runs',count(*) FILTER(WHERE r.status IN ('failed','timeout')),
 'last_yield',max(r.finished_at) FILTER(WHERE (r.stats->>'created')::bigint>0)) stats FROM (VALUES(24),(168)) t(hours)
 JOIN crawl_runs r ON r.started_at>now()-hours*interval '1 hour' LEFT JOIN sources s ON s.id=r.source_id
 WHERE s.kind IS DISTINCT FROM 'netsearch' GROUP BY hours) a)
) AS payload;
