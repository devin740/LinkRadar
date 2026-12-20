# LinkRadar 主动采集与分类

2026-12-16 · 本地开发验证 · 首次对比基线 `901d7bd`

## 国际入口与轮换

2026-12-16 首版快照含 **830 个固定入口**与 **36,540 个轮换主机名**。固定入口包括本次从东京对 137 个候选网址做 HTTPS HEAD 检查后选出的 52 个新增页面，覆盖 [eMule](https://www.emule-project.net/download/)、[Wikisource 语言目录](https://wikisource.org/wiki/Wikisource:Languages)、[OpenSLR](https://www.openslr.org/resources.php)、[SuperTuxKart](https://supertuxkart.net/Download) 等。HEAD 成功仅说明当时可以连接。

[轮换清单](../internal/crawler/domains.txt) 只保存主机名，过滤非 HTTPS、非标准端口、IP、登录凭据、短链和已知不可抓取的网盘端点，合并 www 别名并去掉固定入口中的重复主机。清单来源按去重后的新增量统计。

| 来源与署名 | 主机名 | 选取方式 |
| --- | ---: | --- |
| [Dateno Data Portals Registry](https://github.com/datenoio/dataportals-registry) 及贡献者，按 [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) 使用与整理 | 33,688 | 标记活跃、仅开放访问、接口未标记停用的目录 |
| [Ebook Foundation 和 Free Programming Books 贡献者](https://github.com/EbookFoundation/free-programming-books)，按 [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) 使用与整理 | 2,491 | 多语种书籍、课程、播客与学习资料的链接 |
| [Arch Linux 公共镜像状态](https://archlinux.org/mirrors/status/) | 361 | 活跃、有同步记录且检查成功率至少 98% 的 HTTPS 镜像 |

清单按主机名摘要排序，分为 168 个小时批次，加入多语种入口后每小时选择 218 或 219 个入口。持续调度一周可轮到整份清单。相同小时内重启仍使用同一批次。已排队、正在抓取或最近一天访问过的页面跳过。关闭内置种子后只注入自定义入口。过滤、站点限速、robots.txt、深度限制和排队预算继续生效。多个主机可能对应同一网站，不能用入口数代替可达站点数或资源数。

网站语言优先读取 HTML 和区域元数据。缺少标注时，正文样本至少含 48 个字母或文字字符才交给 [whatlanggo](https://github.com/abadojack/whatlanggo) 在本地推断，低置信度留空。识别下载按钮、翻页和资源类别使用独立词表，语种覆盖不同。队列接近满载时，每个尚未产出资源的新站入口最多借用两个空余位置追踪明确的下载目标。磁力网络仍由原生 DHT 独立采集。

### 更新快照

维护者可在项目根目录执行以下命令。运行中的服务不会自动信任上游清单变更。更新后检查域名差异、统计和来源条款，再构建发布。

```sh
set -eu
work=$(mktemp -d)
curl -fLsS https://archlinux.org/mirrors/status/json/ -o "$work/arch"
curl -fLsS https://codeload.github.com/EbookFoundation/free-programming-books/tar.gz/refs/heads/main -o "$work/books.tar.gz"
curl -fLsS https://raw.githubusercontent.com/datenoio/dataportals-registry/main/data/datasets/catalogs.jsonl.zst -o "$work/catalog.zst"
zstd -dc "$work/catalog.zst" > "$work/catalog"
python3 scripts/refresh-seeds.py "$work"
go test ./internal/crawler -run 'InternationalRotation|ResourceDirectories' -v
```

## 多语种入口增补

当前内置 870 个固定入口、36,700 个轮换入口。2026-12-16 从东京检查 200 个候选 URL，91 个直接返回 HTTP 200，去除已有地址后加入 40 个固定入口。HEAD 成功只表示当时有响应。实际抓取仍检查 robots、排除规则和站点预算。

另从 Wikimedia 的 [Wikisource](https://noc.wikimedia.org/conf/dblists/wikisource.dblist)、[Wikibooks](https://noc.wikimedia.org/conf/dblists/wikibooks.dblist)、[Wikiversity](https://noc.wikimedia.org/conf/dblists/wikiversity.dblist) 项目列表扣除[已关闭项目](https://noc.wikimedia.org/conf/dblists/closed.dblist)、非语言入口及重复地址，将 160 个语言版网址存入 `internal/crawler/learning.txt`。列表按周分时加入，不按服务器所在地区限制。它们未逐站验证。地区及语言版数量不能用作成功采集语言数。

页面语言保存在新采集资源的 `meta.page_language` 中，表示来源页面标记或文本推断。它不代表文件的配音或字幕。公开状态页按采集方式汇总，单个引擎明细保留在后台。公开搜索任务响应的 `progress` 返回 `completed` 和 `total` 计数，`sources` 为完成比例。

## 早期采集基线

这次通过局域网只读查看了旧实例的状态。观测时资源库有 79,926 条资源、135,083 条链接、17 个已启用来源。状态页显示成功访问的 1,370 个网站中，83 个产出过资源链接。接口与页面有各自的缓存。网站按主域归并，一家站也可以同时有列表、订阅和搜索入口。

默认内置 37,570 个去重网址，所有地区使用相同的发现流程。可在采集设置中关闭内置种子、补充自己的网址或排除域名。网络代理在系统设置中配置。原生 DHT 使用独立队列，不依赖网页种子。

此前将原来单独开关内的 27 个独有网址合并到默认列表，并在东京测试机对 169 个新增候选入口发起 HTTPS HEAD 请求，从成功响应中选用 [96 个入口](../internal/crawler/seeds.go)。它们包括 [NetBSD 镜像](https://www.netbsd.org/mirrors/torrents/)、[Academic Torrents 数据集](https://academictorrents.com/collections.php)、[日本国立国会图书馆](https://www.ndl.go.jp/dlib/standards/opendataset) 和 [Blender 开放影片](https://orange.blender.org/download/)。响应成功仅代表测试时可连接。实际入队和读取仍遵守 robots.txt、站点访问间隔与排除规则。

此前开发机抽查了 296 个候选网址。先检查 robots.txt，再读取允许访问的网页。网络错误或超时时部分网址通过开发机已有网络配置复核。156 个网址返回了至少 4 个可跟进的网址或至少 1 个资源链接。复核标题和已有采集器后，排除了登录页、异常页和已有专用采集器处理的两个入口。按用途分组的清单见 [resourceDirectories](../internal/crawler/seeds.go)。

| 用途 | 新增入口 | 示例 |
| --- | ---: | --- |
| 网盘与资源导航 | 12 | [网盘集市](https://wangpanjishi.com/)、[盘搜索](https://www.pansousuo.com/c) |
| 磁力索引、种子和开源镜像 | 22 | [Nyaa](https://nyaa.si/)、[Ubuntu](https://torrent.ubuntu.com/releases/) |
| 开放数据与科研存档 | 25 | [数据集市](https://www.shujujishi.com/nav)、[Wikimedia](https://dumps.wikimedia.org/) |
| 软件与开源代码 | 18 | [Awesome Lists](https://awesome.ecosyste.ms/) |
| 图书、文档和课程 | 29 | [BCcampus](https://open.bccampus.ca/)、[Open Yale Courses](https://oyc.yale.edu/) |
| 音乐、音效和影像 | 17 | [Freesound](https://freesound.org/)、[NASA](https://www.nasa.gov/multimedia/) |
| 游戏、字体、图片与 3D 素材 | 29 | [OpenTTD](https://www.openttd.org/downloads/openttd-releases/latest)、[SVG Repo](https://www.svgrepo.com/) |

种子只提供入口，实际覆盖受站点政策、连通性、页面结构和采集预算影响。站点可通过外链、RSS、Atom、站点地图和管理员配置继续扩充。

## 磁力从哪里来

[bitmagnet 的 DHT 爬虫](https://github.com/bitmagnet-io/bitmagnet/tree/e31b30d7351c269dc801876f92ebc59d31fee545/internal/dhtcrawler) 从引导节点进入分布式网络，维护节点集合，向支持 [BEP 51](https://www.bittorrent.org/beps/bep_0051.html) 的节点采样 infohash。它先过滤近期已处理的哈希，再通过 get_peers 寻找持有相关元数据的节点，按 [BEP 9](https://www.bittorrent.org/beps/bep_0009.html) 获取种子元数据。哈希可用于构造磁力，文件名、大小、目录等来自元数据。采样不保证找到每个哈希，也不保证有可连接的节点。[分类工作流](https://github.com/bitmagnet-io/bitmagnet/blob/e31b30d7351c269dc801876f92ebc59d31fee545/internal/classifier/classifier.core.yml) 使用名称、文件和上游信息。

LinkRadar 把网页与订阅、原生 DHT、自建 bitmagnet 分成独立来源。`native-dht` 直接在公网采样，`dht` 通过 GraphQL 同步 bitmagnet，后者也可能包含上游导入的数据。相同 BTIH 共用链接和资源，分别保留发现记录。

### 原生 DHT

默认关闭。在数据库运行期间，将 `.env` 中的 `LR_NATIVE_DHT` 设为 `true`，使用同一版本的迁移程序和采集进程。

```sh
docker compose run --rm --no-deps migrate
docker compose up -d --no-deps web worker
```

在后台可暂停或恢复该来源。关闭环境开关并重建 worker 会阻止后续原生 DHT 请求，已入库记录保留。DHT 使用直连 IPv4 UDP 和 TCP，节点及对端可见服务器的公网出口 IP。无需映射入站端口。网页代理设置对该通道无效。可选变量 `LR_DHT_BOOTSTRAP` 可替换自动解析的引导节点，最多 8 个逗号分隔的公网 IPv4 与端口组合，格式为 `IP:port`，端口须在 1024 到 65535 之间。固定地址可能过期。

- 新建来源默认每分钟调度，单轮限时 50 秒、最多 128 个 UDP 请求，发包间隔 125 毫秒。每轮默认采样 24 个节点、查找 32 个哈希。升级保留已保存的预算，可在后台调整。已启用原生 DHT 且有后台工作线程时，单独运行一条任务队列，网页长任务不会占用它。全局暂停、来源开关、租约和冷却仍生效。
- 采样、对端查找和元数据获取分阶段处理。参考 bitmagnet 的 [哈希筛选](https://github.com/bitmagnet-io/bitmagnet/blob/e31b30d7351c269dc801876f92ebc59d31fee545/internal/dhtcrawler/infohash_triage.go) 和 [向采样节点查询对端](https://github.com/bitmagnet-io/bitmagnet/blob/e31b30d7351c269dc801876f92ebc59d31fee545/internal/dhtcrawler/get_peers.go)。每批最多 16 个哈希，按事务 ID 和来源地址匹配回复，优先询问提供哈希的节点，首次没有结果时留入重试队列查询邻近节点。收到对端即开始 TCP 验证。30 分钟内可复用最多 96 个已应答节点。
- `page_budget` 最多 64 个采样节点，`item_budget` 最多 64 个哈希。UDP 请求上限取 100 和哈希预算四倍的较大值。每个节点每轮最多接收 24 个新哈希，遵守其采样间隔。新采样队列上限 160，每个哈希失败后最多重试一次，重试积压只保留一轮查找额度。最多 8 个哈希并行获取元数据，每个哈希最多尝试 4 个对端、同时连接 2 个。共享 TCP 拨号时钟，间隔至少 200 毫秒。
- `crawl_runs.stats.notes` 中，`hashes` 为本轮新采样数，`queued` 为剩余排队数，`lookups` 含重试，`with_peers` 是找到对端的哈希数，`verified` 是校验通过的元数据数，`expired` 为超出重试额度而丢弃的记录。`reused` 记录复用的路由数，`sampler_hits` 记录采样节点直接返回对端的哈希数。`udp_timeouts`、`tcp_timeouts`、`io_errors` 和 `invalid_meta` 分别统计 UDP 超时、TCP 超时、读写错误和元数据校验失败。对照 `staged_items` 的处理状态和 `link_occurrences` 的去重链接数核实入库。单轮无新增可能由对端离线、元数据不可用或采样冷却引起。
- 种子名称、备用名称及完整路径在入库前检查高风险标记，包括超过索引展示上限的路径。名称规则存在漏报和误报，不能替代人工审核。面向公众部署时建议关闭自动发布并审核新资源。
- 用 [BEP 5](https://www.bittorrent.org/beps/bep_0005.html) 查找节点和对端，按 [BEP 43](https://www.bittorrent.org/beps/bep_0043.html) 声明只读，通过 [BEP 51](https://www.bittorrent.org/beps/bep_0051.html) 采样，使用 [BEP 10](https://www.bittorrent.org/beps/bep_0010.html) 和 [BEP 9](https://www.bittorrent.org/beps/bep_0009.html) 获取元数据。每份最多 2 MiB，校验原始 info 字节的 SHA-1、分块数和路径，跳过私有种子。最多索引 100 条文件路径，另存总件数与总字节数。支持含 v1 信息的混合种子，暂不主动发现纯 v2 种子。
- 不发送 announce，不下载或上传内容分块。持久化进度包括少量路由地址和采样冷却时间，不保留下载对端地址。元数据匹配不能证明文件完整可下载，磁力不计入网盘有效率。
- 在采集记录查看 `UDP` 收发数、`replies` 有效回复、`samples` 采样响应、`queued` 待处理哈希、`peers` 发现的对端和 `verified` 验证成功数。连续三轮没有引导回复时，该来源进入冷却，其他来源继续执行。
- 常规回归使用本机模拟节点和临时数据库。`LR_TEST_PUBLIC_DHT=true go test -count=1 -run '^TestPublicDHT$' -v ./internal/dht` 会在执行机器上访问公网。通过仅表示有节点回复，入库能力还应核对 `verified` 和实际来源记录。

| 参考实现 | 本项目的处理 |
| --- | --- |
| [PanSou 搜索服务](https://github.com/fish2018/pansou/blob/221665fb2c9279f22af4684ea2d8c0c331eac1cc/service/search_service.go) | 引擎并发且单独记录失败。按平台与分享 ID 或哈希合并，多处出现的链接补充分类证据，保留来源记录。 |
| [Scrapling 调度器](https://github.com/D4Vinci/Scrapling/blob/47eb841fe5c8873d629f9dc5b5a09dddedc0f259/scrapling/spiders/scheduler.py) 和 [断点](https://github.com/D4Vinci/Scrapling/blob/47eb841fe5c8873d629f9dc5b5a09dddedc0f259/scrapling/spiders/checkpoint.py) | 列表使用稳定的链接身份，站点采集与站点地图按实际处理进度持久化。待入库记录与断点在同一事务提交。 |
| [Scrapy 优先队列](https://github.com/scrapy/scrapy/blob/d890731bd74d2da560df5d1e77e7004400fc1e82/scrapy/pqueues.py) | PostgreSQL 领取时排除繁忙主域和冷却域，混合安排新首页、普通页和高优先级详情。 |

## 真实请求与样本回放

在开发机通过显式代理做有界请求。网页与订阅使用 robots.txt 检查，含详情请求的主动采集每站最多取 1 个详情，内联列表和 RSS 直接读一页。每个来源的调度与开关见 [来源说明](SOURCES.md)。

| 入口 | 单次观测 |
| --- | --- |
| [XCili](https://xcili.net/listing) | 30 个不同详情入口，取 1 个详情得到 1 条有效磁力。另用两种详情样本检查文件清单和年龄标记。 |
| [动漫花园](https://share.dmhy.org/) / [Tokyo Toshokan](https://www.tokyotosho.info/) / [Anime Tosho](https://animetosho.org/) | 各 80、75、75 个行级候选。动漫花园只读允许访问的首页。 |
| [Academic Torrents](https://academictorrents.com/rss.xml) / [蜜柑计划](https://mikanani.me/RSS/Classic) | 分别得到 30、99 个候选。蜜柑仅在剧集路径与附件名哈希一致时合成磁力。 |
| [Melost](https://www.melost.cn/static/sitemap.xml) / [电影云集](https://dyyjpro.com/wp-sitemap.xml) | 所取分片分别筛出 5,000 和 1,070 个详情网址。各取 1 个页面，得到 1 和 3 条链接。 |
| 关键词 `ubuntu` | XCili 4 条，[Nyaa](https://nyaa.si/) 1 条。[Lemonto](https://lemonto.top/) 的公开表单为 `GET /search?keyword=`，实测转到验证页。搜索引擎进入冷却。普通结果页仅做过模拟测试。 |

从同一批响应提取 363 个候选，在空 PostgreSQL 库回放，创建 298 条、更新已有资源 18 次、匹配已有资源且未改变 47 次。修正来源提示后，Academic Torrents 样本的 26 条 Dataset 和 4 条 Course 分别归入数据集、课程。上述统计衡量样本提取与去重，不代表分类准确率或线上每日新增。

将同一批 16,513 条样本的标题、来源提示和上游类型分别交给新旧规则回放。标为“未分类”的数量从 8,113 降到 7,684，净减少 429 条。样本没有逐条人工标注，不能据此推算准确率。另用带预期分类的测试检查课程与剧集、系统镜像与游戏、电子书与模板等易混淆的情况。

本次回放从旧库选取 12,432 条已发布、未人工锁定的未分类资源，使用原有标题、摘要、来源提示、文件清单和匹配证据，2,187 条得到分类。后缀为 mkv、mp3、mp4、avi、m4a、flv、wmv、mov、mpg、mpeg、webm、opus、ogg、msi、docx、pptx、epub 的 387 条中，383 条得到分类。该组只包含旧版未分类样本，统计的是覆盖量，未做全库准确率评估。

## 调度与分类的边界

- RSS 与 Atom 共用解析逻辑，区分文章、订阅自身和附件。首页优先读取显式的订阅声明，同时识别标为 RSS、Atom 或“订阅”的常见页脚入口。每次最多检查两个不同的同源地址。自动登记前要求资源站点的订阅地址允许访问，且响应中包含订阅条目。文章和站点地图里的相对链接基于最终响应网址解析。

- 同页外链优先选择正文中的资源入口。已知域名仍记录引用关系，不占新站名额。同站分页也读取页面头部的 `rel="next"` 和带链接语义的 `data-href`。迁移 `0023_frontier_home_site.sql` 为待抓取的首页建立按站点查询的索引，更新被引用站点的优先级时可直接定位到该站首页。
- 列表中的直链、网盘、磁力和复制按钮按所在条目提取。共用标题的多种下载方式可以归在一起，提取码只在对应条目内查找。课程序号、剧集和软件平台还会参考文件路径及标题上下文。
- 发现待访问站点时保留首页补排机会。合成队列含 18 万个高优先级页、2 万个低优先级页、1,000 个新首页。在 320 次领取中，三类分别获得 200、40、80 次。某一类无任务时让出名额。
- 快速更新列表在已有记录滚出首页后尝试继续翻页，默认最多 3 页，详情请求最多 65 次。历史回补独立调度，默认上限 100 页。站点地图按分片和偏移续抓。分页期间上游新增或删除仍会导致重叠或遗漏。
- 新增 11 个分享平台，包括 GoFile、Pixeldrain、MediaFire、Box、Yandex Disk、TeraBox、4shared、黄1111、Send.cm、Wormhole、pCloud。链接识别、分享可用性检查是两项不同能力。增加识别规则不会自动给新平台增加有效性检查。
- 分类会忽略样片、封面、字幕和校验文件等干扰项。文件大小完整时按字节占比计算，否则按件数计算。格式组占比达到 65% 才提供强证据，视频还看课程序号、季集和发布规格。缺少文件清单时再从标题中提取文件后缀。课程和剧集编号优先于视频容器，明确的成人内容标识优先于动漫等来源提示。成人教育、学历和考试使用教育分类。英文多词标题按完整作品名匹配。公开仓库经 GitHub API 核验，网址用独立的站点分类表。
- 规则版本变化会触发旧资源分批重分类，保留人工锁。相同规则与输入下跳过已有的分类记录，解除人工锁后可以重新判断。直接粘贴可识别的链接或哈希只查本地，普通搜索新增文件名匹配。HTTP 请求 URL 仍可能保存在浏览器历史和代理访问日志中。

### 页面采集、搜索与校验

- 通用爬虫按站点重访周期计算配额，历史完成页会释放名额。仍排队、正在处理以及本周期已接收的链接计入预算。队列接近上限时给新站首页和已有资源的网站预留空间。
- 动态页面等待可见文本、链接和文档高度稳定，最多等待 6 秒，最多触发两次滚动。JS 空壳不复用静态缓存标识。页面需通过网址和 robots 检查，不处理验证码。普通采集也能识别下载按钮中的相对文件地址。
- 本地检索支持 `“机器学习” -预告` 一类标题条件。只排除词而没有正向词时不返回全库。普通联网检索匹配标题、目录文件名及正文，按字段相关性排序，识别常见发布名分隔符。
- 网盘响应缺字段、需要登录、访问受限或服务异常时保留不确定状态。对单个平台集中返回的失效信号暂缓更新。直链用单字节范围请求核对响应，空内容、错误页和格式异常的分段响应不算通过。检查记录与结果原子写入，过期任务不会覆盖已修改的链接或提取码。

## 启用与验收

1. 按现有部署流程备份数据库。源码版 Compose 用 `docker compose up -d --build`，其中 `migrate` 执行 `0021_discovery.sql` 并插入缺少的来源。非 Compose 安装先运行 `linkradar migrate`，再启动相同版本的 web 和 worker。保留已有来源的启停与自定义参数。规则升级会增加一段时间的后台工作量。
2. 如有独立的 bitmagnet，在迁移前设置 `LR_BITMAGNET_URL=http://bitmagnet:3333/graphql`。示例主机名要求 worker 所用网络能解析它。该服务需要单独部署，使用自己的数据库。只指定受信任、可直接访问的 [GraphQL 地址](https://bitmagnet.io/guides/endpoints.html)，不跟随重定向。停用时先在后台关掉 `dht` 来源，再清除变量。
3. 在“采集设置”检查各开关、网络出口与限速。检查 `/api/status` 的 `discovered_sites`、`pending_sites`、`web_sites`、`resource_sites`、`crawl_queue` 和 `pages_day`。前两项是站点总数与待处理数，后两项网站指标只统计当前状态为 ok 的网站和其中已有资源的网站。`pages_day` 按最近抓取时间统计不同队列网址，可能含失败与跳过。结合任务中心的新增、更新、无变化和访问受限记录判断净产出。

在隔离网络运行 bitmagnet v0.10.0 的 HTTP worker 和临时 PostgreSQL，未启用公网 DHT。3 条合成记录分两页回补。上游搜索内嵌的 files 为空，另用 [torrent.files](https://github.com/bitmagnet-io/bitmagnet/blob/e31b30d7351c269dc801876f92ebc59d31fee545/graphql/schema/torrent_files.graphqls) 批量取回清单，每个哈希最多取 100 条。复跑增量无新数据时只请求一次搜索接口。测试覆盖了大于 4 GB 的文件和未知日期占位值。

回归检查使用 `go vet ./...` 和 `go test -race -count=1 ./...`。设置 `TEST_DATABASE_URL` 指向有临时建库权限的测试 PostgreSQL，才能覆盖数据库、worker、Web 验收用例。常规回归使用本地模拟响应，无需访问第三方网站。

## 浏览资源

顶栏的主题菜单可选择跟随系统、浅色或深色。选择保存在当前浏览器并同步至同源标签页。没有个人偏好时使用站点默认值。

资源分类页用同一组筛选项切换子类、题材、地区、年份和标签。长行可展开，当前选择保持可见。筛选平台和链接状态时，要求同一条未隐藏的链接同时符合这两个条件。切换分类会回到第一页，保留排序、单页条数和其他筛选条件。资源分类页按匹配总数分页，可继续翻阅 2,000 条之后的记录。关键词搜索仍保留计数上限。

## 开源项目目录与排行

2026-12-16 更新。可以在 `/code` 组合领域、语言、平台和话题，搜索关键词或粘贴 GitHub 仓库地址。“最新收录”按此实例首次发现仓库的时间排列，“最近更新”和“创建时间”分别采用 GitHub 上的最近推送时间和建仓时间。14 个领域下还有方向与细分类型。平台来自仓库明确声明的话题，缺少标签的仓库可能不会出现在平台筛选结果中。分类比对仓库名、话题和简介，忽略所有者名称，按证据强度和分类深度打破平局。若新规则与历史分类不一致，等待后台重分类后再显示新依据。GitHub 公开仓库不一定带有开源许可证，使用前请查看仓库授权。

`/code` 在同一结果页提供七种排序，始终排除 Fork 仓库。旧地址 `/code/rank` 带原筛选条件跳转到这里，原有的 `sort=new` 映射为新秀榜 `sort=rising`。星标榜按 Star 总数排序，Fork 榜按 Fork 数排序，新秀榜取近 90 天创建、未归档的仓库按 Star 排序。涨星榜比较最近 7 天窗口内首末两个不同日期的快照，只排净增加的项目。曲线横轴按真实观测日期间隔绘制，数值旁标出跨度。未形成两次观测时显示缺失。详情页保留近 30 天的观测表。涨星计算使用相邻观测的非零差值，保留负增长，补录时同时修正后一条差值。增长候选缓存 1 分钟。超过 5000 个项目的库在打开默认列表第一页时后台预热涨星数据。分类计数缓存 2 分钟。

每天从现有 GitHub 请求预算预留最多 12 页，用于刷新高星和近期新建项目，不重置历史采集进度。其余仓库随采集轮次更新。API 限额、断网和采集进度都会影响观测频率。排行榜反映本机收录范围。

网站图标从同一主域的首页声明或 `/favicon.ico` 读取，仓库用 GitHub 所有者头像。仅服务端访问，使用库内编号寻址，限制响应大小和图片类型，未能加载时显示首字母。图标内存缓存上限为 32 MiB 或 4096 项，成功缓存 24 小时，常规失败缓存 10 分钟。更换每页条数会重置到第一页，保留当前筛选和排序。同一浏览器使用 `lr-per-page` Cookie 记住偏好。
