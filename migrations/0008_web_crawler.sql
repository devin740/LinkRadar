-- Whole-web crawler and website directory.
--
-- The crawler starts from seed pages, follows links to new websites, records every website
-- it reaches in `sites` (title, description, category: the website directory) and extracts
-- netdisk / magnet links from any page into the resource library. Websites that turn out to
-- publish resource links get a larger page budget and are revisited more often.

-- ---------- website directory ----------
CREATE TABLE site_categories (
    slug  text PRIMARY KEY,
    name  text NOT NULL,
    sort  int  NOT NULL DEFAULT 100,
    icon  text NOT NULL DEFAULT ''
);
INSERT INTO site_categories (slug, name, sort, icon) VALUES
 ('resource',  '资源下载',   10, '📦'),
 ('video',     '影视娱乐',   20, '🎬'),
 ('anime',     '动漫二次元', 25, '🧸'),
 ('music',     '音乐音频',   30, '🎵'),
 ('reading',   '阅读文学',   35, '📚'),
 ('game',      '游戏',       40, '🎮'),
 ('tech',      '技术开发',   50, '💻'),
 ('ai',        'AI 工具',    55, '🤖'),
 ('tools',     '实用工具',   60, '🧰'),
 ('design',    '设计素材',   65, '🎨'),
 ('education', '学习教育',   70, '🎓'),
 ('news',      '新闻资讯',   80, '📰'),
 ('community', '社区论坛',   85, '💬'),
 ('blog',      '个人博客',   86, '✍️'),
 ('shopping',  '购物电商',   90, '🛒'),
 ('finance',   '金融财经',   95, '💹'),
 ('life',      '生活服务',  100, '🏠'),
 ('travel',    '旅行出行',  105, '✈️'),
 ('health',    '医疗健康',  110, '🩺'),
 ('sports',    '体育运动',  115, '⚽'),
 ('gov',       '政府机构',  120, '🏛️'),
 ('portal',    '门户导航',  125, '🧭'),
 ('adult',     '成人内容',  900, '🔞'),
 ('uncategorized', '未分类', 999, '❔');

CREATE TABLE sites (
    id                  bigserial PRIMARY KEY,
    host                text NOT NULL UNIQUE,     -- lower-case host without "www." (":port" kept when non-default)
    url                 text NOT NULL,            -- home page
    title               text NOT NULL DEFAULT '',
    description         text NOT NULL DEFAULT '',
    keywords            text NOT NULL DEFAULT '',
    lang                text NOT NULL DEFAULT '',
    category            text NOT NULL DEFAULT 'uncategorized' REFERENCES site_categories(slug) ON UPDATE CASCADE ON DELETE SET DEFAULT,
    category_confidence real NOT NULL DEFAULT 0,
    category_evidence   jsonb NOT NULL DEFAULT '{}',
    status              text NOT NULL DEFAULT 'pending'
                        CHECK (status IN ('pending','ok','unreachable','blocked','hidden')),
    http_status         int NOT NULL DEFAULT 0,
    error               text NOT NULL DEFAULT '',
    inbound             int NOT NULL DEFAULT 0,   -- distinct websites linking here
    pages_queued        int NOT NULL DEFAULT 0,   -- pages admitted to the crawl queue (budget check)
    pages_crawled       int NOT NULL DEFAULT 0,
    resource_pages      int NOT NULL DEFAULT 0,   -- pages that carried netdisk/magnet links
    resource_links      int NOT NULL DEFAULT 0,
    discovered_from     text NOT NULL DEFAULT '',
    manual_locks        text[] NOT NULL DEFAULT '{}',   -- category, status
    first_seen_at       timestamptz NOT NULL DEFAULT now(),
    last_crawled_at     timestamptz,
    next_crawl_at       timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    search_tsv          tsvector
);
CREATE INDEX sites_category_idx ON sites (category, status, inbound DESC);
CREATE INDEX sites_status_first_idx ON sites (status, first_seen_at DESC);
CREATE INDEX sites_resource_idx ON sites (resource_pages DESC) WHERE resource_pages > 0;
CREATE INDEX sites_recrawl_idx ON sites (next_crawl_at) WHERE status = 'ok';
CREATE INDEX sites_tsv_idx ON sites USING gin (search_tsv);

