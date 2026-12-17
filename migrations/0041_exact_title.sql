CREATE INDEX IF NOT EXISTS resources_exact_title_short ON resources (lower(left(title,256)),id DESC);
