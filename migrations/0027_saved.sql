CREATE TABLE saved_searches (
 id bigserial PRIMARY KEY, owner integer NOT NULL REFERENCES admin_users ON DELETE CASCADE,
 name text NOT NULL, keyword text NOT NULL, criteria jsonb NOT NULL, revision bigint NOT NULL DEFAULT 1,
 paused boolean NOT NULL DEFAULT false
);
CREATE INDEX saved_by_owner ON saved_searches(owner);
CREATE TABLE saved_matches(
 receipt bigserial UNIQUE, subscription bigint REFERENCES saved_searches ON DELETE CASCADE,
 revision bigint NOT NULL, resource_id bigint REFERENCES resources ON DELETE CASCADE,
 unread boolean NOT NULL, notified boolean NOT NULL, PRIMARY KEY(subscription,revision,resource_id)
);
CREATE INDEX saved_resource ON saved_matches(resource_id);
-- A durable dirty set, not a high-water ID. A late writer must insert again
-- if a concurrent consumer has already locked and removed the old row.
CREATE TABLE saved_dirty(resource_id bigint PRIMARY KEY, touched timestamptz DEFAULT now());
CREATE INDEX saved_pending ON saved_dirty(touched);
CREATE FUNCTION dirty_saved() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE rid bigint;
BEGIN
 IF TG_TABLE_NAME='resources' THEN
  rid:=NEW.id;
  IF NEW.merged_into IS NOT NULL THEN
   INSERT INTO saved_matches(subscription,revision,resource_id,unread,notified)
   SELECT subscription,revision,NEW.merged_into,unread,notified FROM saved_matches WHERE resource_id=NEW.id
   ON CONFLICT(subscription,revision,resource_id) DO NOTHING;
  END IF;
 ELSE
  IF TG_OP<>'INSERT' AND (TG_OP='DELETE' OR OLD.resource_id<>NEW.resource_id) THEN
   INSERT INTO saved_dirty(resource_id) VALUES(OLD.resource_id) ON CONFLICT(resource_id) DO UPDATE SET touched=saved_dirty.touched;
  END IF;
  IF TG_OP='DELETE' THEN RETURN NULL;END IF;
  rid:=NEW.resource_id;
 END IF;
 INSERT INTO saved_dirty(resource_id) VALUES(rid) ON CONFLICT(resource_id) DO UPDATE SET touched=saved_dirty.touched;
 RETURN NULL;
END $$;
CREATE TRIGGER saved_change AFTER INSERT OR UPDATE OF status,category,tags,title,search_tsv,merged_into ON resources FOR EACH ROW EXECUTE FUNCTION dirty_saved();
CREATE TRIGGER saved_link AFTER INSERT OR DELETE OR UPDATE OF status,resource_id,provider,check_state ON resource_links FOR EACH ROW EXECUTE FUNCTION dirty_saved();

CREATE FUNCTION saved_visible(r resources, f jsonb, hide_adult boolean) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT r.status='published' AND (NOT hide_adult OR r.category<>'adult')
 AND r.search_tsv @@ (f->>'ts')::tsquery
 AND (f->>'cat'='' OR r.category IN (SELECT slug FROM categories WHERE slug=ANY(string_to_array(f->>'cat',',')) OR parent=ANY(string_to_array(f->>'cat',','))))
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(f->'tags') t WHERE NOT (r.tags @> ARRAY[t]))
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(f->'phrases') t WHERE strpos(lower(normalize(r.title,NFKC)),t)=0)
 AND NOT EXISTS (SELECT FROM jsonb_array_elements_text(f->'exclude') t WHERE strpos(lower(normalize(r.title,NFKC)),t)>0)
 AND EXISTS (SELECT FROM resource_links l WHERE l.resource_id=r.id AND l.status='active'
 AND (f->>'provider'='' OR l.provider=f->>'provider') AND (f->>'check'='' OR l.check_state=f->>'check'))
$$;
