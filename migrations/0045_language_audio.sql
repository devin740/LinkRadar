-- Revisit unknown languages only. Existing indexed languages remain unchanged.
ALTER TABLE resource_languages ALTER COLUMN revision SET DEFAULT 3;
