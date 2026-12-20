-- Exact upstream categories. Translation labels describe the release,
-- not the languages in the file. Do not infer any language from these.
INSERT INTO classification_rules (category,kind,pattern,weight) VALUES
    ('paper','source_hint','Paper',1.65), ('paper','source_hint','论文',1.4),
    ('video','source_hint','Live Action - Raw',1.2),
    ('video','source_hint','Live Action - English-translated',1.2),
    ('anime','source_hint','Anime - Raw',1.3),
    ('anime','source_hint','Anime - English-translated',1.3),
    ('book','source_hint','Literature - Raw',1.35),
    ('book','source_hint','Literature - English-translated',1.35),
    ('lossless','source_hint','Audio - Lossless',1.35),
    ('music','source_hint','Audio - Lossy',1.2)
ON CONFLICT (category,kind,pattern) DO NOTHING;
