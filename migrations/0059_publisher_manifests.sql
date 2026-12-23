-- At most one bounded catalogue response per publisher URL. A cursor never
-- resumes within a different edition of the upstream document.
CREATE TABLE publisher_manifests (
 url text PRIMARY KEY,
 digest text NOT NULL,
 body bytea NOT NULL CHECK(octet_length(body)<=6291456),
 fetched_at timestamptz NOT NULL DEFAULT now()
);
