-- Registry imports never schedule jobs. Effective versions ignore withdrawn batches.
CREATE TABLE registry_batches (
 id bigserial PRIMARY KEY, imported_at timestamptz NOT NULL DEFAULT now(),
 digest text NOT NULL, withdrawn_at timestamptz
);
CREATE TABLE registry_versions (
 external_id text NOT NULL, batch bigint NOT NULL REFERENCES registry_batches,
 record jsonb NOT NULL, host text NOT NULL, bindings text[] NOT NULL,
 PRIMARY KEY(external_id,batch)
);
CREATE VIEW registry_current AS
 SELECT DISTINCT ON (external_id) v.* FROM registry_versions v JOIN registry_batches b ON b.id=v.batch
 WHERE b.withdrawn_at IS NULL ORDER BY external_id,batch DESC;
CREATE TABLE registry_override(
 external_id text PRIMARY KEY, locked boolean NOT NULL DEFAULT false
);
ALTER TABLE search_tasks ADD COLUMN hybrid boolean NOT NULL DEFAULT false;
ALTER TABLE metadata_documents ADD COLUMN attribution text NOT NULL DEFAULT '';
ALTER TABLE metadata_documents ADD COLUMN rights text NOT NULL DEFAULT '';
ALTER TABLE metadata_documents ADD COLUMN repository text NOT NULL DEFAULT '';
CREATE INDEX metadata_repository ON metadata_documents(source_id,repository) WHERE repository<>'';

