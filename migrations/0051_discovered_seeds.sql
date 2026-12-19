-- Preserve where the crawler actually found the site, including for auto seeds.
ALTER TABLE sites ADD COLUMN IF NOT EXISTS auto_seed_at timestamptz;
CREATE INDEX IF NOT EXISTS sites_auto_seed_due ON sites(next_crawl_at,id)
 WHERE auto_seed_at IS NOT NULL AND status='ok';
