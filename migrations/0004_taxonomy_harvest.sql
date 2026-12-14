-- Two-level categories, keyword harvesting and faster default crawl budgets.

-- ---------- categories: a parent (top-level) and its subcategories ----------
-- resources.category holds the most specific category that the classifier is confident
-- about: a subcategory when one leads clearly, otherwise the top-level category.
ALTER TABLE categories ADD COLUMN parent text REFERENCES categories(slug) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX categories_parent_idx ON categories (parent);

INSERT INTO categories (slug, name, sort, parent) VALUES
 ('movie',       '电影',       11, 'video'),
 ('tv',          '电视剧',     12, 'video'),
 ('anime',       '动漫',       13, 'video'),
 ('variety',     '综艺',       14, 'video'),
 ('documentary', '纪录片',     15, 'video'),
 ('shortdrama',  '短剧',       16, 'video'),
 ('windows',     'Windows 软件', 21, 'software'),
 ('macos',       'Mac 软件',   22, 'software'),
 ('android',     '安卓应用',   23, 'software'),
 ('ios',         'iOS 应用',   24, 'software'),
 ('exam',        '考试考证',   31, 'course'),
 ('programming', '编程与 IT',  32, 'course'),
 ('language',    '外语学习',   33, 'course'),
 ('novel',       '小说',       41, 'book'),
 ('audiobook',   '有声书',     42, 'book'),
 ('lossless',    '无损音乐',   61, 'music'),
 ('pcgame',      'PC 游戏',    71, 'game'),
 ('consolegame', '主机游戏',   72, 'game'),
 ('mobilegame',  '手机游戏',   73, 'game')
ON CONFLICT (slug) DO NOTHING;

-- Move the subtype-specific default rules to their subcategory. Only untouched defaults move
-- (same category/pattern as seeded); rules an operator added or edited stay where they are.
UPDATE classification_rules SET category='tv' WHERE category='video' AND kind='keyword' AND pattern IN
  ('电视剧','剧集','美剧','韩剧','日剧','国产剧','re:第[0-9一二三四五六七八九十]+季','re:全[0-9]+集','re:[（(][0-9]+集[)）]','re:\bs[0-9]{1,2}e[0-9]{1,3}\b');
UPDATE classification_rules SET category='shortdrama'  WHERE category='video' AND kind='keyword' AND pattern='短剧';
UPDATE classification_rules SET category='documentary' WHERE category='video' AND kind='keyword' AND pattern='纪录片';
UPDATE classification_rules SET category='variety'     WHERE category='video' AND kind='keyword' AND pattern='综艺';
UPDATE classification_rules SET category='anime'       WHERE category='video' AND kind='keyword' AND pattern IN ('番剧','动画');
UPDATE classification_rules SET category='movie'       WHERE category='video' AND kind='keyword' AND pattern='电影';
UPDATE classification_rules SET category='movie'       WHERE category='video' AND kind='upstream_type' AND pattern='movie';
UPDATE classification_rules SET category='tv'          WHERE category='video' AND kind='upstream_type' AND pattern='tv_show';
UPDATE classification_rules SET category='movie'       WHERE category='video' AND kind='source_hint' AND pattern='电影';
UPDATE classification_rules SET category='tv'          WHERE category='video' AND kind='source_hint' AND pattern='电视剧';
UPDATE classification_rules SET category='shortdrama'  WHERE category='video' AND kind='source_hint' AND pattern='短剧';
UPDATE classification_rules SET category='variety'     WHERE category='video' AND kind='source_hint' AND pattern='综艺';
UPDATE classification_rules SET category='anime'       WHERE category='video' AND kind='source_hint' AND pattern='动漫';
UPDATE classification_rules SET category='documentary' WHERE category='video' AND kind='source_hint' AND pattern='纪录片';
UPDATE classification_rules SET category='mobilegame'  WHERE category='game' AND kind='keyword' AND pattern='手游';
UPDATE classification_rules SET category='consolegame' WHERE category='game' AND (kind='keyword' AND pattern IN ('switch','nsp','xci') OR kind='extension' AND pattern IN ('nsp','xci'));
UPDATE classification_rules SET category='pcgame'      WHERE category='game' AND kind='keyword' AND pattern IN ('steam','fitgirl','gog');
UPDATE classification_rules SET category='audiobook'   WHERE category='book' AND kind='keyword' AND pattern='有声书';
UPDATE classification_rules SET category='audiobook'   WHERE category='book' AND kind='upstream_type' AND pattern='audiobook';
UPDATE classification_rules SET category='novel'       WHERE category='book' AND kind='keyword' AND pattern='小说';
UPDATE classification_rules SET category='lossless'    WHERE category='music' AND kind IN ('keyword','extension') AND pattern IN ('无损','flac','ape');
UPDATE classification_rules SET category='macos'       WHERE category='software' AND (kind='keyword' AND pattern='macos' OR kind='extension' AND pattern IN ('dmg','pkg'));
UPDATE classification_rules SET category='android'     WHERE category='software' AND (kind='keyword' AND pattern='apk' OR kind='extension' AND pattern='apk');
UPDATE classification_rules SET category='windows'     WHERE category='software' AND (kind='keyword' AND pattern='windows' OR kind='extension' AND pattern IN ('exe','msi'));
UPDATE classification_rules SET category='exam'        WHERE category='course' AND kind='keyword' AND pattern='考研';

