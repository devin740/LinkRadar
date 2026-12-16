-- 资源最早入库的渠道和当前保留的来源页语言，每个资源只计一次。
SELECT CASE
         WHEN origin_source LIKE 'web:%' THEN 'web'
         WHEN origin_source LIKE 'search-%' THEN 'search'
         WHEN origin_source IN ('native-dht','dht') THEN 'dht'
         ELSE 'other'
       END AS channel,
       COALESCE(NULLIF(meta->>'page_language', ''), 'und') AS page_lang,
       COUNT(*) AS resources_count
FROM resources
WHERE status='published' AND NOT is_test_data
GROUP BY 1, 2 ORDER BY 1, 3 DESC;

-- 当前仍保留的已结束在线任务。用失败原因区分真正零结果与服务异常。
SELECT status, reason_code, COUNT(*) AS tasks,
       SUM(CASE WHEN found=0 THEN 1 ELSE 0 END) AS zero_found
FROM search_tasks
WHERE scope='online' AND principal IS NOT NULL AND finished_at IS NOT NULL
GROUP BY 1, 2 ORDER BY 3 DESC;

-- 当前可关联的在线证据按引擎和链接平台分组，含同一链接的跨引擎贡献。
SELECT e.engine, l.provider, COUNT(DISTINCT e.task_id) AS tasks_with_hits,
       COUNT(DISTINCT l.id) AS distinct_links
FROM search_evidence e
JOIN search_tasks t ON t.id=e.task_id AND e.version<=t.result_version
JOIN resource_links l ON l.id=e.link_id
JOIN resources r ON r.id=l.resource_id
WHERE t.scope='online' AND t.finished_at IS NOT NULL AND t.principal IS NOT NULL
  AND l.status='active' AND r.status='published' AND NOT r.is_test_data
GROUP BY 1, 2 ORDER BY 3 DESC, 4 DESC;
