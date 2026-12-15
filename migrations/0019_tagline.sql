-- Broader default tagline: LinkRadar indexes far more than netdisk and magnet links now.
-- Only replaces the old defaults; a tagline an operator wrote stays.
UPDATE settings SET value = jsonb_set(value, '{tagline}', to_jsonb('全网资源雷达，一搜即达'::text))
WHERE key IN ('app', 'site') AND value->>'tagline' IN ('自动发现、整理与检索公开的网盘与磁力资源', '自动整理的网盘与磁力资源索引');
