# 来源说明（SOURCES）

2026-12-15 新增来源、抓取实测和接入说明见 [主动采集与分类](DISCOVERY.md)。下方旧来源的实测日期为 2026-12-14（UTC+8 凌晨）。测试环境：macOS arm64 + Docker Desktop 29.6.2，出口经本机 HTTP 代理（直连部分站点超时，见“环境限制”）。数字是这一次有界预算运行的真实结果，不代表来源的长期产量。

## 已实现的来源

| ID | 类型 | 站点 / 入口 | 能力 | 无关键词主动发现 | 历史回补 | 默认 |
| --- | --- | --- | --- | --- | --- | --- |
| `dygang` | site（`internal/sources/profiles.go`） | 电影港 https://www.dygang.tv/ 首页“最新”；回补入口 `/dsj/` `/ys/` `/zy/` `/dmq/` 的 `index_N.htm` 分页 | latest, category, backfill, detail | ✔ | ✔ 分类分页 | 启用，30 分钟 |
| `xb6v` | site | 新版6v电影 https://www.xb6v.com/ 首页 + `/dianshiju/guoju/` + `/dianshiju/duanju/`；回补 `index_N.html` | latest, category, backfill, detail | ✔ | ✔ 分类分页 | 启用，30 分钟 |
| `sm3` | site（列表内联链接） | 久久看剧 https://sm3.cc/new/ （列表行直接含夸克/百度链接与日期分组），回补 `?page=N` | latest, backfill | ✔ | ✔ 分页 | 启用，60 分钟 |
| `488run` | sitemap（通用 sitemap 适配器 + 站点配置） | 488绿站 https://488.run/sitemap.xml（索引 → `sitemap-articles-N.xml`，含 lastmod）；详情 `#article-body, #article-down`，链接在 `data-source-url` 属性中 | sitemap, latest, backfill, detail | ✔ | ✔ 遍历全部子 sitemap | 启用，2 小时 |
| `nyaa-rss` | rss（通用 RSS/Atom 适配器） | https://nyaa.si/?page=rss（`nyaa:infoHash` → 磁力） | rss, latest | ✔ | ✘（RSS 只有最近条目，不声称历史回补） | **关闭**，需管理员启用 |
| `xcili` | site | [XCili 最新列表](https://xcili.net/listing) | latest, detail, backfill | ✔ | ✔ 分页 | 启用，15 分钟 |
| `tokyotosho` / `animetosho` | site | [Tokyo Toshokan](https://www.tokyotosho.info/) / [Anime Tosho](https://animetosho.org/) | latest, backfill | ✔ | ✔ 分页 | 启用，15 分钟 |
| `dmhy` | site | [动漫花园](https://share.dmhy.org/) | latest | ✔ | 仅首页 | 启用，15 分钟 |
| `mikan-rss` / `academic-rss` | rss | [蜜柑计划](https://mikanani.me/RSS/Classic) / [Academic Torrents](https://academictorrents.com/rss.xml) | rss, latest | ✔ | 最近条目 | 启用，15 / 120 分钟 |
| `melost-map` / `dyyjpro-map` | sitemap | [Melost](https://www.melost.cn/static/sitemap.xml) / [电影云集](https://dyyjpro.com/wp-sitemap.xml) | latest, sitemap, detail, backfill | ✔ | ✔ 分片 | 启用，60 分钟 |
| `dht` | bitmagnet | 管理员指定的自建 GraphQL 服务 | sync, latest, backfill | ✔ | ✔ 按哈希 | 可选，3 分钟 |
| `webcrawl` | 全网爬虫（`internal/crawler`） | 种子网址（网址导航站、资源博客等，后台可改）出发沿链接发现新网站 | crawl, discover, detail, directory | ✔ | ✔（持续扩展） | 启用，每分钟一轮 |
| `netsearch` | 关键词采集 | 在全部搜索引擎上搜索热门词、新作品名、主题词 | search, detail | ✔（关键词轮询） | ✘ | 启用，15 分钟 |
| `search-<引擎>` | 网盘与磁力搜索引擎（`internal/netsearch`） | 实时联网搜索的检索端点，在后台「采集设置」中逐个启停（列表见 `internal/netsearch`） | search | 按需（用户搜索与关键词采集） | ✘ | 启用，可逐个停用 |

关键词引擎共 12 个，包括 `search-xcili`、`search-lemonto` 和 `search-nyaa`。Lemonto 实测遇到验证码，访问受限时自动冷却。后台可分别启停主动采集与关键词检索。

在“后台 → 来源”可以新增公开 RSS/Atom 或站点地图，支持 Torznab RSS 的 infohash、大小与同伴统计属性。管理员可在来源配置中调整站点地图的 `child_prefix`、`newest_last` 及详情页选择器。

## 实测结果（每次运行都有请求预算）

| 来源 | 运行 | 请求数 | 候选 | 新增 | 合并到已有资源 | 耗时 | 备注 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| dygang | 增量 | 31（1 列表 + 30 详情） | 29 | 29 | 0 | 94 s | 详情页预算 30 用尽 → partial；百度/夸克/磁力 + 提取码 |
| dygang | 回补 | 32 | 13 | 13 | 0 | 102 s | 预算用尽 → partial，游标保留，下次继续 |
| xb6v | 增量 | 33 | 30 | 13 | 17 | 100 s | 17 条与 dygang 共用同一百度分享（同一运营方），按链接身份合并到同一资源，两条来源记录都保留 |
| xb6v | 回补 | 33 | 30 | 22 | 8 | 102 s | |
| sm3 | 增量 | 1 | 1309 | 1309 | 0 | 2 s | 列表页内联链接，无需详情请求 |
| sm3 | 回补 | 1 | 2085 | 2085 | 0 | 1 s | `?page=2` |
| 488run | 增量 | 27（7 sitemap + 20 详情） | 11 | 11 | 0 | 80 s | 20 个详情中 9 个无网盘链接（记为 no_links） |
| 488run | 回补 | 27 | 7 | 7 | 0 | 80 s | |
| nyaa-rss | 手动运行 1 次 | 1 | 75 | 45 | 30 | 1 s | 跨来源磁力去重 |
| 实时联网搜索「庆余年」（2026-12-15） | 并行检索 | — | 143 | — | — | 首批 1 s，全部 8 s | 见 `linkradar search` |

（来源证据：运行记录保存在 `crawl_runs`、`link_occurrences`；后台“任务中心 / 来源详情”可逐条查看。）

## 探测过但未接入的搜索站

部分网站的搜索页返回 Cloudflare 人机验证、需要登录，或只对执行了 JavaScript 的浏览器给出结果（xzys.fun、tv.yydsys.top、leso.cc 等）。本项目**不实现任何验证绕过**，这些网站未作为搜索引擎接入；全网爬虫遇到同类页面也只记为“访问受限”。

## 环境限制

* 测试机直连 sm3.cc 等站点 TCP 超时，须经 `LR_FETCH_PROXY`（显式配置的出口代理）访问。爬虫默认**不会**使用 `HTTP(S)_PROXY` 环境变量。
* 本网络无法访问 Telegram；不使用 Telegram 频道作为来源。

## 联网搜索与开源软件商店

首页和顶部搜索框把本机结果与本轮证据按资源 ID 合并，在分类栏下统一排序。参考资料单独标注不可下载，不计入资源数。选择“仅本轮”可核对这次搜索实际发现的链接。查询精确链接和长标识仍走本地。任务 API 原有的轮次、版本和访问控制保持不变。

在“采集设置 → 在线搜索来源”开启外部搜索后，可按来源开关控制关键词发送。以下来源只参与用户发起的联网搜索，每次最多一个请求，Modrinth 额外批量获取版本文件。来源失效或超时不会清空本机结果。

| 接口 | 用途 |
| --- | --- |
| [Gutendex](https://gutendex.com/) | Gutenberg 图书，同一版本合并 EPUB 和 ZIP，保留上游语种 |
| [Zenodo](https://developers.zenodo.org/) | 公开数据集中带有可识别下载后缀的文件 |
| [Wikimedia Commons](https://www.mediawiki.org/wiki/API:Imageinfo) | 原始音视频文件及说明页 |
| [Openverse](https://docs.openverse.org/api/reference/usage.html) | 排除标记为敏感内容及预览路径的 CC0 音频 |
| [Modrinth](https://docs.modrinth.com/api/operations/searchprojects/) | 校验项目、版本和 CDN 路径后提供正式版的主文件 |

商店使用随包公开元数据快照，浏览时不向 GitHub 发送查询。启用 GitHub 采集后，常规增量任务在现有预算内每轮最多检查三个候选仓库，使用 [GitHub Releases](https://docs.github.com/en/rest/releases/releases) 的最新正式版。优先检查有桌面或移动客户端主题的热门项目和内置项目，按支持的开源许可证、用途及安装包筛选。命中和未命中都写入 `shop_releases`，默认七天后再检查，上游有新提交时可缩短至一天。临时请求失败保留旧结果。网页目录缓存两分钟。

下载会跳到对应项目的 GitHub 发行文件。详情页列出文件名、架构和 GitHub 返回的 SHA-256（若有）。项目没有明确标记架构时请核对文件名及发行说明。商店不托管安装包，也未对第三方软件做安全审计。
