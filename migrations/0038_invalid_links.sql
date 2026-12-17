-- Start with the small set of failed links. Avoid a per-resource probe
-- over the full catalog on every page and facet count.
CREATE INDEX IF NOT EXISTS resource_links_invalid ON resource_links(resource_id)
    WHERE status='active' AND check_state='invalid';
