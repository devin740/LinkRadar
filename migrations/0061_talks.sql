INSERT INTO categories(slug,name,sort,parent) VALUES ('talk','演讲',17,'video') ON CONFLICT (slug) DO NOTHING;
