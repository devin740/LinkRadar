-- Cover the bounded interactive check queue and the per-result availability signal.
CREATE INDEX IF NOT EXISTS search_recent_evidence ON search_evidence(observed_at DESC) INCLUDE (link_id);
CREATE INDEX IF NOT EXISTS resource_links_valid ON resource_links(resource_id)
 WHERE status='active' AND check_state='valid';
INSERT INTO site_categories (slug,name,sort,icon) VALUES
 ('research','科研与数据',72,'🔬'),('culture','文化艺术',75,'🏛️'),('company','企业与品牌',92,'🏢')
ON CONFLICT (slug) DO NOTHING;
