-- Split installable applications from distribution media and source archives.
INSERT INTO categories(slug,name,sort,parent) VALUES
 ('linux','Linux 软件',24,'software'),
 ('os-image','系统镜像',86,NULL),
 ('source-archive','源码包',87,NULL),
 ('binary-archive','二进制压缩包',88,NULL)
ON CONFLICT (slug) DO NOTHING;

-- Retire only the old license-specific cursor. Respect an operator's stop switch.
UPDATE source_cursors SET cursor='{}' WHERE source_id='github' AND cursor ? 'LicenseIndex'
 AND EXISTS (SELECT 1 FROM sources WHERE id='github' AND config ? 'licensed_only');
UPDATE sources SET config=config-'licensed_only' WHERE id='github' AND config ? 'licensed_only';
DELETE FROM dashboard_snapshots;
