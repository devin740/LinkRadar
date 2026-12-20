-- Existing subscriptions keep their original title-based rule until edited.
CREATE OR REPLACE FUNCTION saved_visible(r resources, f jsonb, hide_adult boolean) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT r.status='published' AND (NOT hide_adult OR r.category<>'adult')
 AND (coalesce(f->>'origin','')='' OR r.origin_source=f->>'origin')
 AND (coalesce(f->>'language','')='' OR CASE
   WHEN f->>'indexed_language' IS DISTINCT FROM 'true' THEN resource_lang(r.title,r.tags)=f->>'language'
   WHEN f->>'language'='und' THEN NOT EXISTS(SELECT FROM resource_languages rl WHERE rl.resource_id=r.id AND cardinality(rl.codes)>0)
   ELSE EXISTS(SELECT FROM resource_languages rl WHERE rl.resource_id=r.id AND rl.codes @> ARRAY[f->>'language'])
 END)
 AND (coalesce((f->>'days')::int,0)=0 OR r.content_updated_at > now() - (f->>'days')::int * interval '1 day')
 AND r.search_tsv @@ (f->>'ts')::tsquery
 AND (f->>'cat'='' OR r.category IN (SELECT slug FROM categories WHERE slug=ANY(string_to_array(f->>'cat',',')) OR parent=ANY(string_to_array(f->>'cat',','))))
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(f->'tags') t WHERE NOT (r.tags @> ARRAY[t]))
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(f->'phrases') t WHERE strpos(lower(normalize(r.title,NFKC)),t)=0)
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(f->'exclude') t WHERE strpos(lower(normalize(r.title,NFKC)),t)>0)
 AND EXISTS (SELECT FROM resource_links l WHERE l.resource_id=r.id AND l.status='active'
 AND (f->>'provider'='' OR l.provider=f->>'provider') AND (f->>'check'='' OR l.check_state=f->>'check'))
$$;
