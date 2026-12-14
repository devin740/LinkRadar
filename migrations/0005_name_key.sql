-- Work-name key of each resource (textsearch.NameKey of its title). Used to classify a
-- resource whose title carries no type signal by the category of the same work collected
-- from a crawled site. Filled by ingest and by the reclassify job.
ALTER TABLE resources ADD COLUMN name_key text NOT NULL DEFAULT '';
CREATE INDEX resources_name_key_idx ON resources (name_key) WHERE name_key <> '';
