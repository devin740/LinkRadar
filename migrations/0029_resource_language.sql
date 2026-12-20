-- Infer the language of the listing, not the audio track or a guarantee about a file.
-- Keep this identical for listings, facets and saved matches on every platform.
CREATE FUNCTION resource_lang(title text, tags text[]) RETURNS text LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
 SELECT CASE
   WHEN tags && ARRAY['日本語','日文'] OR title ~ '[ぁ-ヿ]' THEN 'ja'
   WHEN tags && ARRAY['한국어','韩文'] OR title ~ '[가-힣]' THEN 'ko'
   WHEN tags && ARRAY['中文','简体','繁体'] OR title ~ '[一-鿿㐀-䶿]' THEN 'zh'
   WHEN title ~ '[А-яЁё]' THEN 'ru'
   WHEN title ~ '[ก-๛]' THEN 'th'
   WHEN title ~ '[ء-ي]' THEN 'ar'
   WHEN title ~ '[ऀ-ॿ]' THEN 'hi'
   WHEN title ~ '[ăơưđĂƠƯĐạ-ỹ]' THEN 'vi'
   WHEN title ~ '[ñÑ¿¡]' OR lower(title) ~ '\m(español|spanish|película|temporada|los|las)\M' THEN 'es'
   WHEN title ~ '[ãõÃÕ]' OR lower(title) ~ '\m(português|portuguese|filmes|para os)\M' THEN 'pt'
   WHEN title ~ '[ß]' OR lower(title) ~ '\m(deutsch|german|der|das|und|für)\M' THEN 'de'
   WHEN title ~ '[œŒçÇ]' OR lower(title) ~ '\m(français|french|avec|les|des|pour)\M' THEN 'fr'
   WHEN title ~ '[A-Za-z]{3}' THEN 'en'
   ELSE 'unknown' END
$$;

CREATE OR REPLACE FUNCTION saved_visible(r resources, f jsonb, hide_adult boolean) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT r.status='published' AND (NOT hide_adult OR r.category<>'adult')
 AND (coalesce(f->>'origin','')='' OR r.origin_source=f->>'origin')
 AND (coalesce(f->>'language','')='' OR resource_lang(r.title,r.tags)=f->>'language')
 AND (coalesce((f->>'days')::int,0)=0 OR r.content_updated_at > now() - (f->>'days')::int * interval '1 day')
 AND r.search_tsv @@ (f->>'ts')::tsquery
 AND (f->>'cat'='' OR r.category IN (SELECT slug FROM categories WHERE slug=ANY(string_to_array(f->>'cat',',')) OR parent=ANY(string_to_array(f->>'cat',','))))
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(f->'tags') t WHERE NOT (r.tags @> ARRAY[t]))
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(f->'phrases') t WHERE strpos(lower(normalize(r.title,NFKC)),t)=0)
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(f->'exclude') t WHERE strpos(lower(normalize(r.title,NFKC)),t)>0)
 AND EXISTS (SELECT FROM resource_links l WHERE l.resource_id=r.id AND l.status='active'
 AND (f->>'provider'='' OR l.provider=f->>'provider') AND (f->>'check'='' OR l.check_state=f->>'check'))
$$;
