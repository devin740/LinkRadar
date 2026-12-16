ALTER TABLE search_tasks
 ADD COLUMN principal text,
 ADD COLUMN request_id text,
 ADD COLUMN result_version bigint NOT NULL DEFAULT 0,
 ADD COLUMN scope text NOT NULL DEFAULT 'online',
 ADD COLUMN reason_code text NOT NULL DEFAULT '',
 ADD COLUMN generation bigint NOT NULL DEFAULT 0,
 ADD UNIQUE(principal,request_id);
CREATE INDEX live_search_jobs ON search_tasks(job_id) WHERE finished_at IS NULL;
CREATE TABLE search_evidence (
 task_id uuid REFERENCES search_tasks ON DELETE CASCADE,
 engine text NOT NULL, link_id bigint REFERENCES resource_links ON DELETE CASCADE,
 observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 version bigint NOT NULL, generation bigint NOT NULL,
 PRIMARY KEY(task_id,engine,link_id)
);
CREATE INDEX search_by_link ON search_evidence(link_id);
CREATE INDEX search_expiry ON search_tasks(expires_at);
CREATE TABLE search_exits (
 worker text PRIMARY KEY, route text NOT NULL, stamp bigint NOT NULL, state text NOT NULL,
 checked timestamptz NOT NULL DEFAULT clock_timestamp(), recheck boolean NOT NULL DEFAULT false
);
CREATE SEQUENCE search_stamp;
ALTER TABLE jobs ADD COLUMN generation bigint NOT NULL DEFAULT 0;
CREATE TABLE search_key (singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton), key text NOT NULL DEFAULT gen_random_uuid()::text);
INSERT INTO search_key DEFAULT VALUES;

-- Only a one-way receipt. No resumable keywords, task or outbox for offline input.
CREATE TABLE offline_intents(
 nonce text PRIMARY KEY, digest text NOT NULL,
 expires_at timestamptz NOT NULL DEFAULT now()+interval '30 minutes'
);
CREATE INDEX offline_expiry ON offline_intents(expires_at);
