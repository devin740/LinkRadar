-- Clean up entries collected before the crawler recognised listing pages and navigation
-- labels: a developer/tag/category page is not a work, "友情链接" is not a resource, and an
-- architecture name ("s390x") is not a title.
UPDATE resources SET status = 'hidden', status_reason = 'crawler cleanup: listing page', updated_at = now()
WHERE status = 'published' AND origin_source LIKE 'web:%' AND position('#' in origin_key) = 0
  AND origin_key ~* '^https?://[^/]+/([a-z]{2}(-[a-z]{2})?/)?(developers?|publishers?|authors?|tags?|categor(y|ies)|topics?|labels?|lists?|search|archives?|users?|members?|studios?|genres?|sort|filter)(/|\?|$)';

UPDATE resources SET status = 'hidden', status_reason = 'crawler cleanup: navigation label', updated_at = now()
WHERE status = 'published' AND origin_source LIKE 'web:%'
  AND title ~ '^\s*(友情链接|网站导航|网址导航|地图导航|导航|首页|主页|关于我们|联系我们|免责声明|广告合作|商务合作|意见反馈|留言板|网站地图|会员中心|用户中心|最新更新|热门推荐|排行榜|人民网|新华网|央视网|[0-9]+大网盘.{0,4}|.{0,16}(抽好礼|领红包|签到|对口令|免费领会员))\s*$';

UPDATE resources r SET
  title = regexp_replace(regexp_replace(substring(l.canonical_url from '([^/]+)\.[a-z0-9]+$'), '[-_+]+', ' ', 'g'), '\s+', ' ', 'g'),
  updated_at = now()
FROM resource_links l
WHERE l.resource_id = r.id AND l.provider = 'direct' AND r.status = 'published'
  AND r.title ~* '^\s*(amd64|arm64|aarch64|armhf|armel|i386|i686|x86_64|s390x|ppc64el|ppc64le|mips64el|riscv64|loong64|universal)\s*$'
  AND substring(l.canonical_url from '([^/]+)\.[a-z0-9]+$') IS NOT NULL;

-- titles carrying a reminder to click adverts, or a copy suffix "(1)(1)"
UPDATE resources SET title = btrim(regexp_replace(regexp_replace(title, '[（(][^）)]*(广告|点赞|关注|收藏|记得|返回文章)[^）)]*[）)]', '', 'g'), '(\s*[（(]1[）)])+$', '')), updated_at = now()
WHERE status = 'published' AND (title ~ '[（(][^）)]*(广告|点赞|关注|收藏|记得|返回文章)[^）)]*[）)]' OR title ~ '[（(]1[）)]$')
  AND length(btrim(regexp_replace(regexp_replace(title, '[（(][^）)]*(广告|点赞|关注|收藏|记得|返回文章)[^）)]*[）)]', '', 'g'), '(\s*[（(]1[）)])+$', ''))) >= 2;