-- New rules. A subcategory's best score also counts toward its parent, so these both pick the
-- top-level category and the subcategory.
INSERT INTO classification_rules (category, kind, pattern, weight) VALUES
 ('movie','keyword','院线',0.5),('movie','keyword','剧场版',0.3),('movie','keyword','导演剪辑版',0.6),('movie','keyword','高清电影',0.8),
 ('movie','keyword','re:bd(国语|中字|中英|双语|粤语)',0.6),('movie','keyword','re:hd(国语|中字|中英|双语|粤语)',0.5),
 ('movie','source_hint','电影',0.9),('movie','source_hint','高分电影',0.9),
 ('tv','keyword','re:更新至?第?[0-9]+集',0.6),('tv','keyword','re:[0-9]+集全',0.5),('tv','keyword','连续剧',0.8),('tv','keyword','港剧',0.8),
 ('tv','keyword','台剧',0.8),('tv','keyword','泰剧',0.8),('tv','keyword','英剧',0.8),('tv','keyword','网剧',0.7),('tv','keyword','re:\bs[0-9]{1,2}\b.*(complete|全集)',0.5),
 ('tv','source_hint','剧集',0.9),('tv','source_hint','国产剧',0.9),('tv','source_hint','美剧',0.9),('tv','source_hint','韩剧',0.9),('tv','source_hint','日剧',0.9),
 ('anime','keyword','动漫',0.8),('anime','keyword','国漫',0.8),('anime','keyword','新番',0.8),('anime','keyword','日漫',0.7),
 ('anime','keyword','动画片',0.8),('anime','keyword','ova',0.4),('anime','source_hint','动画',0.9),('anime','source_hint','番剧',0.9),
 ('anime','source_hint','国漫',0.9),('anime','upstream_type','anime',0.9),
 ('variety','keyword','re:第[0-9]+期',0.5),('variety','keyword','真人秀',0.7),('variety','keyword','脱口秀',0.6),('variety','keyword','晚会',0.5),
 ('variety','source_hint','综艺节目',0.9),
 ('documentary','keyword','纪实',0.5),('documentary','keyword','国家地理',0.6),('documentary','keyword','bbc',0.3),('documentary','keyword','探索频道',0.6),
 ('documentary','source_hint','记录片',0.9),
 ('shortdrama','keyword','微短剧',0.9),('shortdrama','keyword','爽剧',0.5),('shortdrama','keyword','re:[（(]?[0-9]{2,3}集[)）]?\s*短剧',0.6),
 ('shortdrama','source_hint','微短剧',0.9),
 ('windows','keyword','win10',0.5),('windows','keyword','win11',0.5),('windows','keyword','win7',0.5),('windows','keyword','x64',0.3),
 ('windows','keyword','pc版',0.3),('windows','keyword','re:for windows',0.5),
 ('macos','keyword','mac版',0.6),('macos','keyword','re:for mac',0.6),('macos','keyword','mac',0.3),
 ('android','keyword','安卓',0.6),('android','keyword','android',0.5),('android','keyword','手机版',0.3),('android','keyword','tv版',0.4),
 ('ios','keyword','ios',0.4),('ios','keyword','ipa',0.6),('ios','keyword','iphone',0.4),('ios','keyword','ipad',0.4),('ios','extension','ipa',0.8),
 ('exam','keyword','公务员',0.6),('exam','keyword','考公',0.7),('exam','keyword','教资',0.7),('exam','keyword','四六级',0.6),('exam','keyword','考证',0.6),
 ('exam','keyword','法考',0.7),('exam','keyword','注会',0.7),('exam','keyword','cpa',0.4),('exam','keyword','高考',0.6),('exam','keyword','中考',0.6),
 ('programming','keyword','python',0.5),('programming','keyword','java',0.5),('programming','keyword','编程',0.6),('programming','keyword','前端',0.5),
 ('programming','keyword','算法',0.4),('programming','keyword','机器学习',0.5),('programming','keyword','深度学习',0.5),('programming','keyword','运维',0.5),
 ('programming','keyword','golang',0.5),('programming','keyword','数据库',0.4),('programming','keyword','人工智能',0.4),
 ('language','keyword','英语',0.5),('language','keyword','日语',0.6),('language','keyword','韩语',0.6),('language','keyword','雅思',0.7),
 ('language','keyword','托福',0.7),('language','keyword','口语',0.4),('language','keyword','单词',0.3),
 ('novel','keyword','网文',0.7),('novel','keyword','全本',0.5),('novel','keyword','txt',0.4),('novel','keyword','完本',0.5),('novel','extension','txt',0.5),
 ('audiobook','keyword','有声小说',0.9),('audiobook','keyword','评书',0.7),('audiobook','keyword','广播剧',0.7),('audiobook','keyword','听书',0.6),
 ('lossless','keyword','hi-res',0.5),('lossless','keyword','dsd',0.5),('lossless','keyword','24bit',0.4),('lossless','extension','dsf',0.8),
 ('pcgame','keyword','pc游戏',0.8),('pcgame','keyword','单机游戏',0.8),('pcgame','keyword','豪华版',0.3),('pcgame','keyword','免安装',0.4),
 ('pcgame','keyword','学习版',0.3),('pcgame','keyword','中文版游戏',0.6),
 ('consolegame','keyword','ps4',0.6),('consolegame','keyword','ps5',0.6),('consolegame','keyword','xbox',0.5),('consolegame','keyword','ns游戏',0.8),
 ('consolegame','keyword','3ds',0.5),('consolegame','keyword','psv',0.5),
 ('mobilegame','keyword','手机游戏',0.8),('mobilegame','keyword','安卓游戏',0.8),('mobilegame','keyword','ios游戏',0.8),
 ('game','keyword','游戏合集',0.8),('game','keyword','re:全dlc',0.6)
