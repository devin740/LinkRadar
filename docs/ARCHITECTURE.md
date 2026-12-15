# 架构说明（ARCHITECTURE）

## 1. 组件与职责

```
                 ┌──────────────── internal network ────────────────┐
 浏览器 ──7373──▶│ web (linkradar web)        Go net/http + html/template   │
                 │   资源库检索 / 网址导航 / 联网搜索任务 / 管理后台 / 导入 API │
                 │                                                   │
                 │ worker (linkradar worker)  调度器 + 4 个通道的任务执行器       │──▶ 公网网站（SSRF 受控抓取，可选 LR_FETCH_PROXY）
                 │   discover（站点 / RSS / sitemap / 全网爬虫 / 关键词采集）│
                 │   ingest_staged / online_search / check_links /   │
                 │   classify_model / reclassify / retention         │
                 │                                                   │
                 │ migrate (linkradar migrate) 一次性：迁移 + 内置来源 + 管理员 │
                 │                                                   │
                 │ postgres 16  ── linkradar 库（唯一迁移者 linkradar migrate） │
                 └───────────────────────────────────────────────────┘
```

* **一个 Go 二进制、三个角色**：`web`、`worker`、`migrate`，同一镜像，只对外暴露 web 端口。另有诊断命令 `linkradar search <关键词>`（各搜索引擎的实时结果）与 `linkradar check-link <链接>`。
* **PostgreSQL 是唯一的持久化与队列**：资源库、网址库、爬取队列、任务队列、游标、限速、计数器、会话都在同一个库，同一个迁移管理者（`migrations/*.sql`，由 `linkradar migrate` 在 advisory lock 下按序执行并校验 checksum）。web / worker 启动时只等待迁移完成，从不自行迁移。
* **采集能力全部内置**：站点适配器（`internal/sources`）、全网爬虫（`internal/crawler`）、网盘聚合搜索（`internal/netsearch`）、链接有效性检查（`internal/linkcheck`）。所有出站请求经过 `internal/fetch`（SSRF 校验、按主机限速、`Retry-After` 封禁、人机验证页识别）。

## 2. 为什么这样选（与任务书推荐方案的差异）

| 推荐 | 实际 | 理由 |
| --- | --- | --- |
| 沿用 xiageba2 的 Nuxt/Vue/TS | Go 服务端渲染（html/template） | xiageba2 根目录无 LICENSE 文件（仅 README 写 MIT），按任务书不复制授权不明的代码；其单 URL 资源模型与本项目的“规范化身份 + 多来源记录”差异大。服务端渲染天然满足“打开即看到资源库、外部来源不可用时浏览不受影响”，也省去单独的 Node 运行时与构建链。html/template 的上下文感知转义用于防 XSS。 |
| Asynq + Redis | PostgreSQL 任务表（租约 + `FOR UPDATE SKIP LOCKED`） | 发现结果、游标推进、任务入队在**同一个数据库事务**里完成，不存在“数据库提交了但队列没写进去”的双写问题，因此不需要 outbox/补偿；少一个有状态组件（Redis 持久化配置也随之消失）。吞吐需求（每分钟数十个任务）远低于 PostgreSQL 队列的上限。 |
| Colly | `net/http` + goquery（Colly 也基于 goquery） | 抓取端需要逐次拨号的 SSRF 校验、跨进程的按主机限速（`host_throttle` 表）、`Retry-After` 封禁、响应体上限与错误分类，直接实现比在 Colly 回调里改造更可控。 |
| Jackett/Prowlarr | 未部署 | 可选；RSS 适配器可直接消费 Torznab RSS。 |

## 3. 数据模型（`migrations/0001_init.sql`）

