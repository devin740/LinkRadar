-- Separate from page language. An empty set denotes insufficient evidence.
CREATE TABLE resource_languages (
 resource_id bigint PRIMARY KEY REFERENCES resources(id) ON DELETE CASCADE,
 codes text[] NOT NULL
);
CREATE INDEX resource_languages_codes ON resource_languages USING gin(codes);
