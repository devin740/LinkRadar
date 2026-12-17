# 国际化搜索开发与验收

当前自建索引、来源覆盖和双机实测见[元数据索引](metadata-index.md)。性能保护和联网检索见[在线检索与运行保护](live-search.md)。首次安装、采集及迁移见[目录与安装](catalog-and-setup.md)。下文保留各阶段的历史行为。

本轮以 2026-12-16 的 `750cd4ce989d00e74a6d3ec4bbf89eda5ec2da87` 为基线。仓库包含 Go、PostgreSQL 和 Web，未发现 Wails 或桌面客户端。补充需求到达时已有本轮语言相关的未提交改动，已单独备份，未重置工作区。仓库及父目录未发现额外 AGENTS.md。基线最后一个迁移是 0027。

## 第一阶段

```sh
# 在临时目录回放干净基线，TEST_DATABASE_URL 指向独立 PostgreSQL 17
git archive HEAD | tar -xf - -C "$base"
(cd "$base" && go test -count=1 ./...)
psql "$TEST_DATABASE_URL" -Xv ON_ERROR_STOP=1 -f docs/international-search/baseline.sql
sed 's/^SELECT /EXPLAIN (ANALYZE, BUFFERS) SELECT /' docs/international-search/baseline.sql | psql "$TEST_DATABASE_URL" -Xv ON_ERROR_STOP=1
go test -count=1 ./internal/{worker,netsearch,acceptance}
```

原版 18 个 Go 测试包通过。三条 SQL 在隔离库通过，执行时间分别为 0.639、0.044、0.154 ms。仅有 7 条测试资源，1 个结束任务及 2 个在线链接，不能据此估算线上延迟。资源按首个来源计一次，页面语种未知为 und。一个链接可由多个引擎贡献，按引擎分组后不能相加。后台轮询与前台都可能写 search-*。已完结任务含故障，found 不代表所有筛选条件下可见的数量。

0028 按 UTC 日、本机来源、目标语种、类别、阶段和样本标志聚合。检查器以平台计数，受限、需要登录、需提取码、未知与明确有效分开。在线按来源提交时的可见资源计，跨来源会重叠。回放只用测试数据库，禁用对外遥测。阶段测试通过，包含 SQL 的测试维度隔离、本地库覆盖攻击、旧租约和原子提交回归。

## 第二阶段 · 请求计划与在线来源

0029 增加计划快照、幂等摘要、命中变体、参考记录和配额。保留原 Engine 接口，Worker 执行前再次检查开关、冷却与任务租约。固定目录及模拟 API 的回放覆盖 I01–I09 的检索部分。执行 `go test -count=1 ./internal/{netsearch,acceptance,fetch,worker}`，修复回放地址校验后四包通过。未以只读接口或在线外网实测替代回放。未验证真实接口字段、线上授权或命中率。

## 第三阶段 · 语言与展示

前台提供独立内容语言选择，自动模式保留原词，短品牌与纯汉字姓名可由界面与本机别名协助路由。显式选择仅在提交时生效，已提交任务读取自己的快照。当前任务的链接按原文、变体、语言、来源、状态及时间稳定排序，重复标题分散。目录引用独立显示，绝不构造下载链接。页面、标题及显式音轨、字幕和文件标签分项记录，证据最多 32 项，未知留空。通用爬虫使用中性请求，0030 只允许复用同一语言策略写入的校验器，动态壳不缓存。执行 `go test -count=1 ./internal/{ingest,crawler,web,acceptance,textsearch,i18n}`，六包通过。真实网站协商、浏览器动态渲染语言一致性仍待测。

## 第四阶段 · 后台与链接

执行 `go test -count=1 ./internal/{crawler,ingest,linkid,linkcheck,worker,web}`、`go test -count=1 ./internal/{netsearch,worker,web,acceptance}`，修正导入语法后通过。0030 按包版本领取 seed，保留人工覆盖、禁用、标题和获准的热词。0031 添加独立的书目表和发布游标。本机 CSV 仅作为离线书目参考，不插入资源链接。回放验证 I10 分享身份和参数、I11 可信附件与错误页、书目重复导入与错误文件、GitHub 资产 ID。未对真实分享作请求。后台只试行来源轮换，短期统计不足以确认长期收益。

