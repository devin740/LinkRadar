-- Retire inter-instance transfer. Keep the library, link provenance, run
-- history, local backups and operator-managed sources intact.
UPDATE jobs SET state='cancelled', finished_at=now(), lease_owner='', lease_until=NULL
 WHERE state IN ('queued','running') AND kind='discover'
 AND payload->>'source_id' IN (SELECT id FROM sources WHERE kind IN ('federation_push','federation_pull','peer'));
DELETE FROM sources WHERE kind IN ('federation_push','federation_pull','peer');
DROP TABLE IF EXISTS federation_peers;
UPDATE settings SET value=value-'hub_enabled' WHERE key IN ('app','site') AND value ? 'hub_enabled';
UPDATE sources SET config=config-'allow_sharing' WHERE config ? 'allow_sharing';
