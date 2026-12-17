CREATE OR REPLACE VIEW enabled_search_sources AS
SELECT s.id, s.cooldown_until
FROM sources s
WHERE s.kind='search' AND s.enabled AND
 CASE WHEN s.id='search-origin' THEN EXISTS (
   SELECT FROM sources w WHERE w.id='webcrawl' AND w.enabled
    AND (w.cooldown_until IS NULL OR w.cooldown_until<=now()))
 WHEN s.id IN ('search-publishers','search-swarm') THEN
   EXISTS (SELECT FROM sources o WHERE o.id='search-origin' AND o.enabled AND coalesce(o.cooldown_until<=now(),true))
   AND EXISTS (SELECT FROM sources w WHERE w.id='webcrawl' AND w.enabled AND coalesce(w.cooldown_until<=now(),true)
     AND (s.id<>'search-publishers' OR NOT w.config @> '{"no_builtin_seeds":true}'))
   AND (s.id<>'search-swarm' OR EXISTS (SELECT FROM sources d WHERE d.id='native-dht' AND d.enabled
     AND d.item_budget>0 AND coalesce(d.cooldown_until<=now(),true)))
 ELSE EXISTS (
   SELECT FROM sources n WHERE n.id='netsearch' AND n.config @> '{"external_search":true}')
 END;
