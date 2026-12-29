-- Keep only exclusions. No resources rewrite or synchronous table scan on upgrade.
-- Ingestion, manual edits and the existing batched reclassification pass refresh
-- these records independently of business category and manual category locks.
CREATE TABLE resource_content_flags (
    resource_id bigint PRIMARY KEY REFERENCES resources(id) ON DELETE CASCADE,
    rating text NOT NULL CHECK (rating IN ('adult','sensitive','spam'))
);

-- Also guard older titles before the worker reaches them. This is for direct
-- lookups, subscriptions and other small result sets. Library-wide scans use
-- the sparse exclusion table and recheck the returned cards in the application.
CREATE FUNCTION resource_content_visible(r resources, hide_adult boolean)
RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT (NOT hide_adult OR (r.category <> 'adult' AND lower(coalesce(r.meta->>'upstream_type','')) NOT IN ('adult','xxx')))
    AND NOT EXISTS (SELECT FROM resource_content_flags f WHERE f.resource_id=r.id
       AND (hide_adult OR f.rating='spam'))
    AND title !~ '(扫码|掃碼|加微信?|加群|进群|入群|私聊|关注公众号).{0,12}(领取|領取|获取|獲取|资源|資源|福利|赚钱|全集|下载|下載)|博彩送彩金|日赚[0-9]{2,}|\m(guaranteed profits?|earn money fast|free casino bonus)\M'
    AND (NOT hide_adult OR (
       title !~ '成人(视频|視頻|影片|電影|电影|动漫|动画|動畫|资源|資源)|色情(片|视频|合集|直播)|[无無][码碼](合集|中字|视频|影片)|無修正動画|福利姬|成人向け|アダルト動画|(主播|网红|網紅|私拍|私密|自拍|国产|國產).{0,16}(裸照|裸聊|露点|露點|流出|外泄|性爱|大秀|无码)|\m(porno?|pornhub|xvideos|brazzers|onlyfans|nsfw|hentai|xxx|adult[ .-]+(videos?|movies?|films?)|sex[ .-]+tapes?|fc2[- .]?ppv[- .]?[0-9]{5,8})\M'
       AND title !~ '^(dsod|ssis|ssni|sspd|sone|ipx|ipzz|midv|mide|stars|abp|abw|abf|pred|pppd|juq|jul|jux|juy|meyd|miae|mimk|dasd|dass|fsdss|snis|oksn|ebod|hmn|hnd|wanz|ure|venu|ipz|adn|atid|rbd|shkd|sdjs|sdde|dvdms|urec|mird|miaa|miab|cawd|mogi|sivr|ipvr|kawd|kame|pbd|jufe|focs|nacr|gana|mium|siro|s-cute)[- .]?0?[0-9]{3}([- .]+(c|uc|ch|sub|hd|4k|uhd|720p|1080p|2160p|字幕|中字|中文字幕|mp4|mkv|avi|wmv|torrent))*$'))
 FROM (SELECT translate(lower(normalize(r.title,NFKC)), E'_\u200b\u200c\u200d\ufeff', ' ') AS title) src
$$;
