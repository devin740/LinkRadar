# 来源说明（SOURCES）

实测日期：2026-12-14（UTC+8 凌晨）。测试环境：macOS arm64 + Docker Desktop 29.6.2，出口经本机 HTTP 代理（直连部分站点超时，见“环境限制”）。数字是这一次有界预算运行的真实结果，不代表来源的长期产量。

## 已实现的来源

| ID | 类型 | 站点 / 入口 | 能力 | 无关键词主动发现 | 历史回补 | 默认 |
| --- | --- | --- | --- | --- | --- | --- |
| `dygang` | site（`internal/sources/profiles.go`） | 电影港 https://www.dygang.tv/ 首页“最新”；回补入口 `/dsj/` `/ys/` `/zy/` `/dmq/` 的 `index_N.htm` 分页 | latest, category, backfill, detail | ✔ | ✔ 分类分页 | 启用，30 分钟 |
| `xb6v` | site | 新版6v电影 https://www.xb6v.com/ 首页 + `/dianshiju/guoju/` + `/dianshiju/duanju/`；回补 `index_N.html` | latest, category, backfill, detail | ✔ | ✔ 分类分页 | 启用，30 分钟 |
| `sm3` | site（列表内联链接） | 久久看剧 https://sm3.cc/new/ （列表行直接含夸克/百度链接与日期分组），回补 `?page=N` | latest, backfill | ✔ | ✔ 分页 | 启用，60 分钟 |
| `488run` | sitemap（通用 sitemap 适配器 + 站点配置） | 488绿站 https://488.run/sitemap.xml（索引 → `sitemap-articles-N.xml`，含 lastmod）；详情 `#article-body, #article-down`，链接在 `data-source-url` 属性中 | sitemap, latest, backfill, detail | ✔ | ✔ 遍历全部子 sitemap | 启用，2 小时 |
| `nyaa-rss` | rss（通用 RSS/Atom 适配器） | https://nyaa.si/?page=rss（`nyaa:infoHash` → 磁力） | rss, latest | ✔ | ✘（RSS 只有最近条目，不声称历史回补） | **关闭**，需管理员启用 |
| `webcrawl` | 全网爬虫（`internal/crawler`） | 种子网址（网址导航站、资源博客等，后台可改）出发沿链接发现新网站 | crawl, discover, detail, directory | ✔ | ✔（持续扩展） | 启用，每分钟一轮 |
| `netsearch` | 关键词采集 | 在全部搜索引擎上搜索热门词、新作品名、主题词 | search, detail | ✔（关键词轮询） | ✘ | 启用，15 分钟 |
| `search-<引擎>` | 网盘搜索引擎（`internal/netsearch`） | melost.cn、yunso.net、video.451024.xyz、xykmovie.com、1lou.me、dyyjpro.com、hjzhencai.top、kkv.q-23.cn、5266ys.net | search | 按需（用户搜索与关键词采集） | ✘ | 启用，可逐个停用 |

三个非 Telegram 网站适配器（dygang、xb6v、sm3）加 sitemap 适配器（488run）均具备无关键词的主动发现；Telegram 未使用。

可复用适配器：`rss`（任何 RSS/Atom，包括 Jackett/Prowlarr 的 Torznab RSS）、`sitemap`（配置 `sitemap_url`、`url_pattern`、标题/正文选择器）。在后台“来源”页修改 JSON 配置即可新增同类来源（需要在 `seed` 或数据库中插入一行 `sources`）。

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
| 网盘搜索「庆余年」（2026-12-15） | 9 个引擎并行 | — | melost 90、yunso 29、xykmovie 9、1lou 4、5266ys 2、hjzhencai 3、dyyjpro 4、kkv 2 | — | — | 首批 1 s，全部 8 s | 见 `linkradar search` |

（来源证据：运行记录保存在 `crawl_runs`、`link_occurrences`；后台“任务中心 / 来源详情”可逐条查看。）

## 探测过但未接入的搜索站

部分网站的搜索页返回 Cloudflare 人机验证、需要登录，或只对执行了 JavaScript 的浏览器给出结果（xzys.fun、tv.yydsys.top、leso.cc 等）。本项目**不实现任何验证绕过**，这些网站未作为搜索引擎接入；全网爬虫遇到同类页面也只记为“访问受限”。

## 环境限制

* 测试机直连 sm3.cc 等站点 TCP 超时，须经 `LR_FETCH_PROXY`（显式配置的出口代理）访问。爬虫默认**不会**使用 `HTTP(S)_PROXY` 环境变量。
* 本网络无法访问 Telegram；不使用 Telegram 频道作为来源。