## 第五阶段 · 验收结果

配套交付包括[来源能力与接入边界](sources.md)、[共享契约与桌面接入](contract.md)、[官网 12 种语言文案](site-copy.md)、[原有指标查询](baseline.sql)及[新增周统计](measure.sql)。本地分支 main，HEAD 未移动。未推送、部署、创建外部账号、改动生产库或向官方上传用户查询。

### 为什么英文结果偏向中文

在本次补充开发之前，东京旧实例于 2026-12-16 20:11–20:14 JST 用英语界面做过 10 轮关键词查询。使用端口 7373。7 轮完成、3 轮部分完成，890 个查询与结果组合涉及 885 个不同资源 ID。798/890 来自国内网盘，92 个为同一来源的磁力。805/890 的标题含汉字，这一项包括混合标题和日文。语言、平台与来源国家是不同指标。部分词在在线任务为零，分开的本地只读检索却有记录。未把后者计入在线命中。

旧版 59 个采集词中有 52 个含汉字，默认语言头、实时适配器构成和大量标题语言缺失会共同影响候选。37,570 个爬虫入口与 12 个在线引擎负责不同工作，部署在另一地区不会改变检索策略。新版词包有 108 词，其中中文组 56，通用组 15，其他 10 组共 37。数量不代表调度比例。新增 6 个来源均需授权启用，原有实例只升级程序并不会自动开始请求这些来源。用户选择优先于扩充覆盖。

### 固定回放

相同的 [90 例](../../internal/acceptance/international_test.go) 在基线快照和工作区各跑一次。每种语言 5 个只收录另一名称的意图、20 个本地标题和 5 个无答案控制。三个隔离测试库，提交接口 → 真实任务队列和 Worker → PostgreSQL → 任务读取 → 本机 206 文件模拟响应。屏蔽实际外部请求。第一次串行共用一个限流窗口，在第 61 次出现限流，改为每个语种独立初始化，未放宽程序限流。

|查询语言|基线 → 本版，前五相关且模拟检查通过|负例正确|完成但零命中|失败|本机 P50/P95 毫秒，基线 → 本版|
|---|---|---|---|---|---|
|中文|20/25 → 25/25|5/5 → 5/5|10/30 → 5/30|0/30 → 0/30|1.96 / 2.80 → 2.81 / 4.54|
|英语|20/25 → 25/25|5/5 → 5/5|10/30 → 5/30|0/30 → 0/30|2.26 / 3.31 → 2.54 / 4.66|
|日语|20/25 → 25/25|5/5 → 5/5|10/30 → 5/30|0/30 → 0/30|2.80 / 4.82 → 2.43 / 5.12|

基线各有 5 个异名查询未命中，新版在这些固定意图中均通过。均只使用一个模拟来源，最多一条预期答案，未测多来源复杂竞争排序。每种语言成功样本的文件内容语言均未提供，未知分别为 20/20 → 25/25，可判定语言匹配率没有分母。只有文件检查模拟，真实可用率、各来源有效性、实际语言匹配率与后台每百次新增有效链接尚未测得。延迟由提交计至读取及模拟校验完成，只看成功样本。三语 P95 均增加，需用同一批真实来源再评估。

另跑原有 `TestRoundLatency`，每种条件 100 次，合计 345.72 秒。下表为首条证据与任务结束，不包含真人确认。只读本地耗时单列，未充当在线基准。

|本机模拟环境|首条 P50/P95 毫秒|任务结束 P50/P95 毫秒|只读 P50/P95 毫秒|
|---|---|---|---|
|空闲|401.7 / 422.8|800.1 / 822.1|0.83 / 2.01|
|并发写入|400.4 / 421.9|799.2 / 823.8|1.05 / 1.77|
|慢来源|404.6 / 583.5|800.1 / 983.0|0.61 / 1.21|

