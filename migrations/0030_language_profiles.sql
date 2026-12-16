-- A validator from a legacy localized response cannot validate a neutral request.
ALTER TABLE crawl_frontier ADD COLUMN validator_profile text NOT NULL DEFAULT '';
ALTER TABLE harvest_topics ADD COLUMN pack_version integer NOT NULL DEFAULT 0,
 ADD COLUMN lang text NOT NULL DEFAULT 'und', ADD COLUMN category text NOT NULL DEFAULT '';