| 概念 | 表 | 要点 |
| --- | --- | --- |
| Resource | `resources` | 标题/简介/分类/标签/元数据(`meta` jsonb)/状态；`manual_locks` 记录人工锁定字段；`origin_source+origin_key` 唯一（同一来源页面只建一个资源）；`source_published_at`（来源声称的发布时间）与 `first_seen_at`（本系统首次发现）分开保存；`is_test_data` 标记演示数据；`search_tsv` 为中英文混合检索向量。 |
| ResourceLink | `resource_links` | **`UNIQUE(provider, identity)`**：网盘按“平台 + 已验证分享 ID”，磁力按 `btih:<40hex>`（v2-only 为 `btmh:`）；`raw_uri` 保留首次原始 URI；`share_code`+`code_source`（manual/consensus/single）；检查状态与下次检查时间；磁力的 `torrent_state`（元数据获取时间、观测到的 peer 时间）独立于 HTTP 检查。 |
| 提取码 | `link_codes` | 每个出现过的提取码及其来源列表、次数，冲突全部保留；人工提取码不被覆盖。 |
| LinkOccurrence | `link_occurrences` | `UNIQUE(link_id, source_id, page_url)`：同一链接在不同页面/来源各有记录，含原始标题、原始 URI、提取依据、来源分类、来源发布时间、首次/最近发现、次数。 |
| Source | `sources` / `source_cursors` / `source_items` | 能力、入口、启停、间隔、请求间隔、并发、页/条预算、超时、重试、冷却、状态、最近成功/错误、产出；游标按 (来源, 通道) 存放并带租约；`source_items` 记录详情页抓取状态（失败的下次重抓）。 |
| CrawlRun/Task | `crawl_runs` / `jobs` / `staged_items` | 运行状态 completed/partial/no_updates/timeout/failed + 零产出原因；任务 queued/running/succeeded/partial/failed/dead；暂存区 pending/done/failed。 |
| Classification | `classifications` / `classification_rules` / `classify_cache` | 每次分类的结果、依据(evidence)、规则/模型版本、输入哈希、置信度、是否被应用；模型结果按 (输入哈希, 版本) 缓存。 |
| CheckRecord | `check_records` | 检查结果、原因、检查器与版本、是否被应用（检查器异常保护）。 |
| IntegrationState | `integration_state` | 周期任务的下次执行时间、模型每日预算计数。 |
| 抑制 | `suppressions` | 隐藏/删除资源时写入其链接身份；之后任何来源再次发现都只会生成隐藏状态的资源。 |

## 4. 采集与入库流水线

```
scheduler(10s, advisory-lock leader) ──▶ jobs(discover, dedupe_key=discover:<src>:<lane>)
                                              │ claim (SKIP LOCKED, 2 分钟租约 + 心跳)
                                              ▼
 acquire cursor lease (holder=<worker>#<job>) → adapter.Discover(有界预算)
   ├─ 站点/RSS/sitemap：同一事务写入 staged_items + source_items + 推进游标 + 入队 ingest_staged
   └─ 全网爬虫 / 关键词采集 / 联网搜索：逐页（逐引擎）直接 Ingest
                                              ▼
 ingest_staged → Pipeline.Ingest（每条一个事务，逐项结果）：
   解析/规范化 → advisory xact lock（来源页 + 每个链接身份，排序防死锁）→
   定位资源（同页 → 已有链接所属资源，样板链接除外）→ 新建或更新（人工锁定字段不动、
   隐藏/删除/合并状态不变、抑制链接→隐藏）→ upsert 链接/出现记录/提取码 →
   规则分类（同输入同版本跳过）→ 重建检索向量
```

**至少一次语义**：任何步骤失败都会重试；重复执行只会刷新 `last_seen`，依靠唯一约束 + advisory lock 保证不产生重复链接（`TestConcurrentWritersNoDuplicates`：40 个并发写入同一链接 → 1 条链接、1 个资源、16 条出现记录）。

**租约与恢复**：任务租约 2 分钟、每 40 秒续约；Worker 崩溃后由调度器回收（`lease_reaped` 事件）并由其他 Worker 继续。游标租约绑定到持有它的任务，持有任务失去租约时立即可被接管。实测：`kill -9` worker 后，运行中的 3 个任务在租约到期后被新进程接管（attempts 1→2）。

**降级与限速**：单个来源失败只影响该来源（指数冷却，403/验证页/登录/限流直接冷却，最多 24 小时）；`host_throttle` 表实现跨进程的同站请求间隔与 `Retry-After` 封禁；四个独立通道（background / interactive / check / maintenance）各有 worker 数，用户在线搜索不会占满后台采集，链接检查也有独立通道和每批预算。

**零产出诊断**：没有产出的运行一定带原因：`no_updates`、`structure_changed`（列表页可访问但解析不到条目，自动保存原始样本）、`login_required`、`access_restricted`（403/验证页）、`rate_limited`、`network_error`、`parse_error`、`no_links_in_details`。

**样板链接保护**：同一次运行中出现在 ≥4 个页面的同一链接视为站点推广链接被丢弃；同一来源 ≥5 个页面出现过的链接不再用于“把新页面归到已有资源”。

## 5. 全网爬虫