### 回归对照

|编号|验证内容及测试入口|
|---|---|
|I01–I04|`TestPublisherReplays`、`TestEntityAndProviderBoundaries` 与 `TestReleaseIDs`。英日同一作品、磁力身份、Ubuntu 版本架构、Windows 发布资产|
|I05–I06|同一套发布方样本。日文书目、作者路由与引用分离，未测真实日文服务|
|I07–I09|`TestVariants` 与三语回放。受控变体各自过滤，原文与别名取并集，短语和排除条件只在本机裁决|
|I10–I11|`TestI10AccessKeys`、`TestI10RepeatedShare` 及 crawler、linkcheck、linkid 包。授权参数、重复分享、可信附件、HTML 错误页。未使用真实用户分享|
|I12|`TestLanguageIntentIsolation`。不同身份、同一请求号、不同偏好和冲突隔离，浏览器选择语言不自动外发。未在实体 NAS 上测试|
|I13–I14|`TestI13Throttled`、`TestRounds`、`TestScopeCannotOverrideOnline`。部分成功、零命中、旧库和历史镜像隔离|
|I15|`TestOfflineRecheck`、`TestOfflineReplay` 与 `TestRoundsBrowser`。离线连续换词、恢复仅一次、手机宽度和明暗模式。浏览器为模拟视口|
|I16|`TestI16VariantPages`、`TestRoundsFrozen`、`TestEngineStorageRecovery`。变体、冻结版本、租约、重试与翻页|
|补充|`TestProfileBeforePreview`、`TestFullFileProfileSurvivesRefresh`。103 条路径、文档靠前、电子书靠后、日语字幕、零字节文件、顺序倒置、入库和二次网页更新。修复了开发中出现的 Windows 类别常量错误和新增测试初始化错误|

### 复核命令

以下均在本地运行。数据库测试需要可创建和删除临时库的隔离 PostgreSQL，`TEST_DATABASE_URL` 只指向测试环境。Node 需要能解析 Playwright，并已准备本地浏览器。

```sh
cp internal/acceptance/international_test.go "$base/internal/acceptance/"
(cd "$base" && go test -count=1 -v ./internal/acceptance -run '^TestLanguageReplay90$')
go test -count=1 -v ./internal/acceptance -run '^TestLanguageReplay90$'
LR_LATENCY=1 go test -count=1 -v -timeout 6m ./internal/acceptance -run '^TestRoundLatency$'
go vet ./...
LR_CORE_BROWSER=1 go test -count=1 ./...
node --test internal/acceptance/testdata/poll.test.cjs
go test -race -count=1 ./internal/{netsearch,dht,sources,worker,acceptance} -run 'TestPublisherReplays|TestVariants|TestLanguageIntentIsolation|TestI1|TestBackgroundYield|TestReleaseCursorAndDuplicate|TestProfileBeforePreview|TestFullFileProfile'
psql "$LR_UPGRADE" -Xv ON_ERROR_STOP=1 -f docs/international-search/measure.sql
git diff --check
```

通过 18 个含测试的 Go 包、10 项 Node 轮询测试、5 包选定竞态测试、浏览器验收、静态检查及两组 SQL。默认短时稳定性测试未覆盖一整天。10 个 README 与 12 个官网文案段已检查本地引用，现有演示图片早于内容语言选择器。未发布官网、更新线上演示或比对真机截图。

### 迁移与回退

在独立 lr_upgrade 库对基线和本地工作区各使用临时入口 `go run upgrade.go` 调用 `db.Connect`、`db.Migrate`、`seed.Sources`，绕开启动服务及账号创建。基线得到 27 个迁移和 27 个来源，关闭一个旧来源并写入旧词与人工词。新版执行 0028–0032，新增 6 个来源，二次执行新增 0 个迁移和 0 个来源。6 个新来源与已关闭的旧来源均未启用，两条原有词记录仍在。周报脚本在空升级库通过，产出计分另有 `TestBackgroundYield` 夹具。

