-- Website directory: subcategories, tags, and classification from the link graph.

ALTER TABLE site_categories ADD COLUMN parent text REFERENCES site_categories(slug) ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE sites ADD COLUMN tags text[] NOT NULL DEFAULT '{}';
CREATE INDEX sites_tags_idx ON sites USING gin (tags);

INSERT INTO site_categories (slug, name, sort, parent) VALUES
 ('res-netdisk',  '网盘资源',   11, 'resource'), ('res-bt', 'BT / 磁力', 12, 'resource'), ('res-soft', '软件下载', 13, 'resource'),
 ('res-search',   '资源搜索',   14, 'resource'),
 ('video-online', '在线影视',   21, 'video'), ('video-news', '影评资讯', 22, 'video'), ('video-live', '直播', 23, 'video'),
 ('tech-dev',     '编程开发',   51, 'tech'), ('tech-oss', '开源项目', 52, 'tech'), ('tech-cloud', '云服务与主机', 53, 'tech'),
 ('tech-security','网络安全',   54, 'tech'),
 ('tools-online', '在线工具',   61, 'tools'), ('tools-office', '效率办公', 62, 'tools'),
 ('edu-school',   '院校',       71, 'education'), ('edu-course', '在线课程', 72, 'education'), ('edu-exam', '考试', 73, 'education'),
 ('news-general', '综合资讯',   81, 'news'), ('news-tech', '科技资讯', 82, 'news'),
 ('comm-forum',   '论坛',       86, 'community'), ('comm-qa', '问答', 87, 'community'), ('comm-social', '社交', 88, 'community'),
 ('read-novel',   '网络小说',   36, 'reading'), ('read-ebook', '电子书', 37, 'reading'),
 ('game-news',    '游戏资讯',   41, 'game'), ('game-download', '游戏下载', 42, 'game'),
 ('design-asset', '素材图库',   66, 'design'), ('design-font', '字体', 67, 'design'), ('design-wallpaper', '壁纸', 68, 'design'),
 ('life-food',    '美食',      101, 'life'), ('life-job', '招聘求职', 102, 'life'), ('life-house', '房产家居', 103, 'life'),
 ('life-car',     '汽车',      104, 'life')
ON CONFLICT (slug) DO NOTHING;

