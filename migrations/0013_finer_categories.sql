-- Finer categories used by the structural classifier features (internal/classify/features.go).
INSERT INTO categories (slug, name, sort) VALUES ('material', '素材', 85) ON CONFLICT (slug) DO NOTHING;
INSERT INTO categories (slug, name, sort, parent) VALUES
 ('sourcecode', '源码与主题', 25, 'software'),
 ('k12',        '中小学教辅', 34, 'course'),
 ('skill',      '职业技能',   35, 'course'),
 ('wallpaper',  '壁纸头像',   86, 'material'),
 ('template',   '模板预设',   87, 'material'),
 ('font',       '字体',       88, 'material')
ON CONFLICT (slug) DO NOTHING;
