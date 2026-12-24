-- Preserve existing links, custom labels and manual category decisions.
UPDATE categories SET name='论文' WHERE slug='paper' AND parent='document' AND name='论文报告';
INSERT INTO categories(slug,name,sort,parent) VALUES ('report','报告',53,'document')
ON CONFLICT(slug) DO NOTHING;
UPDATE resources SET category='report'
 WHERE category='paper' AND NOT ('category'=ANY(manual_locks))
 AND (description LIKE 'World Bank · %' OR title ~ '研究报告|白皮书|行业报告|研报');