ON CONFLICT (category, kind, pattern) DO NOTHING;

-- ---------- keyword harvesting ----------
-- One row per keyword that the background harvester has searched or may search. origin:
-- hot (users' searches), title (names of recently collected works), seed (built-in list),
-- manual (added by an operator).
CREATE TABLE harvest_topics (
    query_key   text PRIMARY KEY,
    keyword     text NOT NULL,
    origin      text NOT NULL DEFAULT 'seed',
    enabled     boolean NOT NULL DEFAULT true,
    runs        int NOT NULL DEFAULT 0,
    last_found  int NOT NULL DEFAULT 0,
    total_found int NOT NULL DEFAULT 0,
    last_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX harvest_topics_due_idx ON harvest_topics (enabled, last_at NULLS FIRST);

-- ---------- faster defaults for built-in sources (only rows still at the old defaults) ----------
UPDATE sources SET backfill_interval_seconds=120, request_interval_ms=2000, page_budget=5, item_budget=60
 WHERE id IN ('dygang','xb6v') AND backfill_interval_seconds=3600 AND request_interval_ms=3000;
UPDATE sources SET backfill_interval_seconds=120, request_interval_ms=2000, page_budget=10, item_budget=60
 WHERE id='488run' AND backfill_interval_seconds=3600 AND request_interval_ms=3000;
