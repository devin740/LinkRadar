-- Public catalog descriptions have no download links. Keep them separate
-- from resources and live search evidence. Never count them as active files.
CREATE TABLE metadata_documents (
    source_id text NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    doc_key text NOT NULL,
    title text NOT NULL,
    byline text NOT NULL,
    page text NOT NULL,
    lang text NOT NULL,
    adult boolean NOT NULL,
    search_tsv tsvector NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source_id, doc_key)
);
CREATE INDEX metadata_documents_terms ON metadata_documents USING gin (search_tsv);
