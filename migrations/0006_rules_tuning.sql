-- Rule tuning from online-search results (search-result titles carry fewer type markers than site pages).

-- 漫画 (comics) become a subcategory of 书籍: volume counts ("30册") and "漫画" no longer compete
-- as two top-level categories.
UPDATE categories SET parent='book', sort=43 WHERE slug='comic' AND parent IS NULL;

-- "国漫"/"日漫" must not match inside "中国漫画"/"日漫画".
UPDATE classification_rules SET pattern='re:国漫([^画]|$)' WHERE category='anime' AND kind='keyword' AND pattern='国漫';
UPDATE classification_rules SET pattern='re:日漫([^画]|$)' WHERE category='anime' AND kind='keyword' AND pattern='日漫';

-- the Windows keyword moved from 软件 at its old weight (0.3), below the subcategory threshold
UPDATE classification_rules SET weight=0.5 WHERE category='windows' AND kind='keyword' AND pattern='windows' AND abs(weight - 0.3) < 0.001;

INSERT INTO classification_rules (category, kind, pattern, weight) VALUES
 -- novels shared as text files: "《书名》作者：某某.txt"
 ('novel','keyword','re:作者[:：]',0.6),('novel','keyword','re:\.txt\b',0.7),('novel','keyword','网络小说',0.8),('novel','keyword','言情',0.4),
 ('book','keyword','re:[0-9]+册',0.6),('book','keyword','全套书',0.6),('book','keyword','绘本',0.6),
 ('comic','keyword','漫画合集',0.9),('comic','keyword','连环画',0.8),
 -- video release markers
 ('video','keyword','国语中字',0.5),('video','keyword','中英字幕',0.4),('video','keyword','双语字幕',0.4),('video','keyword','内封',0.4),
 ('video','keyword','remux',0.5),('video','keyword','蓝光原盘',0.7),('video','keyword','720p',0.35),('video','keyword','60fps',0.3),
 ('video','keyword','国英双音轨',0.5),('video','keyword','re:\bhevc\b',0.3),
 -- series (1-2 digit episode counts: short dramas run to 60-150 and keep their own hint)
 ('tv','keyword','re:(^|[^0-9（(])[0-9]{1,2}集',0.45),('tv','keyword','re:[0-9一二三四五六七八九十]季全',0.5),('tv','keyword','re:[\[【]全集[\]】]',0.5),
 -- games
 ('pcgame','keyword','移植版',0.6),('pcgame','keyword','pc版本',0.5),('pcgame','keyword','steam版',0.7),('pcgame','keyword','免steam',0.7),
 ('mobilegame','keyword','手机版游戏',0.7),
 -- software
 ('software','keyword','破解',0.4),('software','keyword','激活码',0.4),('software','keyword','re:\bv?[0-9]+\.[0-9]+(\.[0-9]+)?版',0.3),
 ('windows','keyword','电脑版',0.4),
 -- courses
 ('course','keyword','讲解',0.4),('course','keyword','实战',0.4),('course','keyword','零基础',0.6),('course','keyword','全套课程',0.9)
ON CONFLICT (category, kind, pattern) DO NOTHING;
