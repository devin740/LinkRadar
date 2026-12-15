-- Keep the icon discovered on a site's own homepage. Images are fetched on demand.
ALTER TABLE sites ADD COLUMN icon_url text NOT NULL DEFAULT '';
CREATE INDEX repos_public_forks_idx ON repos (forks DESC, stars DESC, id) WHERE NOT is_fork;
CREATE INDEX repos_public_category_idx ON repos (category, stars DESC, id) WHERE NOT is_fork;
CREATE INDEX repos_public_created_idx ON repos (gh_created_at DESC NULLS LAST, id) WHERE NOT is_fork;
CREATE INDEX repos_public_stars_idx ON repos (stars DESC, id) WHERE NOT is_fork;
