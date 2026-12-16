-- Only newly created keyword-harvest links get credit. Never tag a link
-- retroactively just because an interactive search found it again.
ALTER TABLE resource_links ADD COLUMN harvest_engine text, ADD COLUMN harvest_lang text;
CREATE INDEX harvest_week ON resource_links (created_at,harvest_lang,harvest_engine)
 WHERE harvest_engine IS NOT NULL;