CREATE TABLE site_links (
    from_site bigint NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    to_site   bigint NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    first_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (from_site, to_site)
);
CREATE INDEX site_links_to_idx ON site_links (to_site);

-- Website classification rules (same engine and rule kinds as resources).
-- keyword: title (full weight) / description+keywords (half); source_hint: crawler facts
-- such as "tld:gov.cn" or "has_resource_links".
CREATE TABLE site_rules (
    id         serial PRIMARY KEY,
    category   text NOT NULL REFERENCES site_categories(slug) ON UPDATE CASCADE ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('keyword','source_hint')),
    pattern    text NOT NULL,
    weight     real NOT NULL DEFAULT 0.5,
    enabled    boolean NOT NULL DEFAULT true,
    UNIQUE (category, kind, pattern)
);
INSERT INTO site_rules (category, kind, pattern, weight) VALUES
 ('resource','keyword','网盘',0.6),('resource','keyword','资源',0.4),('resource','keyword','下载站',0.7),('resource','keyword','资源分享',0.8),
 ('resource','keyword','百度云',0.6),('resource','keyword','夸克',0.5),('resource','keyword','阿里云盘',0.6),('resource','keyword','磁力',0.6),
 ('resource','keyword','bt下载',0.7),('resource','keyword','种子',0.4),('resource','keyword','软件下载',0.7),('resource','keyword','破解',0.4),
 ('resource','keyword','绿色软件',0.7),('resource','keyword','免费下载',0.5),('resource','source_hint','has_resource_links',0.9),
 ('video','keyword','电影',0.6),('video','keyword','影视',0.7),('video','keyword','在线观看',0.8),('video','keyword','电视剧',0.6),('video','keyword','美剧',0.6),
 ('video','keyword','韩剧',0.6),('video','keyword','视频',0.4),('video','keyword','影院',0.7),('video','keyword','综艺',0.5),('video','keyword','直播',0.4),
 ('video','keyword','短剧',0.6),('video','keyword','movie',0.5),
 ('anime','keyword','动漫',0.7),('anime','keyword','动画',0.5),('anime','keyword','番剧',0.8),('anime','keyword','二次元',0.8),('anime','keyword','漫画',0.6),
 ('anime','keyword','acg',0.7),('anime','keyword','anime',0.7),('anime','keyword','manga',0.6),
 ('music','keyword','音乐',0.7),('music','keyword','歌曲',0.6),('music','keyword','无损',0.5),('music','keyword','电台',0.5),('music','keyword','music',0.6),
 ('music','keyword','播客',0.5),('music','keyword','有声',0.5),
 ('reading','keyword','小说',0.7),('reading','keyword','电子书',0.8),('reading','keyword','读书',0.6),('reading','keyword','书籍',0.6),('reading','keyword','文学',0.6),
 ('reading','keyword','阅读',0.5),('reading','keyword','ebook',0.6),('reading','keyword','txt下载',0.6),
 ('game','keyword','游戏',0.7),('game','keyword','手游',0.7),('game','keyword','单机',0.5),('game','keyword','攻略',0.4),('game','keyword','steam',0.5),
 ('game','keyword','电竞',0.6),('game','keyword','game',0.5),('game','keyword','游民',0.5),
 ('tech','keyword','编程',0.7),('tech','keyword','开发者',0.7),('tech','keyword','程序员',0.7),('tech','keyword','开源',0.6),('tech','keyword','技术',0.4),
 ('tech','keyword','github',0.6),('tech','keyword','linux',0.5),('tech','keyword','python',0.5),('tech','keyword','java',0.4),('tech','keyword','api',0.3),
 ('tech','keyword','云计算',0.6),('tech','keyword','服务器',0.4),('tech','keyword','developer',0.6),('tech','keyword','documentation',0.4),('tech','keyword','文档',0.3),
 ('ai','keyword','ai',0.5),('ai','keyword','人工智能',0.7),('ai','keyword','大模型',0.8),('ai','keyword','chatgpt',0.7),('ai','keyword','gpt',0.5),
 ('ai','keyword','ai绘画',0.8),('ai','keyword','智能体',0.6),('ai','keyword','机器学习',0.5),('ai','keyword','llm',0.7),
 ('tools','keyword','在线工具',0.8),('tools','keyword','工具箱',0.7),('tools','keyword','转换',0.4),('tools','keyword','生成器',0.5),('tools','keyword','计算器',0.6),
 ('tools','keyword','翻译',0.5),('tools','keyword','压缩',0.4),('tools','keyword','tool',0.4),('tools','keyword','tools',0.5),('tools','keyword','效率',0.4),
 ('design','keyword','设计',0.6),('design','keyword','素材',0.7),('design','keyword','图标',0.6),('design','keyword','字体',0.6),('design','keyword','配色',0.7),
 ('design','keyword','壁纸',0.5),('design','keyword','图片',0.3),('design','keyword','模板',0.4),('design','keyword','icon',0.5),('design','keyword','design',0.5),
 ('education','keyword','教育',0.6),('education','keyword','学习',0.5),('education','keyword','课程',0.6),('education','keyword','考试',0.6),('education','keyword','大学',0.6),
 ('education','keyword','学院',0.6),('education','keyword','学校',0.6),('education','keyword','网课',0.7),('education','keyword','考研',0.6),('education','keyword','教程',0.4),
 ('education','source_hint','tld:edu.cn',0.9),('education','source_hint','tld:edu',0.9),
 ('news','keyword','新闻',0.7),('news','keyword','资讯',0.6),('news','keyword','头条',0.5),('news','keyword','日报',0.6),('news','keyword','时报',0.6),
 ('news','keyword','快讯',0.6),('news','keyword','news',0.6),('news','keyword','媒体',0.4),
 ('community','keyword','论坛',0.8),('community','keyword','社区',0.7),('community','keyword','bbs',0.8),('community','keyword','贴吧',0.7),('community','keyword','问答',0.5),
 ('community','keyword','forum',0.7),('community','keyword','交流',0.3),
 ('blog','keyword','博客',0.8),('blog','keyword','blog',0.7),('blog','keyword','的个人网站',0.7),('blog','keyword','随笔',0.5),('blog','keyword','笔记',0.4),
 ('shopping','keyword','商城',0.7),('shopping','keyword','购物',0.7),('shopping','keyword','优惠',0.5),('shopping','keyword','折扣',0.5),('shopping','keyword','正品',0.5),
 ('shopping','keyword','旗舰店',0.6),('shopping','keyword','shop',0.5),('shopping','keyword','store',0.4),
 ('finance','keyword','财经',0.7),('finance','keyword','金融',0.7),('finance','keyword','股票',0.7),('finance','keyword','基金',0.6),('finance','keyword','理财',0.6),
 ('finance','keyword','银行',0.6),('finance','keyword','证券',0.7),('finance','keyword','保险',0.5),
 ('life','keyword','生活',0.4),('life','keyword','美食',0.6),('life','keyword','菜谱',0.7),('life','keyword','房产',0.6),('life','keyword','招聘',0.6),
 ('life','keyword','求职',0.6),('life','keyword','汽车',0.5),('life','keyword','家居',0.5),('life','keyword','天气',0.6),('life','keyword','外卖',0.6),
 ('travel','keyword','旅游',0.7),('travel','keyword','旅行',0.7),('travel','keyword','酒店',0.6),('travel','keyword','机票',0.7),('travel','keyword','火车票',0.7),
 ('travel','keyword','地图',0.5),('travel','keyword','攻略',0.2),
 ('health','keyword','医院',0.7),('health','keyword','健康',0.6),('health','keyword','医疗',0.7),('health','keyword','医生',0.6),('health','keyword','药品',0.6),
 ('sports','keyword','体育',0.7),('sports','keyword','足球',0.7),('sports','keyword','篮球',0.7),('sports','keyword','nba',0.7),('sports','keyword','赛事',0.5),
 ('sports','keyword','健身',0.5),
 ('gov','keyword','人民政府',0.9),('gov','keyword','政务',0.7),('gov','source_hint','tld:gov.cn',0.9),('gov','source_hint','tld:gov',0.9),
 ('portal','keyword','网址导航',0.9),('portal','keyword','导航',0.6),('portal','keyword','门户',0.6),('portal','keyword','网址大全',0.9),('portal','keyword','hao123',0.8),
 ('adult','keyword','成人',0.6),('adult','keyword','色情',0.9),('adult','keyword','porn',0.9),('adult','keyword','av在线',0.9),('adult','keyword','xxx',0.6),
 ('adult','keyword','18禁',0.9),('adult','keyword','无码',0.8),('adult','keyword','福利姬',0.9),('adult','keyword','hentai',0.9),('adult','keyword','sex',0.6);