-- Move the type-specific rules to subcategories (a subcategory's score also counts for its parent).
UPDATE site_rules SET category='res-netdisk' WHERE category='resource' AND pattern IN ('网盘','百度云','夸克','阿里云盘');
UPDATE site_rules SET category='res-bt'      WHERE category='resource' AND pattern IN ('磁力','bt下载','种子');
UPDATE site_rules SET category='res-soft'    WHERE category='resource' AND pattern IN ('软件下载','绿色软件','破解');
UPDATE site_rules SET category='video-online' WHERE category='video' AND pattern IN ('在线观看','影院');
UPDATE site_rules SET category='video-live'  WHERE category='video' AND pattern='直播';
UPDATE site_rules SET category='tech-oss'    WHERE category='tech' AND pattern IN ('开源','github');
UPDATE site_rules SET category='tech-cloud'  WHERE category='tech' AND pattern IN ('云计算','服务器');
UPDATE site_rules SET category='tech-dev'    WHERE category='tech' AND pattern IN ('编程','程序员','python','java','developer','开发者');
UPDATE site_rules SET category='tools-online' WHERE category='tools' AND pattern IN ('在线工具','工具箱','生成器','计算器','转换');
UPDATE site_rules SET category='tools-office' WHERE category='tools' AND pattern IN ('效率');
UPDATE site_rules SET category='edu-school'  WHERE category='education' AND pattern IN ('大学','学院','学校');
UPDATE site_rules SET category='edu-school'  WHERE category='education' AND kind='source_hint';
UPDATE site_rules SET category='edu-course'  WHERE category='education' AND pattern IN ('课程','网课','教程');
UPDATE site_rules SET category='edu-exam'    WHERE category='education' AND pattern IN ('考试','考研');
UPDATE site_rules SET category='comm-forum'  WHERE category='community' AND pattern IN ('论坛','bbs','forum','贴吧');
UPDATE site_rules SET category='comm-qa'     WHERE category='community' AND pattern='问答';
UPDATE site_rules SET category='read-novel'  WHERE category='reading' AND pattern IN ('小说','txt下载');
UPDATE site_rules SET category='read-ebook'  WHERE category='reading' AND pattern IN ('电子书','ebook');
UPDATE site_rules SET category='game-news'   WHERE category='game' AND pattern IN ('攻略','游民','电竞');
UPDATE site_rules SET category='game-download' WHERE category='game' AND pattern IN ('单机');
UPDATE site_rules SET category='design-asset' WHERE category='design' AND pattern IN ('素材','图片','模板','icon','图标');
UPDATE site_rules SET category='design-font' WHERE category='design' AND pattern='字体';
UPDATE site_rules SET category='design-wallpaper' WHERE category='design' AND pattern='壁纸';
UPDATE site_rules SET category='life-food'   WHERE category='life' AND pattern IN ('美食','菜谱','外卖');
UPDATE site_rules SET category='life-job'    WHERE category='life' AND pattern IN ('招聘','求职');
UPDATE site_rules SET category='life-house'  WHERE category='life' AND pattern IN ('房产','家居');
UPDATE site_rules SET category='life-car'    WHERE category='life' AND pattern='汽车';

INSERT INTO site_rules (category, kind, pattern, weight) VALUES
 ('res-search','keyword','网盘搜索',0.9),('res-search','keyword','资源搜索',0.8),('res-search','keyword','搜索引擎',0.4),('res-search','keyword','云盘搜索',0.9),
 ('res-netdisk','keyword','网盘资源',0.9),('res-netdisk','keyword','云盘资源',0.9),('res-netdisk','keyword','分享资源',0.6),
 ('res-bt','keyword','磁力链接',0.9),('res-bt','keyword','bt种子',0.9),('res-bt','keyword','torrent',0.7),('res-bt','keyword','电驴',0.6),
 ('res-soft','keyword','软件',0.4),('res-soft','keyword','app下载',0.7),('res-soft','keyword','绿色版',0.6),('res-soft','keyword','安卓应用',0.5),
 ('video-online','keyword','免费观看',0.8),('video-online','keyword','高清在线',0.8),('video-online','keyword','追剧',0.6),('video-online','keyword','影视大全',0.6),
 ('video-news','keyword','影评',0.8),('video-news','keyword','豆瓣',0.4),('video-news','keyword','票房',0.7),('video-news','keyword','娱乐新闻',0.7),
 ('video-live','keyword','直播间',0.8),('video-live','keyword','主播',0.6),
 ('tech-dev','keyword','技术博客',0.6),('tech-dev','keyword','前端',0.5),('tech-dev','keyword','后端',0.5),('tech-dev','keyword','golang',0.5),
 ('tech-oss','keyword','open source',0.7),('tech-oss','keyword','gitee',0.7),
 ('tech-cloud','keyword','vps',0.7),('tech-cloud','keyword','云主机',0.8),('tech-cloud','keyword','cdn',0.5),('tech-cloud','keyword','域名',0.5),
 ('tech-security','keyword','安全',0.4),('tech-security','keyword','漏洞',0.8),('tech-security','keyword','渗透',0.8),('tech-security','keyword','security',0.6),
 ('tools-office','keyword','办公',0.6),('tools-office','keyword','pdf',0.4),('tools-office','keyword','思维导图',0.7),('tools-office','keyword','笔记',0.3),
 ('edu-course','keyword','在线学习',0.8),('edu-course','keyword','慕课',0.8),('edu-course','keyword','mooc',0.8),
 ('edu-exam','keyword','题库',0.8),('edu-exam','keyword','真题',0.7),('edu-exam','keyword','公务员',0.6),
 ('news-general','keyword','新闻网',0.7),('news-general','keyword','日报',0.4),('news-general','keyword','门户网站',0.6),
 ('news-tech','keyword','科技',0.6),('news-tech','keyword','互联网资讯',0.8),('news-tech','keyword','数码',0.6),('news-tech','keyword','it资讯',0.8),
 ('comm-social','keyword','社交',0.7),('comm-social','keyword','交友',0.7),('comm-social','keyword','微博',0.6),
 ('read-novel','keyword','网络小说',0.9),('read-novel','keyword','最新章节',0.9),('read-novel','keyword','全文阅读',0.8),('read-novel','keyword','笔趣阁',0.9),
 ('read-ebook','keyword','epub',0.7),('read-ebook','keyword','mobi',0.7),('read-ebook','keyword','pdf下载',0.6),
 ('game-download','keyword','游戏下载',0.9),('game-download','keyword','pc游戏',0.8),('game-download','keyword','破解游戏',0.8),
 ('game-news','keyword','游戏资讯',0.9),('game-news','keyword','游戏攻略',0.9),
 ('design-asset','keyword','矢量',0.6),('design-asset','keyword','免抠',0.8),('design-asset','keyword','psd',0.6),('design-asset','keyword','图库',0.8),
 ('design-font','keyword','字库',0.8),('design-wallpaper','keyword','高清壁纸',0.9)
ON CONFLICT (category, kind, pattern) DO NOTHING;