`internal/crawler`：种子网址 → 爬取队列 `crawl_frontier`（优先级 + 下次时间，`FOR UPDATE SKIP LOCKED` 领取）→ 按 robots.txt（RFC 9309，缓存一天；读不到时暂不抓）与主机间隔抓取 → 解析页面：
* 首页：标题/简介/关键词/语言写入网址库 `sites`，按 `site_rules` 规则分类（与资源分类同一规则引擎），记录状态与 HTTP 码。
* 任意页面：网盘/磁力/ed2k 链接经同一入库流程进入资源库（来源 `web:<主域名>`）；同一链接在一次运行中出现在同站 3 个以上页面视为样板链接丢弃；链接很多的列表页按每个链接的文字拆成多个资源。
* 链接：同站页面在预算内入队；新网站只入队首页并建立 `site_links` 引用关系（被引用次数提高首页优先级）。
* 预算分三档：普通网站只抽样首页附近几页；标题像资源站的网站更深；发现过资源链接的网站最深、首页与列表页定期回访。网站按公共后缀表归并到主域名。

迁移 `0021_discovery.sql` 增加首页、普通页、繁忙主机索引和 GitHub 仓库待核验表。每 8 次领取为新首页预留 2 次，为长期等待的低优先级页面预留 1 次，空位按优先级补齐。列表条目的键来自链接身份，行号仅在解析当前页面时帮助识别镜像。详情见 [调度、增量和验证](DISCOVERY.md)。

## 6. 网盘与磁力聚合搜索

`internal/netsearch`：每个搜索引擎对应一个外部搜索网站（JSON 接口、HTML 列表或“列表 + 详情页”三种形态），都只经 `internal/fetch` 访问。一次搜索在全部启用的引擎上并行执行，每个引擎有独立超时，哪个先返回就先把结果（标题与关键词不匹配的丢弃）送入入库流程并关联到搜索任务，因此页面上结果逐步出现。每个引擎是一个 `kind=search` 的来源：每次调用记一条运行记录，连续失败进入冷却（翻倍，最长一天），可在后台单独停用。任务存放在数据库并由 worker 执行，关闭浏览器不会中断；同关键词有结果时 30 分钟内复用，无结果时 3 分钟后可重试。关键词采集来源 `netsearch` 用同一机制定期搜索热门词、新作品名与主题词。

分享链接、磁力与有效哈希优先走本地 `(provider, identity)` 索引查找。用户在搜索框粘贴的链接不会提交给关键词引擎或加入热搜。普通查询可匹配有限长度的文件清单，默认先排标题精确匹配，再排标题包含与全文相关度。

## 7. 分类

规则引擎（`internal/classify`）：关键词（标题全权重、简介半权重、可用正则）、来源分类标签、文件扩展名（按大小占比）、上游元数据给出的内容类型，以及资源库中从站点采集到的同名作品的分类。得分 ≥0.6 且领先第二名 ≥0.2 才归类，否则保持未分类并记录最佳猜测。分类为两级（`categories.parent`）：子类的最高分同时计入其大类参与上述比较；大类确定后，子类得分 ≥0.4 且领先同级 ≥0.15 才归入子类，否则留在大类。浏览大类时包含其全部子类。规则集或分类树变化后，worker 启动时自动排队全量重分类（人工锁定的分类不变）。视频容器扩展名单独最多 0.3（mp4 不会单独判成影视），zip 无分值。规则存数据库、可在后台编辑；规则集哈希即版本号，改规则后可一键重分类，人工锁定的分类不变。可选的模型辅助只处理规则未分类的条目，有每日预算、缓存、超时与失败回退，输出经 JSON schema 约束后再校验。

## 8. 搜索

PostgreSQL 内置全文检索 + 自实现的中英文混合分词（`internal/textsearch`）：中文按单字 + 二元组建索引、查询用二元组 AND，英文按词（末词前缀匹配），全角/半角与大小写归一。用 `array_to_tsvector` 与带引号的 tsquery 字面量，结果与数据库 locale 无关；GIN 索引。本地搜索只查数据库（5 秒超时），从不等待外部来源。

## 9. 安全边界

* 抓取：仅 http/https；每次拨号解析并校验 IP（回环、私网、链路本地含 169.254.169.254、CGNAT、组播等全部拒绝），直接拨号已校验的 IP 防 DNS rebinding；重定向最多 5 次且不得离开来源域名；响应体上限（默认 8 MiB）；超时；配置代理时先解析目标地址再校验。
* 磁力只作为 URI 解析与展示，模板中只有通过解析的 magnet 才输出为链接。
* 页面内容一律按纯文本存储与渲染；CSP `script-src 'self'`，`Referrer-Policy: no-referrer`。
* 后台：bcrypt 口令、会话令牌只存哈希、HttpOnly/SameSite=Lax（HTTPS 下 Secure）、所有写操作同源校验 + CSRF 令牌、登录限流；SQL 全部参数化。
* 内部导入 API 需 Bearer 令牌；密钥只在服务端环境变量中，不进入页面或日志。
