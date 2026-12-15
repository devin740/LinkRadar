-- More subcategories (classified by internal/classify/features.go).
INSERT INTO categories (slug, name, sort, parent) VALUES
 ('ppt',         '演示文稿',     51, 'document'),
 ('paper',       '论文报告',     52, 'document'),
 ('office-doc',  '办公文档',     53, 'document'),
 ('literature',  '文学社科',     43, 'book'),
 ('techbook',    '技术专业书',   44, 'book'),
 ('ost',         '影视原声',     62, 'music'),
 ('instrumental','纯音乐',       63, 'music'),
 ('kids-song',   '儿歌童谣',     64, 'music'),
 ('game-tools',  '修改器与 MOD', 74, 'game')
ON CONFLICT (slug) DO NOTHING;
