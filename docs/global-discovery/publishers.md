# 来源能力和边界

实际运行以 [adapters.tsv](adapters.tsv) 为准，隔离测试以 [tests.tsv](tests.tsv) 为准。清单条件和待办见 [sources.tsv](sources.tsv)。下表中的时间为代码初始轮询间隔，实际实例可以保留其原有配置。站点链接用于复核发布者提供的接口。取得公开响应后仍需单独检查保存、展示、署名和再发布条件。

所有新订阅均默认关闭。调度经过来源状态、游标和限流，固定端点单次取一页，网络读取上限增量 5 MiB、完整快照 48 MiB。协议和主机校验沿用 fetch。对异常输入、登录页和解析失败不推进同步。完整快照缩减超过 20% 拒绝发布。各接入项的字段和坏样本在 [扩展解析回归](../../internal/metadata/global_test.go)、[原有目录回归](../../internal/metadata/catalog_test.go)和[分片重放](../../internal/acceptance/partitions_test.go)。实际接口会演进，未逐站完成全套授权审计、全量覆盖及清除策略。

## 新的可选目录

| ID，省略 meta- | 载荷与字段 | 限制和实际状态 |
| --- | --- | --- |
| [openlib](https://openlibrary.org/developers/dumps) | subject works 的 key、title，另支持 works TSV | 轮换 12 个主题，每页 50。东京可搜，国内本轮未通 |
| [fossbt](https://fosstorrents.com/feed/) | 官方 feed/rss.xml 的标题和项目页 | 东京和国内均可搜。仅参考，未凭标题造磁力 |
| [fdroid](https://f-droid.org/docs/All_our_APIs/) | Atom 新闻条目，另有外部验签后拆分的包名、名称、许可证和作者 | 东京新闻可搜。包清单仅做分片回放 |
| [winget](https://github.com/microsoft/winget-pkgs) | 公开仓库变更的 SHA、提交链接及消息 | 东京可搜。没有遍历全部安装清单 |
| [gitlab](https://docs.gitlab.com/api/projects/) | public project ID、命名空间、描述和 web_url | 两地可搜，丢弃私有项目 |
| [codeberg](https://codeberg.org/api/swagger) | 项目 ID、full_name 和 html_url | 离线样本，待核验权利 |
| [npm](https://registry.npmjs.org/npm/latest) | npm CLI 名称和当前版本 | 东京可搜。只跟踪该包 |
| [crates](https://crates.io/data-access) | 包名、max_version、描述 | 两地可搜。最近更新分页 |
| [ruby](https://guides.rubygems.org/rubygems-org-api/) | 包名、版本、info | 东京可搜。最新发布 |
| [pub](https://pub.dev/api/packages) | 包名、latest.version 和描述 | 东京可搜。固定域分页 |
| [zen](https://developers.zenodo.org/) | 公开记录 ID、标题、站内详情 | 东京可搜，国内超时 |
| [commons](https://www.mediawiki.org/wiki/API:Allimages) | 文件标题、时间和文件说明页 | 东京可搜，国内超时。未复制原文件 |
| [mods](https://docs.modrinth.com/api/) | project_id、标题、作者及许可 | 东京可搜。使用标识项目的 User-Agent，单轮一页 |
| [librivox](https://librivox.org/api/info) | 书目、作者和目录页 | 离线样本，待核验适用地区与权利 |
| [fig](https://docs.figshare.com/) | 记录 ID、标题及公开详情页 | 东京可搜 |
| [arxiv](https://info.arxiv.org/help/rss.html) | 订阅标题、论文摘要链接 | 东京可搜，国内超时 |
| [knaben](https://knaben.org/api/v2/) | browse 的哈希、标题与来源，真实磁力候选走暂存 | 仅样本。目录与实时检索分别授权，不能把清单 Q 当作批量许可 |

## 增量目录、机构和外部检索

* 沿用 [Gutenberg](https://www.gutenberg.org/ebooks/offline_catalogs.html) CSV、[Homebrew](https://formulae.brew.sh/docs/api/) Formula 与 Cask、[Academic Torrents](https://dev.academictorrents.com/docs/searching.html) 公开 BT 目录。Academic 校验详情地址与哈希一致再送审，但不赋予原生 DHT 验证标签。
* [DataCite](https://support.datacite.org/docs/api-queries) 取 client-id，[OpenAlex](https://docs.openalex.org/how-to-use-the-api/rate-limits-and-authentication) 取 locations.source.id 已有映射，每批最多 10 个机构，启用时一个轮次发一个分页请求。[Crossref](https://www.crossref.org/documentation/retrieve-metadata/rest-api/) 只同步近期切片。在线测试以公开端点当次响应为准，未给未知实例创建账户或注入密钥。详细映射见 [inventory.tsv](../../internal/metadata/inventory.tsv)。
* 新增 [BitSearch](https://bitsearch.eu/api) 和 [Knaben](https://knaben.org/api/v2/) 关键词路径，单页上限 50。查询仅限主动提交及已授权引擎，敏感输入本机处理。BitSearch 使用服务器变量 LR_BITSEARCH_API_KEY，数据库每天最多 200 次或有密钥时 1,000 次，余量为零时停止。不同部署不共享额度，不能直接在多机重复使用同一配额。没有实网验证这两路，也没有打开开关。原有 Torznab、Archive、Japan Search、GitHub Releases 等能力依各机配置，不能把有代码视作已运行。
* [BEP 51](https://www.bittorrent.org/beps/bep_0051.html) 用于采样哈希，[BEP 9](https://www.bittorrent.org/beps/bep_0009.html) 用于交换元数据。只取元数据，v1 原始 info 字节需通过校验。网页磁力、聚合接口与可选 bitmagnet 不计入原生校验数。纯 v2 未实现独立发现和完整校验，混合项只按可信关联处理。
* 付费、封禁、待授权和未知权利的来源不因登记而自动启用。对 P/V/X 记录的既有站点匹配应由管理员单独复核。新增的登记不会覆盖原有配置，也不会代替使用者对本地数据的许可判断。

## 可选源代码默认值

每轮取一页，间隔单位为秒。

| 来源 | 间隔 | 固定入口 |
| --- | ---: | --- |
| knaben | 14400 | [入口](https://api.knaben.org/v2/browse) |
| fossbt | 7200 | [入口](https://fosstorrents.com/feed/rss.xml) |
| openlib | 86400 | [入口](https://openlibrary.org/subjects/open_source_software.json?limit=50) |
| gitlab | 7200 | [入口](https://gitlab.com/api/v4/projects?visibility=public&simple=true&per_page=50&order_by=last_activity_at) |
| codeberg | 14400 | [入口](https://codeberg.org/api/v1/repos/search?limit=30&sort=updated) |
| npm | 21600 | [入口](https://registry.npmjs.org/npm/latest) |
| crates | 7200 | [入口](https://crates.io/api/v1/crates?per_page=50&sort=recent-updates) |
| zen | 14400 | [入口](https://zenodo.org/api/records?size=25&sort=mostrecent&access_status=open) |
| commons | 7200 | [入口](https://commons.wikimedia.org/w/api.php?action=query&list=allimages&aisort=timestamp&aidir=older&ailimit=50&format=json) |
| mods | 7200 | [入口](https://api.modrinth.com/v2/search?index=newest&limit=50) |
| librivox | 21600 | [入口](https://librivox.org/api/feed/audiobooks/?format=json&limit=50) |
| ruby | 7200 | [入口](https://rubygems.org/api/v1/activity/latest.json) |
| pub | 14400 | [入口](https://pub.dev/api/packages) |
| winget | 14400 | [入口](https://api.github.com/repos/microsoft/winget-pkgs/commits?per_page=50) |
| fdroid | 43200 | [入口](https://f-droid.org/feed.xml) |
| fig | 14400 | [入口](https://api.figshare.com/v2/articles?page_size=50&order=published_date&order_direction=desc) |
| arxiv | 21600 | [入口](https://rss.arxiv.org/rss/cs.IR) |
