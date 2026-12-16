-- Daily local counters only. No keywords, URLs, task or user identifiers.
CREATE TABLE discovery_daily (
 day date NOT NULL DEFAULT (now() AT TIME ZONE 'UTC')::date,
 phase text NOT NULL CHECK (phase IN ('online','collect','check')),
 source text NOT NULL, lang text NOT NULL, category text NOT NULL, sample boolean NOT NULL DEFAULT false,
 runs bigint NOT NULL DEFAULT 0, requests bigint NOT NULL DEFAULT 0, pages bigint NOT NULL DEFAULT 0,
 raw_candidates bigint NOT NULL DEFAULT 0, parsed bigint NOT NULL DEFAULT 0,
 added bigint NOT NULL DEFAULT 0, visible bigint NOT NULL DEFAULT 0,
 available bigint NOT NULL DEFAULT 0, restricted bigint NOT NULL DEFAULT 0,
 timeouts bigint NOT NULL DEFAULT 0, unknown bigint NOT NULL DEFAULT 0, invalid bigint NOT NULL DEFAULT 0,
 elapsed_ms bigint NOT NULL DEFAULT 0,
 PRIMARY KEY(day,phase,source,lang,category,sample)
);
-- Preserve the existing transaction boundary for link decisions.
CREATE FUNCTION discovery_check_count() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO discovery_daily(phase,source,lang,category,sample,runs,available,restricted,timeouts,unknown,invalid)
 SELECT 'check',l.provider,'und',r.category,r.is_test_data,1,
 (NEW.applied AND NEW.state='valid')::int,
 (NEW.applied AND NEW.state IN ('restricted','needs_code','needs_login','blocked','access_restricted'))::int,
 (NEW.applied AND NEW.state='timeout')::int,
 (NOT NEW.applied OR NEW.state NOT IN ('valid','invalid','restricted','needs_code','needs_login','blocked','access_restricted','timeout'))::int,
 (NEW.applied AND NEW.state='invalid')::int
 FROM resource_links l JOIN resources r ON r.id=l.resource_id WHERE l.id=NEW.link_id
 ON CONFLICT(day,phase,source,lang,category,sample) DO UPDATE SET
 runs=discovery_daily.runs+1,available=discovery_daily.available+excluded.available,
 restricted=discovery_daily.restricted+excluded.restricted,timeouts=discovery_daily.timeouts+excluded.timeouts,
 unknown=discovery_daily.unknown+excluded.unknown,invalid=discovery_daily.invalid+excluded.invalid;
 RETURN NULL;
END $$;
CREATE TRIGGER count_checks AFTER INSERT ON check_records FOR EACH ROW EXECUTE FUNCTION discovery_check_count();
