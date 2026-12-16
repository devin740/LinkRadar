# Search coverage · 搜索与采集能力

Local development build based on `750cd4c`, 2026-12-17. Web UI languages are English, simplified and traditional Chinese, Japanese, Korean, German, French, Spanish, Italian, Brazilian Portuguese, Russian and Thai. Origin replay covers English, Chinese, Japanese, Korean, German, Russian and Spanish. No live service level or worldwide coverage is claimed.

Online results use this search's evidence only. Catalog references have their own section. Exact shares and hashes stay local. The local index supplies page addresses for live verification. Library results appear only on explicit local searches or after a worker-confirmed outage. Browsing the library, the read-only JSON API and MCP do not run a live search.

**English example** · In Admin → Collection, review the disclosure, allow external keyword searches and enable GitHub Releases. Search for `ripgrep windows x86_64`. The fixed replay keeps the Windows x64 asset and excludes ARM and macOS. A repository reference alone is not a download. Live responses and actual availability remain unverified.

**日本語の例** · 管理画面の収集設定で送信内容を確認し、外部検索へのキーワード送信を許可して Japan Search を有効にし、「吾輩は猫である」を検索します。固定データのテストでは書誌情報を参考資料に表示し、ダウンロードリンクを作りません。実際の API 応答と利用条件は公開前に再確認が必要です。

## 本机接入

[原站复查](native-discovery.md)默认启用。外部关键词检索默认关闭，管理员在采集设置检查发送说明后开启总开关，核对已选来源再保存。普通检索和后台关键词采集共用允许名单。旧来源的开关、冷却、暂停、人工审核、隐藏成人内容和检查设置继续生效。新安装无需额外搜索服务。来源全关、没有适用来源或冷却时应检查来源设置。不会自动开启新服务补数。

实例直连或经过自设代理，来源能看到出口 IP、请求路径和语言头。按下表发送字段。排除词、完整分享、哈希、浏览器会话和用户账号不进入关键词请求。不调用翻译服务，不向 LinkRadar 官方发送行为日志、库或查询。公开记录的原始站点、观察时间、标题及实际链接由实例保存，书目和项目主页仅作参考。使用前必须逐站核对授权、存储期限、署名、请求额度和当地可用性。代码内的请求上限不能代替站方许可。

