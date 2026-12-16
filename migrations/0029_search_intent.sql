ALTER TABLE search_tasks ADD COLUMN intent jsonb NOT NULL DEFAULT '{}', ADD COLUMN intent_digest text NOT NULL DEFAULT '';
ALTER TABLE search_evidence ADD COLUMN variant smallint NOT NULL DEFAULT 0, ADD COLUMN origin_host text NOT NULL DEFAULT '', ADD COLUMN confidence smallint NOT NULL DEFAULT 0;
CREATE TABLE search_references(
 task_id uuid REFERENCES search_tasks ON DELETE CASCADE,
 version bigint NOT NULL, engine text NOT NULL, variant smallint NOT NULL,
 title text NOT NULL, page text NOT NULL, rights text NOT NULL, adult boolean NOT NULL DEFAULT false,
 observed_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(task_id,engine,page)
);
CREATE TABLE discovery_quota(
 bucket timestamptz NOT NULL, family text NOT NULL,
 used int NOT NULL, PRIMARY KEY(bucket,family)
);
