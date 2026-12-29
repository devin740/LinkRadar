-- Old receipts have no trustworthy timestamp. Only date matches recorded from
-- now on, including the initial, non-notifying baseline for new subscriptions.
ALTER TABLE saved_matches ADD COLUMN matched_at timestamptz;
ALTER TABLE saved_matches ALTER COLUMN matched_at SET DEFAULT statement_timestamp();

-- A language correction, visibility change or change of origin can turn a
-- previously ineligible resource into a match without changing its title.
CREATE OR REPLACE TRIGGER saved_change
 AFTER INSERT OR UPDATE OF status,category,tags,title,search_tsv,merged_into,origin_source,content_updated_at
 ON resources FOR EACH ROW EXECUTE FUNCTION dirty_saved();
CREATE TRIGGER saved_language AFTER INSERT OR DELETE OR UPDATE OF codes,resource_id
 ON resource_languages FOR EACH ROW EXECUTE FUNCTION dirty_saved();
CREATE TRIGGER saved_content AFTER INSERT OR DELETE OR UPDATE OF rating,resource_id
 ON resource_content_flags FOR EACH ROW EXECUTE FUNCTION dirty_saved();

-- Baseline, preview, worker and inbox share this predicate. For older subscriptions
-- keep the title-based language rule from 0035 until the owner edits the filters.
CREATE OR REPLACE FUNCTION saved_visible(r resources, f jsonb, hide_adult boolean)
RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT r.status='published' AND r.search_tsv @@ (f->>'ts')::tsquery
 AND (coalesce(f->>'origin','')='' OR r.origin_source=f->>'origin')
 AND (coalesce(f->>'language','')='' OR CASE
   WHEN f->>'indexed_language' IS DISTINCT FROM 'true' THEN resource_lang(r.title,r.tags)=f->>'language'
   WHEN f->>'language'='und' THEN NOT EXISTS(SELECT FROM resource_languages rl WHERE rl.resource_id=r.id AND cardinality(rl.codes)>0)
   ELSE EXISTS(SELECT FROM resource_languages rl WHERE rl.resource_id=r.id AND rl.codes @> ARRAY[f->>'language'])
 END)
 AND (coalesce((f->>'days')::int,0)=0 OR r.content_updated_at > now() - (f->>'days')::int * interval '1 day')
 AND (coalesce(f->>'cat','')='' OR r.category IN (SELECT slug FROM categories WHERE slug=ANY(string_to_array(f->>'cat',',')) OR parent=ANY(string_to_array(f->>'cat',','))))
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(f->'tags') t WHERE NOT (r.tags @> ARRAY[t]))
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(f->'phrases') t WHERE strpos(lower(normalize(r.title,NFKC)),t)=0)
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(f->'exclude') t WHERE strpos(lower(normalize(r.title,NFKC)),t)>0)
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(f->'versions') t WHERE lower(normalize(r.title,NFKC)) !~ ('(^|[^0-9.])v?'||t||'($|[^0-9])'))
 AND (
   (coalesce(f->>'provider','')='' AND coalesce(f->>'check','')=''
    AND NOT EXISTS(SELECT FROM resource_links l WHERE l.resource_id=r.id AND l.status='active'))
   OR EXISTS (SELECT FROM resource_links l WHERE l.resource_id=r.id AND l.status='active'
     AND (coalesce(f->>'provider','')='' OR l.provider=f->>'provider')
     AND CASE WHEN coalesce(f->>'check','')='' THEN l.check_state<>'invalid' ELSE l.check_state=f->>'check' END)
 )
 AND resource_content_visible(r,hide_adult)
$$;

-- Repair only unambiguous category names entered in the former text field.
-- Never reinterpret an existing slug or reset valid subscriptions/receipts.
-- Current hits are a baseline, not a backlog of unread notifications.
WITH names AS (
 SELECT name, min(slug) AS slug FROM categories GROUP BY name HAVING count(*)=1
), repaired AS (
 UPDATE saved_searches s SET criteria=jsonb_set(s.criteria,'{cat}',to_jsonb(n.slug)), revision=s.revision+1
 FROM names n WHERE trim(s.criteria->>'cat')=n.name AND n.name<>''
 AND NOT EXISTS(SELECT FROM categories c WHERE c.slug=s.criteria->>'cat')
 RETURNING s.id,s.revision,s.criteria
)
INSERT INTO saved_matches(subscription,revision,resource_id,unread,notified)
 SELECT s.id,s.revision,r.id,false,false FROM repaired s JOIN resources r
 ON r.search_tsv @@ (s.criteria->>'ts')::tsquery AND r.status='published'
 WHERE saved_visible(r,s.criteria,coalesce((SELECT value->>'hide_adult' FROM settings WHERE key='app'),'true')='true')
 ON CONFLICT DO NOTHING;
