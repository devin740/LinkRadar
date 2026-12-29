# 采集来源与搜索范围

新安装启用网站发现、资源采集和 GitHub 三个来源。网站发现和资源采集共用内置入口，实际数量见后台种子列表。同一站点的不同架构、目录和分页各算一个入口。它们在后台更新本地索引，用户搜索默认只查本地。自主爬虫、联网搜索、后台关键词采集、DHT 默认关闭。自托管实例使用本机资源库，不向中心服务器同步。

| 项目 | 检查页面 | 允许收录的内容 | 官方说明 |
| --- | --- | --- | --- |
| Python | [源码发行页](https://www.python.org/downloads/source/) | 同域 `/ftp/python/` 下带版本号的源码包 | [授权与声明](https://docs.python.org/3/license.html) |
| curl | [下载页](https://curl.se/download.html) | 同域 `/download/` 中的正式版本归档 | [许可文本](https://curl.se/docs/copyright.html) |
| SQLite | [下载页](https://www.sqlite.org/download.html) | 同域按年份发布的源码、工具包 | [权利说明](https://www.sqlite.org/copyright.html) |
| 系统镜像 | [Ubuntu](https://releases.ubuntu.com/)、[Debian](https://cdimage.debian.org/debian-cd/current/)、[Fedora](https://fedoraproject.org/releases.json)、[Alpine](https://dl-cdn.alpinelinux.org/alpine/latest-stable/releases/)、[Arch](https://geo.mirror.pkgbuild.com/iso/latest/)、[FreeBSD](https://download.freebsd.org/releases/ISO-IMAGES/)、[OpenBSD](https://cdn.openbsd.org/pub/OpenBSD/) | 发行目录中的 ISO | [Debian 软件包分区说明](https://www.debian.org/doc/debian-policy/ch-archive.html) |
| 开发工具和源码 | [Go](https://go.dev/dl/)、[Linux](https://cdn.kernel.org/pub/linux/kernel/v6.x/)、[FFmpeg](https://ffmpeg.org/releases/)、[GNU](https://ftp.gnu.org/gnu/) | 稳定版工具链、版本化源码归档 | [GNU 软件](https://www.gnu.org/software/) |
| R 包 | [CRAN](https://cran.r-project.org/src/contrib/) | 发布清单内符合许可、包名、版本规则的源码包 | [许可说明](https://cran.r-project.org/web/licenses/) |
| 文档与教材 | [RFC Editor](https://www.rfc-editor.org/rfc-index.txt)、[OpenStax](https://openstax.org/) | 明确列有 PDF 的技术文档、已发布的教材 | [OpenStax 许可说明](https://openstax.org/license) |
| 课程 | [MIT OpenCourseWare](https://ocw.mit.edu/) | 仅限课程下载区的整课压缩包，保留课程页链接 | [使用条款](https://ocw.mit.edu/pages/privacy-and-terms-of-use/) |
| 地图数据 | [Natural Earth](https://www.naturalearthdata.com/downloads/) | 三档比例尺的文化和自然地理矢量数据 | [公有领域声明](https://www.naturalearthdata.com/about/terms-of-use/) |
| 游戏与音乐 | [0 A.D.](https://releases.wildfiregames.com/) | 官方游戏发行包和项目音乐目录中的 Ogg 音轨 | [原声带许可](https://play0ad.com/media/music/) |
| 电影 | [Blender Foundation](https://www.blender.org/about/projects/) | 指定目录下的 Elephants Dream、Sintel 和 Big Buck Bunny 发行文件 | [Elephants Dream](https://orange.blender.org/page/2/)、[Sintel](https://durian.blender.org/about/) |
| 桌面软件 | [Edge](https://www.microsoft.com/edge/business/download)、[VS Code](https://code.visualstudio.com/download)、[Sysinternals](https://live.sysinternals.com/)、[7-Zip](https://www.7-zip.org/download.html)、[OBS](https://obsproject.com/download)、[PuTTY](https://www.chiark.greenend.org.uk/~sgtatham/putty/latest.html)、[SumatraPDF](https://www.sumatrapdfreader.org/download-free-pdf-viewer)、[VLC](https://www.videolan.org/vlc/) | 匹配官方产品和发布路径的公开下载链接，含免费闭源软件 | [VS Code 产品许可](https://code.visualstudio.com/license) |
| 电子书 | [Project Gutenberg](https://www.gutenberg.org/ebooks/offline_catalogs.html) | 批量读取书目，链接到每本书的官方页面，由读者选择格式 | [链接要求](https://www.gutenberg.org/policy/linking.html) |
| 离线知识库 | [Kiwix](https://browse.library.kiwix.org/) | 12 个指定目录中的 ZIM 包，含维基百科、维基文库、PhET、freeCodeCamp 和 TED。多语种合集标注为多语种，按原站条款使用 | [TED 使用条款](https://www.ted.com/about/our-organization/our-policies-terms/ted-talks-usage-policy) |
| 影片 | [Prelinger Archives](https://archive.org/details/prelinger) | 目录前四页中带公有领域或 CC0 标记的影片条目，保留原站详情页 | [公有领域标记](https://creativecommons.org/publicdomain/mark/1.0/) |
| 音乐 | [Incompetech](https://incompetech.com/music/royalty-free/) | 保留曲名、创作者与许可信息 | [署名要求](https://incompetech.com/music/royalty-free/licenses/) |
| 游戏 | [ScummVM](https://www.scummvm.org/games/)、[Freeciv](https://www.freeciv.org/download.html)、[SuperTuxKart](https://supertuxkart.net/Download)、[Luanti](https://content.luanti.org/) | 项目官方发布包、授权免费游戏和符合许可条件的游戏条目 | [ScummVM 免费游戏及各自条款](https://www.scummvm.org/games/) |
| 中文典籍与日文书籍 | [CBETA](https://cbdata.dila.edu.tw/stable/static_pages/download_ebooks)、[青空文庫](https://www.aozora.gr.jp/index_pages/list_person_all.html) | 汉文电子佛典 EPUB，日文书只取书目中著作权标志为「なし」的原站文本包 | 参见各站作品说明 |
| 多语种读物与有声书 | [Storybooks Canada](https://www.storybookscanada.ca/downloads/)、[LibriVox](https://librivox.org/api/info/) | 分语种故事 PDF 和提供整本下载的有声书详情页 | 参见各作品署名和使用条款 |
| 报告与技术文档 | [世界银行](https://documents.worldbank.org/en/publication/documents-reports/api)、[Python](https://docs.python.org/zh-cn/3/archives/) | 官方 PDF 与离线 HTML 文档，按发布语言标记 | 参见文档说明 |
| 免费 PC 游戏 | [Steam 免费游玩目录](https://store.steampowered.com/genre/Free%20to%20Play/) | 按应用 ID 收录官方商店页，优先处理支持简体中文的游戏。过滤收费、试玩和附加内容，保留联机等标签 | 价格、区服及账号要求以商店当前说明为准 |
| 安卓应用和游戏 | [F-Droid](https://f-droid.org/) | 官方仓库推荐版本的 APK，按应用类别区分游戏 | [仓库接口](https://fdroid.gitlab.io/jekyll-fdroid/docs/All_our_APIs/) |
| 语料和离线资料 | [Tatoeba](https://downloads.tatoeba.org/exports/)、[ManyThings](https://www.manythings.org/anki/)、[Wikimedia](https://dumps.wikimedia.org/)、[Kiwix](https://browse.library.kiwix.org/) | 按语言选取例句、双语语料、条目归档，增加地图、维修手册和少儿百科等离线资料 | 参见各集合的许可和署名要求 |
| 公共数据 | [香港](https://data.gov.hk/)、[澳大利亚](https://data.gov.au/)、[拉脱维亚](https://data.gov.lv/) | 通过官方目录索引含资源的公开数据集详情页，保留许可标记，界面语言不作为文件语言 | 参见各数据集的许可和门户条款 |

仅索引发布方公开提供的元数据和下载入口。免费访问的作品可能仍受版权保护，复制、再发布或商用前请查看原站具体条款。

### 更新和统计

在「来源」中可以把域名、资源状态和来源组合筛选。例如选「用户添加」和「暂无资源」即可检查自定义网站。系统按发现链接的页面域名统计有活动链接的已发布资源。同一资源在同一网站只计一次。尚未抓取、只登记了网址或未提取到合适链接的网站都会出现在「暂无资源」中，可以结合采集状态判断原因。发布接口和原文网站不同时，资源归在原文网站下。

来源可按「资源目录」「仅检查首页」「用户添加」筛选，再与资源状态或域名组合使用。「仅检查首页」表示没有专用目录解析器。首页允许一次同源 HTTPS 语言页或索引页跳转，目标路径仍须通过 robots.txt 检查。首页没有合适的公开下载链接，不代表全站没有资源。「资源目录」按指定规则读取列表或接口。若接口已发现条目，来源表会提示实际计数的发布域名。robots.txt 读取失败会按退避计划重试，区别于网站明确禁止抓取。

状态页的 DHT 统计按已结束的采集轮次计算。采样数可能包含重复哈希，验证数指通过校验的元数据，新增数指新入库的磁力链接。验证元数据不能保证文件可下载，也不能确定作品授权。


网站目录和资源采集共同遵守 robots.txt、排除域名和主机访问间隔。两者分开排队。内置资源目录优先处理所选资源语言的版本，同时给其他语言保留轮转机会。网络超时或服务端临时故障会让同一主机的联网分页一起退避，已缓存的清单可以继续处理。

香港开放数据使用[官方 CKAN 接口](https://data.gov.hk/en/help/ckan-api-development-guide)。爬虫通过 `package_list` 读取编号，再用 `package_show` 逐条核对详情，同一站点每轮最多读取一页。列表和详情的复查间隔分别为 24 小时和 14 天。只收录含有效资源的公开数据集。文件语言以发布方的标注为准，不能从中文标题推断。

古腾堡书目在本地预读首选语言条目，同时保留完整顺序扫描的进度。待入库队列清空后，缓存书目的普通批次从 240 条增至 480 条。

### 网站与爬虫

后台的查找框同时搜索「采集设置」和「系统设置」。输入“不限跳数”“磁盘预留”等关键词，按方向键选择，回车直接展开对应选项。带箭头的结果会打开另一个设置页。切换同页分区会保留草稿，带“未保存”的卡片需要单独保存。界面语言与恢复默认会重新载入页面，DHT 开关单独生效。

在「网站与爬虫」选择种子和发现范围，在「开源项目」设置 GitHub 网页线索与发布版本，在「搜索与关键词」配置引擎和定时搜索，在「来源与导入」管理订阅和站点来源。全局暂停、CPU 使用目标和发布策略位于「系统设置 → 语言与采集」。磁盘空间和清理周期位于「统计与存储」。

管理入口为 `/admin/collect#seeds`。在“添加网站”或自定义网址框中每行粘贴一个公开网址，最多 2,000 个不同网址。前者追加，后者编辑整份列表。遇到错误行，整批不写入。种子修改不会重新启用暂停的任务。内置入口只需开关一次，升级前两个开关不一致时可保留原设置。

| 来源 | 采集范围 |
| --- | --- |
| [臺大开放课程](https://ocw.aca.ntu.edu.tw/courses)、[清华开放课程](https://ocw.nthu.edu.tw/courses) | 官方课程页面。跳过预告和站外跳转 |
| [国家统计局](https://www.stats.gov.cn/sj/ndsj/)、[中国政府网](https://www.gov.cn/zhengce/baipishu/)、[国博](https://www.chnmuseum.cn/shxg/zlxz/)、[香港年报](https://www.yearbook.gov.hk/) | 中文年鉴、公报、白皮书、报告和年报章节 |
| [DOAJ](https://doaj.org/)、[JMLR](https://www.jmlr.org/) | DOAJ 搜索接口每页 50 条，最多访问前 20 页。仅收录标为单一中文出版语言、同时列出全文链接和 DOI 的期刊论文，入口使用 DOI。语言来自期刊元数据，未逐篇核实全文语种。JMLR 要求同一论文有对应 PDF |
| [交通运输部](https://www.mot.gov.cn/shuju/)、[自然科学基金委](https://www.nsfc.gov.cn/)、[RawTherapee](https://rawtherapee.com/) | 统计公报、年度申请规定、官方 macOS 软件包 |
| [动手学深度学习](https://zh.d2l.ai/)、Debian、GIMP、PostgreSQL、W3C | 出版者提供的教材、文档和技术标准 |
| [Flathub](https://dl.flathub.org/repo/appstream/x86_64/appstream.xml.gz) | 稳定桌面应用、游戏。按软件许可证标识筛选，指向官方 flatpakref。依据 AppStream 报告的翻译覆盖率（至少 80%）标注界面语言 |
| [政府資料開放平臺](https://data.gov.tw/m2m) | 从全量目录中筛选免费、许可在允许列表中、带 HTTPS 下载地址及支持格式的文件数据，链接到官方详情页。只在标题和主要字段均含汉字时标记中文，不存联系人信息 |
| [教育部國語辭典](https://dict.revised.moe.edu.tw/qa.jsp) | 4 部词典的官方文字资料，选择最新日期的 ZIP，保留许可信息 |
| [Blender 手册](https://docs.blender.org/manual/zh-hans/latest/) | 根据各语言站点的下载入口识别 EPUB 与离线 HTML，仅接收官方相对路径 |
| [Open Yale Courses](https://oyc.yale.edu/courses) 和 [Standard Ebooks](https://standardebooks.org/ebooks) | 课程页与电子书详情页，保留发布方下载入口 |
| [Blender](https://download.blender.org/demo/movies/) | 指定公开影片目录与文件名 |
| [Hello 算法](https://github.com/krahets/hello-algo/releases)、[动手学深度学习](https://github.com/d2l-ai/d2l-zh/releases)、[LocalSend](https://github.com/localsend/localsend/releases) 等 | 指定官方仓库的最新稳定版附件，跳过调试包和校验文件。仓库见 `internal/crawler/free_catalogues.go` |

Go SDK 只采集当前稳定版。软件默认按产品轮流展示，按时间浏览和搜索仍可访问已入库的历史构建。


`internal/crawler/directory_seeds.txt` 随程序嵌入。当前 474 个首页、474 个 HostKey。保留先前 65 个目录入口，从 26c0596 的 `domains.txt` 筛取 60 个政府、教育、统计和公共数据入口，从 `learning.txt` 选 3 个维基教育项目，其余 346 个按机构和官网补充，覆盖中英日韩、德法西葡俄等语言。原清单不参与构建。普通首页仅匹配同源且明确标注免费或开放许可的下载链接，许可需按具体资源另行核对。

维护清单时核对官方归属和首页，去掉跟踪参数、下载页和不明跳转，每行一个公开根地址。按 HostKey 去重，运行 `TestDefaultInventory` 和[真实采集测试](DISCOVERY.md)，再更新本页数量。管理员私有网址一律通过后台保存到本机。

### 自主爬虫

在「采集设置」的「网站与爬虫 → 自主爬虫」中操作，地址为 `/admin/collect#automatic`。升级时保留原有采集方式。管理员可以单独设置以下选项。

1. **自动发现并采集新网站**。启用网站发现、跨域发现和资源爬虫，并允许提取资源。可以从已有网站开始，也可以在「种子网站」粘贴获准采集的起点。已有网站仍要通过目录检查。自动发现的站点保留来源，不会填满自定义种子列表。
2. **持续跨站发现**。默认使用「网站发现」的跨站深度。开启后，从网页内页找到的新站可以反复成为下一轮起点。每站页数、站内深度、域名排除、访问间隔和队列上限仍有效。每轮新探索网站默认上限为 24，可设置 1 至 96。队列中尚未完成的页面会继续处理。
3. **自动发布**。自主爬虫发现的新资源默认进入 `/admin/resources?status=pending`。向已有资源补充的链接先隐藏。请先确认采集和发布权限。即使开启自动发布，全局和资源采集的审核规则仍有效。网站的目录可见性和 GitHub 项目核验由各自的来源控制。
4. **暂停**。关闭自主爬虫后，暂停自动资源队列并保留已收录内容。自定义网址、内置目录、常规网站发现和 GitHub 仍按原有设置运行。要暂停所有采集，在后台使用全局暂停。DHT 需要另行选择和启用。

例如，种子 A 的首页链接到 B。网站发现先检查 B 的公开首页，检查通过后自主爬虫优先查看下载、发布或资源目录等页面，同时抽查没有明显信号的站点。若 B 的内页出现 C、站内资源链接和 GitHub 仓库地址，C 的首页会进入待检查队列，资源经去重入库，仓库按 GitHub 来源设置进入核验队列。跨站只交接网站根地址，不携带查询参数。自动探查使用公开网络，遵守 robots.txt、noindex 和 nofollow，不为新站自动建立订阅或启用浏览器脚本渲染。

### 资源权限

在 `/admin/collect#crawler` 调整资源采集选项，可启用仅浏览、直链目录限制、入库前审核。路径示例为 `https://example.org/download/`，跨主机须另行授权。开启路径限制时跳过无对应目录的分享链接。审核模式将新增资源送审，已有资源新增的链接先隐藏。历史可见性另在资源管理中复核。RSS、联网搜索和 DHT 按各自来源配置管理。

以下规则适用于内置资源目录。每轮最多访问 15 个不同主机，每个主机最多处理一个目录，最多 5 个并发任务。内置目录使用指定 HTTPS 地址与路径规则，禁止跟随任意外链。目录访问失败会逐步延长重试间隔。一般页面每 12 小时刷新，部分大型清单每日刷新，单门课程每 14 天复查。大型清单按批次写入，进度随入库队列一同提交。缓存中的后续批次不重复计算页面请求。网站数量按站点去重，抓取队列包括待访问的网站首页、官方目录和管理员添加的页面。

代码页和开源软件页采集公开仓库及其发行信息，不再要求许可证属于特定名单。项目如有声明则保留其许可信息，使用前请查看[许可说明](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/licensing-a-repository)。新安装默认启用，已安装实例保留管理员开关，停用后再次执行迁移不会自动打开。网站采集和 GitHub 采集可在后台分别关闭。

首页分列已发布资源数与开源项目数。24 小时新增、趋势图和运行状态的合计包含两类内容。代码按首次收录时间计入新增，开源软件页展示同一项目时不重复计数。网站独立计数。统计中的语言是内容语言，编程语言不参与推断。

软件页按平台展示安装包，含 Linux 软件。文件页单列系统镜像、源码包和其他二进制归档。扩展名需结合发布目录、文件名与平台标记判断，课程压缩包、游戏发行包按原用途归类。

索引只保存元数据和链接。公开可访问并不代表可以任意转载、商用或分发。使用具体文件前应核对该版本的许可、署名要求和适用条款。部分课程和教材限制商业使用。链接检查只代表已检查部分的访问结果，未检查、重定向和受限的链接都不能由收录量推断可用性。

## 按需添加

在管理员的 **采集设置** 中分开管理以下选项。

* **种子网站**。在 `/admin/collect#seeds` 逐行粘贴已获准抓取的网址。保存会替换现有自定义列表。保留内置来源时，官方目录仍按上述规则更新。自动识别的订阅需要单独启用。
* **搜索来源**。在 `/admin/collect#engines` 添加 HTML 搜索模板，例如 `https://example.org/search?q={q}`。仅填域名时按 `?s={q}` 查询。保存后确认所选引擎并开启联网搜索。只有选择联网搜索才会外发查询，后台关键词采集另有开关。通用模板读取匹配的公开结果和少量同站详情，不保证兼容登录、验证码或专用接口。
* **专用采集配置**。在 `/admin/collect#import-collectors` 导入受支持的逐行 JSON 配置，可先保持停用，再到站点来源逐个审核。已存在的 ID 保持现状。
* **DHT 网络发现**。首次访问先选择语言，再在向导内直接切换 DHT。保持当前状态无需登录。修改实例开关时，未登录的管理员可在向导内验证身份。可用 `/?guide=welcome` 重看完整向导，或用 `/?guide=sources` 直达第二步，之后可在 `/admin/collect#sites` 更改。开启后会向网络节点暴露公网 IP。部署时可用 `LR_NATIVE_DHT=false` 禁止该功能。留空时由管理员控制。普通访问者切换语言不会改变服务端采集权限。

### 可选的 PanSou 原帖搜索

管理员可以在「采集设置 → 搜索与关键词 → 在线搜索来源」添加自己的公开 HTTPS 接口和一个获准检索的公开频道。每行一个频道，名称不带 @。下面是格式示例。

```text
pansou https://search.example.org/api/search MyChannel
```

未配置时不会请求 PanSou。使用[公开的搜索协议](https://github.com/fish2018/pansou)，只支持无需额外凭据的接口，拒绝内网地址和跳转。开启联网搜索并启用来源后，访客的联网查询会发送给该服务。仅请求指定频道的消息，按频道和消息编号生成原帖地址。标题和原帖地址作为搜索任务的参考结果保存，不导入附件、网盘或磁力链接，也不参与后台关键词采集。管理员需自行核实频道授权和服务的数据处理方式。

## 从旧版本升级

从迁移 0058 之前的版本升级时，先停止旧版采集进程，再执行迁移。旧索引、用户账号和历史记录保留，旧采集配置停用，原自定义种子从活动列表移出，联网搜索和 DHT 关闭。管理员需重新确认来源。旧数据仍可能显示在结果中，公开访问前请自行审核。

新增内置项目时应同时检查授权、发布页、文件路径规则和测试样例。用户提供的来源清单不要提交到仓库或打包到镜像。


## 文档中的论文和报告

arXiv 与 Europe PMC 最新列表每 6 小时复查，Europe PMC 历史查询每 14 天复查。历史目录集中更新时，每小时新增量会出现峰值。重复项会跳过，来源运行记录中可查看跳过数。

[Unicode 字符数据库](https://www.unicode.org/Public/UCD/latest/ucd/)和[字符安全数据](https://www.unicode.org/Public/security/latest/)仅识别官方目录中指定名称的压缩包，分类为数据集。


迁移 0068 后，文档页的「论文」入口沿用 `/c/paper`，报告可在 `/c/report` 浏览。迁移会保留手动锁定的分类。新增学术网站种子用于发现站点，只有下列专用解析器会按论文目录批量收录。条目链接到原站，LinkRadar 不托管全文。

| 来源 | 范围与更新 |
| --- | --- |
| [arXiv](https://rss.arxiv.org/rss/cs.AI) | 多学科 RSS 公告，按不带版本号的摘要页去重。包含未经同行评审的预印本。 |
| [Europe PMC](https://www.ebi.ac.uk/europepmc/webservices/rest/) | 同时要求开放获取、平台收录全文、有 PDF。按 11 种语言查询，中文从 1990 年起按年补录，每次查询最多 1,000 条，其他语言从 2019 年起每次最多 500 条。 |
| [HAL](https://api.archives-ouvertes.fr/) | 限有文件的期刊论文，读取最新提交及分语言目录，每种语言最多 500 条。 |
| [ACL Anthology](https://aclanthology.org/venues/acl/) | 从会议目录发现论文集，校验条目编号与 PDF 对应关系。 |
| [PMLR](https://proceedings.mlr.press/) | 从卷目录发现论文集，读取提供 PDF 的论文详情页。 |

采集器按站点限速，遵守 robots 规则。论文集卷页每 14 天复查，其余未单列的论文索引每日复查。语言以出版方元数据为准，中文论文可能使用英文题名。目录受站点可用性、采集预算和分页上限影响，不能作为完整的学术数据库使用。
