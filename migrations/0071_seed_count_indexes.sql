-- Count only visible resources and active links, without reading the large
-- descriptions, URLs and JSON metadata for every publisher on the page.
CREATE INDEX IF NOT EXISTS seed_published_ids ON resources(id) WHERE status='published';
CREATE INDEX IF NOT EXISTS seed_active_links ON resource_links(id) INCLUDE(resource_id,provider,check_state)
 WHERE status='active';
