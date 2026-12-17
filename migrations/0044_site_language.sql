-- Only observed homepages. Avoid scanning unknown sites and probing the
-- full frontier on every language-aware scheduling pass.
CREATE INDEX sites_localized_queue ON sites
    (split_part(lower(replace(lang,'_','-')),'-',1), (resource_pages>0) DESC, last_crawled_at DESC NULLS LAST, id)
    INCLUDE (host)
    WHERE status IN ('ok','pending') AND lang NOT IN ('','und');