|来源与入口|适用范围和发送内容|本机记录及限制|每轮搜索适配器请求上限|
|---|---|---|---|
|[LinkRadar 原站复查](native-discovery.md)|默认启用。按本机词项选定已抓取的公开 HTTPS 页面，回访原路径，不附加搜索词和偏好语种|每变体最多 8 页、每站 2 页。当次原站证据参与检索，旧记录仅用于定位页面|16（含站点规则与附件探测预算）|
|[GitHub 仓库检索](https://docs.github.com/en/rest/search/search) 和 [Releases](https://docs.github.com/en/rest/releases/releases)|软件和代码，发送正向项目词、仓库路径，核对版本、系统、架构|仓库页独立展示，资产保留发布和资产标识及真实地址。此路径的本机小时计数达到 16 后停止后台占用，48 后停止交互调用|4|
|[Japan Search](https://jpsearch.go.jp/static/developer/webapi/ja.html)|日文书目与作者，正向词或日文别名，条数，固定日语|参考标题、原站记录、可用的权利信息，仅书目。未实现从此接口下载文件|3|
|[WebTorrent](https://webtorrent.io/free-torrents)|小型开放视频目录，请求固定页面，本机匹配|保留来源及实际磁力或种子文件，按哈希或文件身份去重|1|
|[Ubuntu](https://ubuntu.com/download/alternative-downloads)|系统镜像，根据版本、架构选定发布目录，非任意站点|镜像和种子文件与介绍页区分。没有合适架构时留空|2|
|[Internet Archive](https://archive.org/advancedsearch.php)|通用补充。正向标题词、语言、许可与媒体过滤、记录标识|每次查询最多核对两份清单，只收认可的 CC 或公有领域标记下的原始公开文件。受限或字段缺失时保守跳过|6|
|[自建 SearXNG](https://docs.searxng.org/dev/search_api.html)|可选。发送正向词或本机别名、语言、JSON 格式与选定上游。上游也会收到查询|仅处理允许的公开站点，最多复核两页，必须另有实际链接。未配置或返回非 JSON 不算成功|3|
|原有网盘与磁力适配器|沿用已启用的搜索来源，正向关键词、适用变体、必要的公开详情路径|从返回的当前页面提取分享、磁力等。受限、超时或页面结构变化单独处理|每个最多 12|

首批最多 4 个来源，不足 5 条可见资源时在剩余时间内补充最多 5 个来源。交互任务每次执行的适配器请求合计上限 42，后台每词 24，包含所有变体。robots 查询、重试任务和其他采集通道需另计。新增来源请求间隔至少一秒，发布接口至少 2.1 秒。保留网络边界、原有响应上限、退避及冷却。本机以采集统计追踪产出，故障时检查来源和出口状态，不以空结果推断断网。

自建服务在 Web 和 Worker 使用相同的 `LR_SEARXNG_URL`、`LR_SEARXNG_ENGINES`、`LR_SEARXNG_HOSTS`。依次填写精确的 HTTPS 地址（路径 `/search`，无凭证、查询串和片段）、逗号分隔的上游和允许的结果主机名。主机逐项精确匹配，不支持通配。先在自建端启用 JSON 并限制上游。此实现不额外放行私网，结果复核独立执行公网检查。示例见 [环境变量](../../.env.example)。

## 后台与只读索引

- [内置词包 v1](../../internal/worker/topics.json) 分语种与类别，覆盖通用、中文、日文、英文等。管理员可设置优先语言及人工词。按语言轮换，保留探索机会，上一完整 UTC 周的新增有效链接、失效、重复与耗时只影响后台优先级。旧包词仍保留，领取时按版本限制。热词仍受原设置控制。
- 站点爬取、订阅、站点地图和 GitHub 采集继续走原调度。GitHub 仓库采集和 Releases 均开启时每次最多追踪一个候选仓库，取近期发布记录中的首个稳定版本，最多八个资产，成功提交后更新游标。不会补齐全部历史版本。
- [青空文庫](https://www.aozora.gr.jp/index_pages/person_all.html) 与 [Project Gutenberg](https://www.gutenberg.org/ebooks/offline_catalogs.html) 由管理员准备授权 CSV，转为 UTF-8 后只读挂载到 Worker 容器的 `LR_BOOK_CATALOG_DIR`。文件名 `aozora.csv` 和 `gutenberg.csv`，单文件至多 128 MiB。前者读取作品ID、作品名、姓、名、作品名読み、作品著作権フラグ、図書カードURL，后者读取 Text#、Title、Authors。随关键词采集读取，按文件修改时间及长度跳过未变化目录。仅作离线参考，不跟随 CSV 下载作品。不开启自动发布时参考记录不公开。
- 原生 DHT 需单独启用，只交换元数据，未因国际化自动开启。参考 [bitmagnet 分类器](https://bitmagnet.io/guides/classifier.html) 的文件占比思路和[重新分类流程](https://bitmagnet.io/guides/reprocess-reclassify.html)，沿用本项目规则。先统计已校验的整份清单，再截取 100 条文件预览。空文件不影响权重，忽略字幕等附属文件，仍可从明确的字幕文件名记录字幕语言。后续重新分类复用保存的统计，遵循人工锁。旧记录若只有截断预览，重新取得元数据后才具备完整统计。哈希验证不能证明仍有可下载的对端。DHT 不接受关键词，不计入在线命中。
- 贡献来源包时附授权与署名范围、字段、预算、失效行为、脱敏回放和缓存策略。词包只读取内嵌 JSON 并检查字段、语言、类别、重复和敏感词。没有远程脚本下载或执行入口。新适配器仍需代码审查。

## 识别、检查和待评估来源

|对象|识别与去重|可用性判断|
|---|---|---|
|Google Drive、Dropbox、OneDrive、MEGA|按平台分享标识，保留所需 resourcekey、rlkey、authkey 或片段密钥。禁止把带密钥的 URL 写入报告|只做合成样本验证。缺乏可靠依据的检查保留未支持或未知状态。需要授权样本再判断真实登录、过期和限制行为|
|磁力、ed2k、直链、种子文件|沿用现有解析与平台身份，磁力 BTIH 与 .torrent 地址分开|不把磁力出现、种子元数据或网页 HTTP 200 当成内容可访问|
|可信 PDF、CSV、XLSX 或无后缀附件|仅从限定发布方的结构化同主机 HTTPS 记录提取，每页最多两次探测|复核类型、文件名和短响应内容，跳过登录页、错误页、签名 URL 等。通用网页队列不抓取任意文件|
|只读 JSON API、MCP|基于当前实例索引和现有权限|不外发，不可以用作实时检索指标|

[Commons 的文件信息](https://www.mediawiki.org/wiki/API:Imageinfo) 需要逐文件校对署名、许可和原始文件地址。[Zenodo](https://developers.zenodo.org/) 需要区分开放记录与受限文件、版本和额度。当前只支持有限的网页结构化附件，未接这两个检索 API。[Brave Search](https://brave.com/search/api/) 未接入自动持久化链路。上述事项均待确认实际授权后再测。
