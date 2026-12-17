BEGIN READ ONLY;
SET LOCAL statement_timeout='65s';
SET LOCAL max_parallel_workers_per_gather=0;
select max(version) from schema_migrations;
select id,enabled,interval_seconds,page_budget,item_budget,timeout_seconds from sources where id in ('webcrawl','native-dht','netsearch','search-origin');
select 'ref',d.source_id,count(*),count(*)filter(where d.search_tsv<>''::tsvector and not d.adult and s.enabled) from metadata_documents d join sources s on s.id=d.source_id group by 2 order by 2;
select 'workers',source_id,count(*),sum((stats->>'requests')::int),sum((stats->>'created')::int),sum((stats->>'new_links')::int),sum((stats->>'candidates')::int) from crawl_runs where source_id in ('native-dht','webcrawl') and started_at>now()-interval '24 hours' group by source_id;
WITH agg AS (
select l.resource_id,bool_or(o.source_id='native-dht') dht,bool_or(o.source_id LIKE 'web:%' OR o.source_id='webcrawl') web
from link_occurrences o join resource_links l on l.id=o.link_id where (o.source_id='native-dht' OR o.source_id LIKE 'web:%' OR o.source_id='webcrawl') and l.status='active' and l.check_state<>'invalid' group by 1)
select 'searchable',dht,web,count(*),count(*)filter(where first_seen_at>=now()-interval '24 hours'),count(*)filter(where meta->>'upstream'='native-dht' AND meta?'metadata_fetched_at')
from agg join resources r on r.id=agg.resource_id where r.status='published' and r.category<>'adult' and r.search_tsv<>''::tsvector group by dht,web;
commit;