正式升级前备份数据库，暂停派发并排空活动任务，使用同版本 Web 和 Worker，避免滚动期间旧 Worker 忽略新意图。迁移包含本机计数与触发器、任务快照和引用、缓存配置和词包版本、书目与发布游标、采集归因列及索引。大库建索引耗时和检查计数触发器的并发开销待评估。小范围故障先停用对应来源。需要完整回滚时停写并一起恢复原版本和升级前备份，核对升级期间新增数据后再切换。未演练生产回滚。

### 下一次实测

在获准的隔离实例显式开启来源。分别于空库、24 小时和 168 小时采样，先在同一出口交叉切换中英日界面与查询，再以相同配置比较两个出口。按语种和类别抽样前五，人工判定相关性、文件实际语言、可访问性和重复镜像。分开记录目录、链接、明确可用、受限、未知、超时和失败。用 measure.sql 汇总上一个完整 UTC 周首次由关键词采集新增的链接与当前有效状态，满一周前不计算稳态收益。真实来源许可、配额、动态页面语言协商、分享检查、DHT 公网产出、真实桌面和 NAS 客户端均待验证。

## 2026-12-17 · 语言偏好、书籍标题与双实例验收

本节是上述隔离测试后的补充。用户随后授权部署到国内 Ubuntu 和东京测试实例。发布基于 `750cd4c` 和当前工作区，未推送 GitHub。两台机器的 Web 与 Worker 使用同一 Linux amd64 可执行文件，SHA-256 为 `849c91e1e69a2df2af1362f09104e4da1ee54c4af32d00e7d7eb1dd8916d11d2`。

### 首次使用和语言筛选

- 首次访问首页或分类页可选择界面语言与资源展示语言，也能跳过。齿轮菜单可重新打开。普通浏览器通过同源 `POST /preferences` 只写本机 Cookie。管理员通过带会话与 CSRF 校验的 `POST /admin/preferences` 设置实例默认值。个人选择优先。管理员系统设置的界面语言仅作用于当前浏览器。
- 默认排序在连续的近期窗口内优先展示偏好语言，每个窗口最多 600 条。切换为时间排序仍按时间排列。分类筛选如 `/c/book?resource_lang=en` 和 `/c/book?resource_lang=und`，支持 11 种语言、全部和未知。简繁中文共用 `zh`。显式提交的搜索语言仍决定外发意图，改展示偏好不会再次提交查询。已有采集语言设置优先，实例偏好只影响同一轮不同语言关键词的先后，其他语种仍参与轮转。
- 迁移 `0033_resource_languages.sql` 建立按资源 ID 关联的语种索引。优先采用资源和音轨元数据、明确语言标签，缺少证据时参考标题文字和短语。页面语种、网盘平台、字幕不单独作为文件语种。未知仍可检索。内容语种为推断，未下载文件做语义核验。旧库按每批 1500 条补缺，重建搜索向量时同事务刷新语种。
- 国内库第一次测试中，全局时间索引为 600 个候选读了大量无关行。通过 `EXPLAIN (ANALYZE, BUFFERS)` 对比后改用子分类索引分别取候选，再统一排序、翻页。未知语种候选查询单次对照约从 2.64 秒降至 0.42 秒。完整书籍页复测两次为 0.14 和 0.25 秒，未知筛选约 1.17 秒。冷启动较慢，首次请求首页曾达 8.36 秒。均为单次观测，不代表稳定时延。

### 书名修复

`internal/linkid/extract.go`、`internal/crawler/items.go` 从同一书目和链接所在单元格提取实际标题，识别空锚点、粗体标题、格式按钮。缺少标题时参考有意义的文件名。单独的格式标签不再作为书名。新抓取同一书目行的不同格式可以归入同一条目，历史记录保留原 ID 和格式。

可由管理员在有备份的实例上提供经过核对的目录 HTML 快照，使用容器内可执行文件执行以下命令。只处理来源页、平台和链接身份均吻合的已发布网页记录，跳过人工锁定、非占位标题、歧义及测试记录。工具不向外请求或创建新资源。

