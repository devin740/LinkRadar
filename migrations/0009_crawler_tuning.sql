-- Crawler tuning after the first live runs.
UPDATE sources SET max_concurrency=32 WHERE id='webcrawl' AND max_concurrency=16;

INSERT INTO site_rules (category, kind, pattern, weight) VALUES
 ('resource','keyword','资源导航',0.7),('resource','keyword','白嫖',0.6),('resource','keyword','宝藏',0.4),('resource','keyword','资源站',0.8),
 ('resource','keyword','分享站',0.6),('resource','keyword','网盘搜索',0.9),('resource','keyword','网盘资源',0.9),('resource','keyword','资源搜索',0.8),
 ('resource','keyword','储物间',0.4),('resource','keyword','黑科技',0.4),('resource','keyword','神器',0.3),('resource','keyword','4k',0.3),
 ('video','keyword','高清',0.3),('video','keyword','蓝光',0.5),('video','keyword','追剧',0.7),('video','keyword','影视资源',0.8),
 ('tools','keyword','导航站',0.2),('tech','keyword','小站',0.1),('blog','keyword','的小站',0.6),('blog','keyword','的博客',0.8),
 ('blog','keyword','个人主页',0.6),('reading','keyword','文字',0.2),('news','keyword','新闻网',0.8),('news','keyword','在线',0.05),
 ('life','keyword','团建',0.6),('life','keyword','活动策划',0.6),('shopping','keyword','官网',0.1)
ON CONFLICT (category, kind, pattern) DO NOTHING;
