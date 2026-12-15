-- Lanes for initial visits, neglected pages and busy hosts.
CREATE INDEX IF NOT EXISTS frontier_first_home_idx ON crawl_frontier (priority DESC, next_at)
    WHERE state='queued' AND is_home AND fetched_at IS NULL;
CREATE INDEX IF NOT EXISTS frontier_explore_idx ON crawl_frontier (next_at)
    WHERE state='queued' AND NOT is_home AND priority < 70;
CREATE INDEX IF NOT EXISTS frontier_busy_idx ON crawl_frontier (host) WHERE state='running';
CREATE INDEX IF NOT EXISTS sites_pending_idx ON sites (inbound DESC, first_seen_at) WHERE status='pending';

-- Links from resource pages identify repositories outside the star search windows.
CREATE TABLE repo_discoveries (
    full_name text PRIMARY KEY,
    discovered_from text NOT NULL,
    discovered_at timestamptz NOT NULL DEFAULT now(),
    next_at timestamptz NOT NULL DEFAULT now(),
    attempts integer NOT NULL DEFAULT 0
);
CREATE INDEX repo_discoveries_due_idx ON repo_discoveries (next_at);
CREATE INDEX IF NOT EXISTS repos_lower_name_idx ON repos (lower(full_name));

INSERT INTO classification_rules (category,kind,pattern,weight) VALUES
    ('dataset','source_hint','数据集',1.5),('dataset','source_hint','Dataset',1.5),
    ('course','source_hint','Course',1.1),('comic','source_hint','漫画',1.0),
    ('book','source_hint','电子书',1.0),('music','source_hint','音频',0.9),
    ('anime','source_hint','Anime',0.9),('software','source_hint','Software',0.9),
    ('audiobook','upstream_type','audiobook',0.9)
ON CONFLICT (category,kind,pattern) DO NOTHING;

INSERT INTO site_rules (category,kind,pattern,weight) VALUES
    ('res-bt','keyword','magnet search',1),('res-bt','keyword','torrents',0.85),
    ('res-bt','keyword','磁链',0.85),('res-bt','keyword','磁力搜索',0.9),
    ('res-netdisk','keyword','云盘分享',0.9),('res-netdisk','keyword','网盘分享',0.9),
    ('tech-oss','keyword','开源项目',0.9),('tech-oss','keyword','open-source',0.8)
ON CONFLICT (category,kind,pattern) DO NOTHING;