-- ---------- crawl queue ----------
CREATE TABLE crawl_frontier (
    url          text PRIMARY KEY,
    host         text NOT NULL,
    site_id      bigint REFERENCES sites(id) ON DELETE CASCADE,
    depth        int NOT NULL DEFAULT 0,          -- clicks from the site's home page
    priority     int NOT NULL DEFAULT 50,
    state        text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','running','done','failed','skipped')),
    attempts     int NOT NULL DEFAULT 0,
    is_home      boolean NOT NULL DEFAULT false,
    next_at      timestamptz NOT NULL DEFAULT now(),
    lease_until  timestamptz,
    fetched_at   timestamptz,
    http_status  int NOT NULL DEFAULT 0,
    found_links  int NOT NULL DEFAULT 0,
    error        text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX crawl_frontier_due_idx ON crawl_frontier (priority DESC, next_at) WHERE state = 'queued';
CREATE INDEX crawl_frontier_host_idx ON crawl_frontier (host, state);
CREATE INDEX crawl_frontier_fetched_idx ON crawl_frontier (fetched_at DESC) WHERE fetched_at IS NOT NULL;

CREATE TABLE robots_cache (
    host       text PRIMARY KEY,
    status     int NOT NULL,
    body       text NOT NULL DEFAULT '',
    fetched_at timestamptz NOT NULL DEFAULT now()
);

-- ---------- adult content: a category shown or hidden by the hide_adult setting ----------
-- (previously hidden at ingest; hiding is now a display filter that can be switched off)
INSERT INTO categories (slug, name, sort) VALUES ('adult', '成人', 900) ON CONFLICT (slug) DO NOTHING;
UPDATE classification_rules SET category='adult' WHERE category='other' AND kind='upstream_type' AND pattern='xxx';
INSERT INTO classification_rules (category, kind, pattern, weight) VALUES
 ('adult','upstream_type','xxx',0.9),('adult','source_hint','成人',0.9),('adult','keyword','18禁',0.9),('adult','keyword','色情',0.9),
 ('adult','keyword','无码',0.7),('adult','keyword','有码',0.6),('adult','keyword','里番',0.8),('adult','keyword','hentai',0.8),
 ('adult','keyword','jav',0.5),('adult','keyword','福利姬',0.9),('adult','keyword','成人',0.5)
ON CONFLICT (category, kind, pattern) DO NOTHING;
UPDATE resources SET status='published', status_reason='', category='adult'
 WHERE status='hidden' AND status_reason='adult_content' AND NOT ('status' = ANY(manual_locks));
