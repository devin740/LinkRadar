# 检索、网站分类与可用性

2026-12-20 · 数据库迁移 0052

## 搜到的是什么

- 本地搜索只查实例已收录的内容。联网搜索并行请求本次获准的来源，页面可先展示本地命中。判断本轮是否联网，应看任务请求、来源状态及本轮证据，结果总数包含本地命中。少数来源超时或限流时保留已有结果。
- 相关性排序先比较完整标题、标题开头、标题包含和正文，再考虑语种证据、已有可用链接、本轮证据与文本权重。相同标题和带有章节后缀的条目错开展示，仍可翻页查看其他版本。按时间排序保持原行为。
- 资源语言筛选按已有文件、出版方、音轨和标题等语种证据执行。未识别的资源可单独查看。语言偏好只调整顺序。短英文词按词边界匹配，避免把 railway 当作 AI。多语别名有数量上限，带引号的短语保持原文。不同目录的查询语言根据目录能力选择。
- Kiwix 使用公开 OPDS 目录查询离线集合。仅在启用外部搜索及该来源，且查询匹配收藏名时请求。采用实际返回的出版语言、内容页和开放获取链接。Metalink 是包含镜像信息的描述文件，文件可读不能证明每个 ZIM 镜像均可下载。该目录不搜索百科文章全文。

## 采集策略

每 16 个调度机会中最多有一次专门探索英语和偏好语言之外的内容。按过去七天实际新增的语种和网页语种选择候选，按语种交替尝试。继续执行主机互斥、冷却、robots 以及任务预算。通过采集运行的 `web_yield.global_reserved_sites` 和 `global_claims` 区分候选网站与实际领到的页面。

爬虫识别部分返回 HTTP 200 的验证和默认服务器页面。新版本分批重算既有网站，保留人工锁定的数据。科研数据、文化艺术和企业品牌新增独立分类。规则不足时只统计不同邻站的独立投票，至少三站且六成同意。保留证据不足的未分类项目。

开启链接检查后，调度器每两分钟尝试提交去重任务。仍受批量、并发、暂停与主机限速约束。手动请求优先，最近半小时联网搜索命中的未检查链接最多占半个批次的专用名额，旧链接仍按到期时间和主机轮换。HTTP 直链最多读取开头 4 KiB，检查分段响应以及伪装的网页和错误正文。访问受限、缺少证据与确定失效分别处理。磁力元数据无法证明有在线做种者。

## 验收与复现

- 在同一批 37,256 个已抓取网站的标题、截断简介、关键词与域名上回放规则，未分类从 25,399 个降至 19,521 个。此回放不使用邻站投票，不能推算线上分类准确率。补充了歧义、人工锁、双向链接和服务器占位页测试。
- 对照查询包括 `Ubuntu 24.04`、`machine learning`、`Treasure Island`、`金银岛`、`夏目漱石` 和 `Война и мир`。记录前十标题、语言证据、有效链接以及首屏时间。相同标题出现次数和词面匹配只用于诊断。
- 使用隔离的 PostgreSQL 并设置 `TEST_DATABASE_URL`，运行 `go test -count=1 ./...`。设置 `LR_SCALE_ROWS=100000` 并执行 `go test -v -count=1 -run 'TestSearchPairs|TestGlobalScale' ./internal/web` 可复核 60 对排序样例与查询耗时。合成数据上的宽泛查询增加了分组开销，需同时观察真实查询耗时。

## 产品参考

[SearXNG](https://github.com/searxng/searxng/blob/master/searx/infopage/en/about.md) 提供了聚合多个搜索来源的示例。[Open Library](https://openlibrary.org/dev/docs/api/search) 区分语种偏好和强制语言条件。[Meilisearch](https://www.meilisearch.com/docs/capabilities/full_text_search/relevancy/ranking_rules) 展示了逐级比较匹配质量的排序方法。采集速度与链接检查参考 [Scrapy AutoThrottle](https://docs.scrapy.org/en/latest/topics/autothrottle.html) 和 [Lychee](https://github.com/lycheeverse/lychee)。离线内容目录参考 [Kiwix 的 OPDS 服务](https://github.com/kiwix/kiwix-tools/blob/main/docs/kiwix-serve.rst)。
