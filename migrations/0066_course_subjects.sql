INSERT INTO categories(slug,name,sort,parent) VALUES
 ('course-university','高等教育',37,'course'),
 ('course-business','经管理财',38,'course'),
 ('course-math','数学',39,'course'),
 ('course-science','自然科学',40,'course'),
 ('course-engineering','工程技术',41,'course'),
 ('course-humanities','人文社科',42,'course'),
 ('course-health','医学健康',43,'course'),
 ('course-design','设计',44,'course'),
 ('course-self','自主学习',45,'course')
ON CONFLICT(slug) DO NOTHING;
