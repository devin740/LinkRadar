ALTER TABLE staged_items ADD COLUMN next_attempt_at timestamptz NOT NULL DEFAULT now();
CREATE INDEX stage_due ON staged_items(next_attempt_at,id) WHERE state='pending';
CREATE TABLE classifier_progress(
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 target text NOT NULL, ceiling bigint NOT NULL, cursor_id bigint NOT NULL DEFAULT 0,
 processed bigint NOT NULL DEFAULT 0, changed bigint NOT NULL DEFAULT 0,
 failures bigint NOT NULL DEFAULT 0, locked bigint NOT NULL DEFAULT 0,
 completed_at timestamptz
);

CREATE FUNCTION sync_search_job() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.kind='online_search' AND NEW.state IS DISTINCT FROM OLD.state THEN
   IF NEW.state='queued' THEN
     UPDATE search_tasks SET status='queued',reason_code='retry',updated_at=now()
      WHERE job_id=NEW.id AND finished_at IS NULL;
   ELSIF NEW.state IN ('cancelled','dead','failed','succeeded','partial') THEN
     UPDATE search_tasks SET status='failed',finished_at=now(),updated_at=now(),
       reason_code=CASE WHEN NEW.last_error='search_storage' THEN 'storage' ELSE 'job_'||NEW.state END
       WHERE job_id=NEW.id AND finished_at IS NULL;
   END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER sync_search AFTER UPDATE OF state ON jobs FOR EACH ROW EXECUTE FUNCTION sync_search_job();
UPDATE jobs SET state='cancelled',finished_at=now() WHERE kind='online_search' AND state='queued'
 AND EXISTS(SELECT FROM search_tasks t WHERE t.job_id=jobs.id AND t.principal IS NULL);
