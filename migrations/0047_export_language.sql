-- IndexLanguages revisits old project-prefixed exports in small batches.
ALTER TABLE resource_languages ALTER COLUMN revision SET DEFAULT 4;
