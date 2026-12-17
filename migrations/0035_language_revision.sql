-- Revisit historical unknowns once, without clearing the index during an upgrade.
ALTER TABLE resource_languages ADD COLUMN revision smallint NOT NULL DEFAULT 1;
ALTER TABLE resource_languages ALTER COLUMN revision SET DEFAULT 2;