```sh
docker compose run --rm --no-deps -T migrate repair-catalog https://example.org/catalog/ < catalog.html
```

国内库以[发布方目录](https://www.dlshq.org/download/)核对 17 本书的 34 个 EPUB、MOBI 链接。首次回放漏掉 2 个带空锚点的书名，修正后 34 条逐链接回查与原始目录一致，17 本均保留两种格式。抽查 3 个详情页可见实际书名。另对 11 个公开页面中只标 PDF 的课程、论文记录人工核对了所在表格和标题，将对应关系整理成离线目录再运行同一工具，补齐 32 条。已有 6 条课程记录各含两个同表行链接，保留两部分标题及原链接。东京库无这些占位记录。复查两端已发布的纯 EPUB、MOBI、PDF、AZW3、DJVU、CBZ、FB2、CBR 标题均为 0。此统计不包含其他无意义标题。

### 验证和运维

```sh
# 隔离 PostgreSQL 17，TEST_DATABASE_URL 指向临时库，浏览器使用 Chrome
go test -count=1 ./internal/crawler -run 'Test(CatalogRowsAndFormats|RepairCatalog|FormatLinkUsesOwnTableCell)'
go test -count=1 ./internal/ingest -run 'Test(ResourceLanguageSignals|IndexLanguagesBackfill)'
go test -count=1 ./internal/web -run 'Test(PreferenceScope|CategoryResourceLanguage|LanguageWindowsAcrossCategories|TemplateStringsTranslated)'
go test -count=1 ./internal/worker -run 'Test(InstanceLanguage|HarvestScriptRotation)'
go vet ./...
LR_CORE_BROWSER=1 go test -count=1 ./...
node --test internal/acceptance/testdata/poll.test.cjs
git diff --check
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$out/linkradar" ./cmd/linkradar
```

定向用例、18 个有测试的 Go 包、浏览器场景、10 项轮询用例、静态检查和差异检查通过。两机都在升级前用 `pg_dump` 备份并用 `pg_restore -l` 读取目录，未做完整恢复演练。停 Web 与 Worker 后执行 `docker compose run --rm --no-deps -T --pull never migrate`，应用 0028–0033，再启动同一构建的两项服务。首次回填国内 299082 条、东京 112158 条。复查时国内 299981 条和东京 112450 条资源都有关联索引行，其中有语种线索的分别为 181045 条和 70627 条。数量随采集变化。

两端 `/readyz`、首页、书籍页、英文及未知筛选均返回 200。东京公开网关初测拦截偏好保存，备份配置后仅增加 `POST /preferences`，`nginx -t` 通过后重载，保存返回 204，外部 `POST /admin/preferences` 仍返回 404。两端使用 Playwright 驱动 Chrome 测试 390 px 中文深色、1280 px 英文浅色，保存、重新打开、取消和按英语或日语筛选通过，页面无横向溢出，最终控制台和脚本错误为 0。东京首次通过本机系统代理测试。开发机直连曾间歇超时，最后一轮直连健康检查为 200，禁用代理后两种尺寸的 Chrome 场景也通过。浏览器测试忽略现有自签证书，未验证长时间连接稳定性。未验证实体手机、所有浏览器或每个语种的人工准确率。新增来源未主动启用。本轮未用真实第三方关键词验证在线召回、下载可用性或完整 DHT 吞吐量。只读库的结果不计作实时检索命中。

后续按上文的 24 小时、168 小时方案抽样。桌面仍可复用 `displayChoice`、`displayLanguage`、`resource_lang` 及当前任务契约，需要为桌面客户端另接本机偏好存储与首次引导。

## 2026-12-17 · 原生发现与独立检索

[本轮实现、升级说明、验收命令与未通过项](native-discovery.md)覆盖迁移 0034、原站复查、主动查本机库与 DHT 索引。公网原站检索已验证，两端已部署 0034。国内与开发机公网 DHT 未收到回复，东京探针验证通过 2 份元数据。以上较早的部署记录仅适用于当时版本。
