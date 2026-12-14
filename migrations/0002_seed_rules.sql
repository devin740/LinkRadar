-- Default rule set for the built-in classifier (editable in 管理后台 → 分类与规则).
-- keyword: case-insensitive substring of title (full weight) or description (half weight); prefix "re:" for a regexp.
-- extension: weight scaled by the share of total size (or file count) of files with that extension.
-- source_hint: exact match of the category label a source page gave.
-- upstream_type: content type reported by an upstream metadata source.
-- A category is assigned only when its score >= 0.6 and leads the runner-up by >= 0.2;
-- otherwise the resource stays 未分类. Video container extensions alone (0.3) never suffice.
INSERT INTO classification_rules (category, kind, pattern, weight) VALUES
 ('video','keyword','电影',0.7),('video','keyword','电视剧',0.8),('video','keyword','剧集',0.6),
 ('video','keyword','美剧',0.8),('video','keyword','韩剧',0.8),('video','keyword','日剧',0.8),
 ('video','keyword','国产剧',0.8),('video','keyword','短剧',0.8),('video','keyword','纪录片',0.8),
 ('video','keyword','综艺',0.7),('video','keyword','番剧',0.7),('video','keyword','动画',0.5),
 ('video','keyword','re:第[0-9一二三四五六七八九十]+季',0.6),('video','keyword','re:全[0-9]+集',0.6),
 ('video','keyword','re:[（(][0-9]+集[)）]',0.6),('video','keyword','re:\bs[0-9]{1,2}e[0-9]{1,3}\b',0.6),
 ('video','keyword','1080p',0.35),('video','keyword','2160p',0.35),('video','keyword','4k',0.25),
 ('video','keyword','bluray',0.4),('video','keyword','web-dl',0.4),('video','keyword','蓝光',0.4),
 ('video','keyword','hdr',0.2),('video','keyword','x264',0.3),('video','keyword','x265',0.3),
 ('video','extension','mp4',0.3),('video','extension','mkv',0.3),('video','extension','avi',0.3),
 ('video','extension','ts',0.2),('video','extension','rmvb',0.3),('video','extension','m2ts',0.3),
 ('video','upstream_type','movie',0.9),('video','upstream_type','tv_show',0.9),

 ('software','keyword','软件',0.7),('software','keyword','破解版',0.6),('software','keyword','绿色版',0.7),
 ('software','keyword','便携版',0.7),('software','keyword','安装包',0.6),('software','keyword','专业版',0.4),
 ('software','keyword','激活',0.3),('software','keyword','插件',0.4),('software','keyword','工具',0.3),
 ('software','keyword','windows',0.3),('software','keyword','macos',0.4),('software','keyword','re:\bv[0-9]+(\.[0-9]+)+\b',0.3),
 ('software','keyword','apk',0.5),('software','keyword','开源',0.3),
 ('software','extension','exe',0.6),('software','extension','msi',0.7),('software','extension','dmg',0.7),
 ('software','extension','apk',0.7),('software','extension','pkg',0.4),
 ('software','upstream_type','software',0.9),

 ('course','keyword','课程',0.8),('course','keyword','教程',0.7),('course','keyword','网课',0.8),
 ('course','keyword','训练营',0.7),('course','keyword','公开课',0.7),('course','keyword','讲座',0.5),
 ('course','keyword','考研',0.6),('course','keyword','入门到精通',0.7),('course','keyword','视频课',0.8),
 ('course','keyword','系列课',0.7),('course','keyword','学习',0.2),

 ('book','keyword','电子书',0.8),('book','keyword','小说',0.6),('book','keyword','书籍',0.7),
 ('book','keyword','epub',0.6),('book','keyword','mobi',0.6),('book','keyword','azw3',0.7),
 ('book','keyword','有声书',0.6),('book','keyword','出版社',0.4),
 ('book','extension','epub',0.8),('book','extension','mobi',0.8),('book','extension','azw3',0.8),
 ('book','extension','pdf',0.25),
 ('book','upstream_type','ebook',0.9),('book','upstream_type','audiobook',0.7),

 ('document','keyword','文档',0.6),('document','keyword','资料',0.4),('document','keyword','模板',0.6),
 ('document','keyword','试卷',0.7),('document','keyword','真题',0.7),('document','keyword','讲义',0.6),
 ('document','keyword','ppt',0.5),('document','keyword','word',0.3),('document','keyword','excel',0.4),
 ('document','extension','pdf',0.3),('document','extension','doc',0.6),('document','extension','docx',0.6),
 ('document','extension','ppt',0.6),('document','extension','pptx',0.6),('document','extension','xls',0.5),
 ('document','extension','xlsx',0.5),

 ('music','keyword','音乐',0.7),('music','keyword','专辑',0.7),('music','keyword','无损',0.6),
 ('music','keyword','flac',0.6),('music','keyword','歌曲',0.6),('music','keyword','单曲',0.6),
 ('music','keyword','discography',0.7),('music','keyword','ost',0.3),
 ('music','extension','mp3',0.6),('music','extension','flac',0.7),('music','extension','ape',0.7),
 ('music','extension','wav',0.5),('music','extension','m4a',0.5),
 ('music','upstream_type','music',0.9),

 ('game','keyword','游戏',0.7),('game','keyword','单机',0.6),('game','keyword','steam',0.5),
 ('game','keyword','switch',0.5),('game','keyword','模拟器',0.4),('game','keyword','手游',0.7),
 ('game','keyword','dlc',0.5),('game','keyword','nsp',0.6),('game','keyword','xci',0.6),
 ('game','keyword','fitgirl',0.8),('game','keyword','gog',0.3),
 ('game','extension','nsp',0.8),('game','extension','xci',0.8),
 ('game','upstream_type','game',0.9),

 ('comic','keyword','漫画',0.8),('comic','keyword','manga',0.7),('comic','keyword','comic',0.6),
 ('comic','extension','cbz',0.8),('comic','extension','cbr',0.8),
 ('comic','upstream_type','comic',0.9),

 ('dataset','keyword','数据集',0.9),('dataset','keyword','dataset',0.8),('dataset','keyword','语料',0.7),
 ('dataset','extension','parquet',0.7),('dataset','extension','csv',0.3),

 ('other','upstream_type','xxx',0.9),

 ('video','source_hint','影视',0.9),('video','source_hint','电影',0.9),('video','source_hint','电视剧',0.9),
 ('video','source_hint','短剧',0.9),('video','source_hint','综艺',0.9),('video','source_hint','动漫',0.8),
 ('video','source_hint','纪录片',0.9),('software','source_hint','软件',0.9),('course','source_hint','课程',0.9),
 ('book','source_hint','书籍',0.9),('game','source_hint','游戏',0.9),('music','source_hint','音乐',0.9);
