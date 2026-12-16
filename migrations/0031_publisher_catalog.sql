-- Incremental background cursors. Stable release/asset keys are kept by
-- the normal ingestion pipeline in the search-releases source.
CREATE TABLE release_cursors(
 repo_id bigint PRIMARY KEY REFERENCES repos(id) ON DELETE CASCADE,
 pushed_at timestamptz, release_id bigint NOT NULL, checked_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE book_catalog(
 publisher text NOT NULL CHECK(publisher IN ('aozora','gutenberg')),
 work_id text NOT NULL, title text NOT NULL, author text NOT NULL, reading text NOT NULL,
 rights text NOT NULL, page text NOT NULL, search_tsv tsvector NOT NULL,
 PRIMARY KEY(publisher,work_id,author)
);
CREATE INDEX book_catalog_tsv ON book_catalog USING gin(search_tsv);
CREATE TABLE catalog_imports(publisher text PRIMARY KEY, stamp text NOT NULL, seen_at timestamptz NOT NULL DEFAULT now());
ALTER TABLE book_catalog ADD COLUMN adult boolean NOT NULL DEFAULT false;
