# 自建元数据索引与实时搜索

2026-12-17 · 迁移 0039 · 双机测试版本 `metadata-20261217-205904`

普通搜索同时启动聚合任务并查询本实例的持久索引。首屏先展示能立即查到的资源及参考资料。网络任务有独立的筛选、版本和可见结果数。两组资源可能重叠，不能相加。预览不会把此前已收录的内容算成本轮新增。

## 种子目录

用同一批导出的 JSON、HTML 重建目录。脚本只读取 HTML 内嵌的 JSON 数据，并核对两个导出内容一致。无需加载网页或执行脚本。生成文件只保留目录编号、模式、主机名、仓库编号。

```sh
python3 scripts/source-catalog.py "$HOME/Downloads/LinkRadar-Sources.json" "$HOME/Downloads/LinkRadar-Directory.html"
go test ./internal/metadata ./internal/crawler
```

共 3,572 条目录记录，包含 28 个全量入口、41 个限定批量入口、8 个增量订阅、2,713 个聚合方子集、30 个按需查询、496 个需许可、253 个待核验和 3 个排除或停运条目。目录条数不能当作实际抓取的网站数。

- [采集配置](../../internal/metadata/catalog.go)指定 24 个入口页加入常规爬虫，保留原有调度、站点限制和去重。只按审核过的键与路径拼接网页入口。按需、待核验、许可与停运分组未通过这份清单直接开启抓站。
- 2,726 条目录记录含仓库编号。仅向固定聚合服务查询公开元数据，按 [DataCite 查询](https://support.datacite.org/docs/api-queries)和 [OpenAlex 接口](https://docs.openalex.org/how-to-use-the-api/rate-limits-and-authentication)分别轮换 2,133 和 2,470 个编号。一个机构可有多个编号，不能视为独立站点。每批 10 个编号，先轮完所有组再深入下一页，最多 50 页。两条通道的默认间隔分别为 10 分钟和 2 小时。一次轮转只抽取各组部分记录，不能视为仓库全量覆盖。
- 新增的 11 个元数据来源独立调度，可单独关闭。既有配置不会被重新播种覆盖。下载大小、请求域名和超时有界，拒绝跟随重定向。后台采集继承实例磁盘保护及人工暂停。

| 同步内容 | 入库规则 |
| --- | --- |
| [Academic Torrents](https://dev.academictorrents.com/docs/searching.html) 全库 XML | 校验详情链接和 infohash 后跳过已知哈希，进入资源暂存、分类和审核流程。以来源记录追踪，单独统计，与原生 DHT 区分。 |
| [Project Gutenberg](https://www.gutenberg.org/ebooks/offline_catalogs) 书目、[Homebrew](https://formulae.brew.sh/docs/api/) Formulae 与 Casks | 每日检查完整快照，支持 HTTP 缓存验证。内容变化时只对变化行分词。快照较原库减少超过 20% 时拒绝替换。 |
| PyPI、SoftPortal、Kiwix、TVmaze | 前两项跟踪更新订阅，后两项按页轮转。只保留标题、归属、语言和来源页等元数据。 |
| [Crossref](https://www.crossref.org/documentation/retrieve-metadata/rest-api)、DataCite、OpenAlex | Crossref 在近期索引窗口内滚动读取，另两项按仓库轮转。同一 DOI 链接在查询时合并。 |

[写入代码](../../internal/worker/catalog.go)用 COPY 和临时表比较变更，在同一事务内提交记录、快照清理及进度。`metadata_documents` 按来源和文档键唯一，`search_tsv` 建 GIN 索引。可下载资源继续使用原有资源表。关闭相应目录来源后，其参考资料不再公开展示。管理员关闭自动发布时不公开该目录的参考资料。参考资料不计入资源总数，也不用于推断文件可下载。

## 搜索与维护

- 普通、无额外筛选的首屏启用预览，每组先显示 4 条，展开后最多 24 条。资源可通过“查看全部”进入本实例完整检索。参考资料可独立翻页。预览限定候选数量和 1.5 秒共用查询预算，广泛命中或高负载时可能只返回部分预览。联网轮询只替换下方任务区域。
- [查询代码](../../internal/web/index_hits.go)复用查询变体和中英文分词，资源预览要求标题匹配、已发布且仍有活跃未判失效的链接。参考资料允许在标题或作者等字段中命中。链接、哈希、已经固定版本的任务及高级筛选不触发普通索引预览。
- `GET /api/search/tasks/{task_id}?index=1&ref_page=2` 使用任务所有者原会话。可选 `indexed.resources` 和 `indexed.references` 与 `results` 分开。`ref_page` 从 1 开始，`indexed.more_references` 为真时可继续。默认 API、固定快照和局部轮询保持原语义。普通词可发往实例已获授权的外部服务。元数据后台同步不携带搜索词。
- 网络不通时可以将官方**完整**文件通过标准输入导入，支持 `meta-gutenberg`、`meta-formula`、`meta-cask`。确认文件来源和校验值，导入前备份。快照会移除该来源本次缺失的行，不能用节选或增量文件代替完整快照。导入与定时同步共用租约，成功后重置网络验证标记，不掩盖之前的直连失败。

```sh
docker compose exec -T worker linkradar import-metadata meta-gutenberg < pg_catalog.csv
docker compose exec -T worker linkradar import-metadata meta-formula < formula.json
docker compose exec -T worker linkradar import-metadata meta-cask < cask.json
```

## 双机实测

2026-12-17 约 21:21 JST。国内 98,057 条参考资料，东京 98,168 条。两台均含 79,769 条古腾堡书目。东京 11 个来源均已成功同步，Academic Torrents 关联 3,691 个已发布、带活跃链接的不同资源。该数含之前已存在的资源，未验证对端是否在线。国内直连成功 7 个，另用官方快照补录 8,789 个 Formulae、7,942 个 Casks，两份文件跨机器核对 SHA-256。国内 Academic Torrents 和 Kiwix 当时未能连通。未复制任一实例的私有库、会话或搜索历史。

两台爬取队列均查到 24 个网页入口。按队列状态，东京完成 17、失败 2、排队 2、跳过 3，国内完成 9、失败 8、排队 6、跳过 1。抓取完成也可能没有可用链接。

| 测试机与关键词 | 资源预览 | 参考预览 | 首次读到索引 | 本轮联网可见资源 | 联网状态 |
| --- | ---: | ---: | ---: | ---: | --- |
| 国内 · 三国演义 | 24 | 0 | 0.12 秒 | 120 | 部分完成 |
| 国内 · 西游记 | 24 | 0 | 0.09 秒 | 118 | 完成 |
| 国内 · Python | 24 | 24 | 0.14 秒 | 119 | 完成 |
| 东京 · Pride and Prejudice | 24 | 6 | 1.85 秒 | 136 | 部分完成 |
| 东京 · Ubuntu | 24 | 12 | 1.62 秒 | 162 | 完成 |
| 东京 · ImageNet | 16 | 1 | 1.83 秒 | 20 | 完成 |
| 东京 · Blender | 24 | 3 | 3.28 秒 | 234 | 完成 |

单次样本，计时从客户端提交任务到首次带索引的 GET 读完，包含网络时间。东京 ImageNet 在种子库完成前为 0 条资源预览，完成后出现 16 条磁力资源，按来源核对均关联 Academic Torrents。两轮联网均为 20 条。实际结果会随采集进度、网络和来源状态变化。

隔离环境使用 320 条规则在同一份 79,769 条书目上比较分类。完整分类用时 57.29 秒，仅判定参考资料是否需要隐藏用时 2.05 秒，判定完全一致。该测试不含下载、分词和数据库写入。Chrome 验证了中文手机页的完整资源列表、英文桌面页连续两页参考资料无重复、联网刷新保留预览。两台机四个常驻容器的配额均合计为整机 CPU 的 80%。
