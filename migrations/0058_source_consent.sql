-- Keep resources, history, administrator accounts and per-source settings.
-- A saved queue, URL, or secret from an earlier release is not new consent.
UPDATE settings SET value=value||'{"online_search_enabled":false,"hybrid_default":false}'::jsonb WHERE key='app';
UPDATE sources SET enabled=false,backfill_enabled=false WHERE kind NOT IN ('webcrawl','ingest','peer');
UPDATE sources SET config=config||'{"external_search":false}'::jsonb WHERE id='netsearch';
UPDATE sources SET config=(config - 'seeds')||jsonb_build_object('prior_seeds',config->'seeds','seeds','[]'::jsonb)
 WHERE id='webcrawl' AND jsonb_typeof(config->'seeds')='array' AND config->'seeds'<>'[]'::jsonb;
-- Remove the old automatic matchers on upgrades, without touching resource records.
DELETE FROM classification_rules WHERE category IN ('software','game','pcgame','consolegame')
 AND kind IN ('keyword','extension') AND pattern IN ('switch','nsp','xci','fitgirl','学习版','免安装','破解','破解版','激活码','激活','绿色版');
DELETE FROM site_rules WHERE category IN ('resource','res-soft','game-download') AND pattern IN ('绿色软件','绿色版','破解','破解游戏');
