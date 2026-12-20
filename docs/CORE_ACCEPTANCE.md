# LinkRadar 核心开发与验收记录

2026-12-16 · main · fe209ced6a01e2b41bedddd0bff2761987ee2917。保留开始时已有的 32 个变更文件，包括多语种规则、域名和依赖。没有切换版本、发布或访问用户实例。所有样本为合成数据，来源为本机模拟器。

## 0　基线与恢复设计

核对仓库文档、CI、迁移、测试和实现。复用现有 pgx、交互队列、来源、入库去重、分类、检查、服务端模板和备份。原实现 GET 触发检索，按词复用，资源级 UNION 混合历史命中，状态接口截到 100 项，作业和任务可能脱节。暂存事务中另开连接，分类首批排队就记录完成。

在修改前复制工作区源码到临时目录。Go 1.25.0 darwin/arm64，独立 Docker PostgreSQL 16.14（仅回环，允许建临时库），Chrome 159 临时配置。初次辅助 PG17 尝试因 Chrome 端口尚未就绪 TestRemoteLazyPage 失败。确认浏览器就绪后正式 PG16 基线 go vet ./... 0.837 秒通过，go test -json -count=1 ./... 18.828 秒，159 通过、0 失败，仅 TestPublicDHT 按边界跳过。0023 空库 migrate 后 search_tasks / jobs 均为 0，已 pg_dump -Fc。

仅追加 0024 起的迁移。历史无归属任务不允许读取，旧资源保留。升级前停 Worker 和 Web，备份并恢复到独立库验证，部署同版二进制后启动。回退用升级前快照恢复至另一空库，旧版指向该库，不在新库上降级。切换后新增写入需另行对账。
## 1　主动搜索和本轮范围

先在原代码运行 TestReadOnlyLegacySearch，失败 GET started or recorded a search。改为表单 POST /search、303、会话私有只读页，旧 q 预填。API 仍可 POST 表单或 JSON，保存 Cookie，使用 request_id 标识重传。证据挂在任务、引擎和实际入库的链接上，保留 30 分钟。精确链接和已确认离线的页面参数以会话绑定的 AES-GCM 密封，不写入离线任务队列。出口未知时仍尝试在线。

PG16 + Chrome 159，go test ./internal/acceptance -run 'Test(ReadOnly|OnlineSearch|Rounds|Intent|Offline)' -count=1，14.386 秒通过。TestRounds 实测 X 先到 B、C，Y 到达后 B、C、D，共 4 对证据、3 个链接、2 个新资源和 2 条新链接。R2 仅 E，R3 空，累计 HTTP 2/4/6。S01 后加有效镜像也未污染本轮。S03 同会话并发只扣一次，冲突拒绝，不同会话隔离。TestRoundsBrowser 由 Node Playwright 驱动本地 Chrome，热词悬停、点击、刷新五次、再次提交累计 0/2/2/4，慢来源释放前后检查真实 DOM。S06 注入离线、切词、两次恢复信号，只发出最后的词。修正了测试预热时序与 DOM 空白字符断言。
## 2　恢复和一致性

改动前 TestLeaseFence 复现过期租约仍写入，TestAtomicStage 在单连接池 3 秒超时。加入 generation、作业终态联动、按引擎事务回执、领取围栏和暂存保存点。故障注入发生在资源写入后、暂存 done 前，回滚后保留一次失败及下次时间，下一次入库成功，重复执行仅有一条出现记录。TestRecoverySequence 覆盖 1,001 条、第二批失败、游标 500、两个并发续跑、旧目标、人工锁、合并及定向处理。仅完成后写版本。

go test -count=1 ./internal/{jobs,worker,ingest,netsearch,web,acceptance} 全部通过，包耗时依次为 1.461 / 5.065 / 2.395 / 0.450 / 1.287 / 33.420 秒。S02 实测前轮慢响应和已完成作业重投，未注入同代重复回调。S04 两条分页追加更高排名后冻结版本不变。S05 验证隐藏和另一会话拒绝，未覆盖浏览器中途撤权的全部路径。S07 单来源命中伴随错误为 partial。S09 120 条分 100 和 20，ID 不重复。S10 实测旧代、同域、代理错误与主动复核，未覆盖所有代理拓扑。S08 首批 E 到达时第二个来源仍可能在途，改为检查终态再统计总量。

未完整验收的边界包括网络提交回执丢包、运行中撤权和停机的所有交错、跨版本混部、来源统计独立落库错误及全部异常重试时序。

## 3　质量、反馈与私有提醒

测试与代码均在当前工作树。区别于最初评审，工作区已经有 v13 分类、语言识别、国际域名、扩展名和直链规则，原生 DHT、动态渲染、限速、链接去重、队列、管理账号和统一 PG16 存储也已存在。保留原有实现和原先未提交的国际化改动。这批没有新增真实来源、扩大 DHT、访问服务器或切换分支。增加的 0024–0027 SQL 在开发期间做过迭代，**仅最终文件适用于从 0023 升级**。未改动历史 SQL。

主要路径包括 `internal/web/search.go`、`queries.go`、`web/static/app.js`、`web/templates/search.html`、`internal/netsearch/netsearch.go`、`internal/worker/{search,exit,discover,maintenance,check,harvest,saved}.go`、`internal/jobs/jobs.go`、`internal/ingest/pipeline.go`、`internal/web/saved.go`、`internal/classify/{features,multilingual}.go`、`internal/observe/observe.go`、`scripts/init.sh`、`compose.light.yaml` 和上述迁移。复用源站规则、交互队列、分类和卡片，保持系统整体布局。

### 逐项验收

除注明外，环境均为 Go + 隔离 PG16，使用合成库。表中测试名配合文末命令重跑。浏览器为真实 Chrome，外站为两台本机回环 HTTP 服务。通过仅限该行断言。

|编号与问题|根因与改动|复现入口及预期|实测、证据与未测风险|
|---|---|---|---|
|A1 历史混入|按词复用、资源级并集。改为会话内 POST 和任务链接证据|TestRounds、TestReadOnlyLegacySearch，旧 GET 零提交|通过，R1–3 见上。详情仍可见库中其他公开镜像|
|A2 误判断网|来源失败与出口混淆。Worker 记录代次、路径、时间并无词复核|TestExitSignals、TestOfflineRecheck、TestOfflineReplay|受控输入通过。没有模拟所有代理切换和不同 Worker 出口争用。健康出口优先调度仍缺完整证据|
|A3 历史词复用|按键去重与手动来源残留。热搜及后台复用分开，保留原来源|TestIntentPrivacy、TestSearchWindow，禁敏感输入，旧累计不入窗口|输入、窗口、精确链接逻辑有覆盖。不同来源重叠撤销与持续负载下公平性未完整验收|
|A4 固定样本|避免以建任务代替真实请求。收件端计数并核对数据库和页面|TestRounds、TestRoundsBrowser|通过，真实回环收件端 2/4/6。没有连接真实引擎|
|S01 历史镜像|通过证据约束平台和状态|TestRounds，给 B 新增有效百度镜像|通过，按百度或有效筛选均空，卡片仅一平台|
|S02 重复及晚到|事务内按来源检查回执，终态和代次围栏|TestDuplicateReceipt、TestRoundsVariants|通过，重复写入一次版本、一个运行记录。Y 晚到不改变 E。两种时序分开测|
|S03 双击串会话|会话与意图联合唯一，事务内复查与配额|TestIntent、TestOfflineReplay|并发同键同任务，冲突 409，异会话独立。离线重传一次计数、一次重放、零联网|
|S04 翻页漂移|后到高分扰动，翻页携带版本|TestRoundsFrozen，每页两条，后到 Z|通过，固定 2+1 无交集，最新 BCDZ。非新增的标题、合并和可见性变更仍实时生效|
|S05 隐藏和撤权|旧镜像和旧 DOM 可能留存。复核链接、归属，私有缓存策略|TestRounds、TestRoundsBrowser、poll.test.cjs|隐藏 b 后仅 CD，其他会话整页、片段和 JSON 均 404。清 Cookie 模拟 pageshow 后无旧卡片。未实测所有浏览器真实 BFCache、外部代理缓存及撤权并发|
|S06 恢复补发|仅当前未改输入允许自动提交|TestRoundsBrowser，切词及重复恢复信号|通过，离线期请求数停在 6，恢复后仅最后查询到达两引擎，累计 8|
|S07 有命中伴错误|来源报告和命中分别保留|TestRoundsVariants|通过，partial 且保留结果。未测所有错误组合|
|S08 悬停与刷新|表单显式提交、禁搜索预取、刷新只读|TestRoundsBrowser|通过，0/2/2/4，任务不同。JS 关闭后可提交并手动刷新|
|S09 超过百条|接口首屏截断，增加分页元数据|TestRoundsVariants|通过，模拟来源 120，首屏 100、次页 20，120 个不同 ID|
|S10 过时出口|单调代次、15 秒状态、5 秒复查和提交再确认|TestOfflineRecheck、TestExitSignals、TestRecoverySequence、TestRoundsBrowser|系统错误、同域、代理、重复恢复和新提交覆盖。未跑完整假时钟与多出口切换矩阵，部分验证|
|B1 漏终态|状态与片段分离造成覆盖，改用同一片段响应、取消和代次|node --test、TestRoundsBrowser|10 个受控 JS 测试通过，含 401/403/404/410、429、503、无效片段、旧回调及终态。未逐个验证屏幕阅读器|
|B2 队列脱节|租约过期、取消后写入。generation、状态触发器、事务条件|TestLeaseFence、TestIntentPrivacy、TestEngineStorageRecovery|过期写被拒，取消收敛。只 Y 失败重试时请求 3 次，永久故障 4 次后 failed/storage。运行中取消和崩溃、重启的所有交错仍待测|
|B3 数字混淆|原始命中、入库、可见性混算。真实传输计数与来源回执分开|TestRounds、TestDuplicateReceipt、TestEngineStorageRecovery|R1 4 对来源链接、3 个唯一链接、2 新资源、2 新链接。故障注入确认引擎运行记录与回执同事务。网络请求与本地事务之间崩溃仍可能漏计|
|C1 暂存重复|外层事务另取连接。共享事务，逐项保存点与重试时间|TestAtomicStage、TestUnattendedCollectionStagingAndRecovery|通过单连接、写后故障和重复消费。真实断电与提交确认包丢失未测|
|C2 版本提前完成|首批排队即完成。分批游标、上界与完成标志|TestRecoverySequence|通过，1001 条中断后从 500 继续，人工锁与合并保护。旧版消费者混跑禁止|
|D1 链接状态和复查|历史、隐藏链接与积压干扰。活跃链接汇总、按目标持久优先|TestSearchWindow、TestPriorityCheck、TestRounds|14 条、每批 5 条，指定目标首批有效，累计 5/10/14。首次夹具 206 缺 Content-Range 被正确拒绝，改用完整 200。未逐一比对所有页面状态文案及长时间优先队列公平性|
|D2 运营指标|累计值冒充滚动值。分钟桶、覆盖起点和诊断 SQL|TestSearchWindow、observe --json|过期 100 次不计，窗口 3 次、2 词。容器输出含 diagnostics。未穷举空值、聚合父子或全部 SQL 故障|
|D3 质量|缺同样本基线。增加 TSV、分类规则和分页优化|TestSyntheticQuality、TestScale、TestRoundLatency|见下表。非人工标注，不外推线上准确率|
|E 站内新增|缺少私有条件与可恢复进度。保存基线、脏资源集合、版本和唯一回执|TestSavedFlow|通过延迟提交、双链接、待审公开、重启重复处理、异账号、改名、已读边界、暂停恢复、改条件、隐藏、删除。未覆盖所有合并重公开、全局策略变化以及保存页按钮到引擎的独立全流程|
|F 自托管|固定密码、空配置仍起浏览器，升级需保护旧数据|TestInitialAdminMustChangePassword、TestReceiptRetention、隔离 Compose 与恢复演练|详见第 4 部分。无真实 NAS、远程 CI、生产镜像和 24 小时证据|

### 合成质量与性能

`internal/web/testdata` 中 60 条分类、30 条查询、20 对去重均为固定合成期望。将相同测试文件复制到基线源码并对隔离库重跑，未对用户原库抽样。前后查询均 30/30 在前十，首位 27 条、第二 2 条、第四 1 条，重复 ID 0。去重用相同身份 10 对、不同身份 10 对，误并和漏并均为 0，不代表真实跨站召回。

分类按精确标签计 45/60 → 48/60，未分类 9/60 → 6/60，其中 6 条预期就应保留未分类。每类 6 条，数据集、纪录片、PC 游戏各由 1 条未分类改为正确。当前书籍、数据集、纪录片、剧集、预期未分类全部一致。课程 2 正确、2 语言、2 编程，电影 5 正确、1 视频，音乐 4 正确、2 无损，PC 游戏 5 正确、1 游戏，软件 2 正确、1 macOS、3 Windows。严格差异包括更细的子类。真实误判率和人工复核尚缺。

下表为本地库 `list` 以顺序生成的同一批数据，每项 10 次，首次 / P50 / P95，单位微秒。未清操作系统缓存，首次不代表冷启动。样本不足 100，P95 为该组最大值。PG16，无模拟来源，筛选组无匹配链接，不能代表非空大库组合过滤。中间版本 10 万条深分页中位曾退至 349874，改成先取页内 ID 再读取链接摘要。宽词、更新时间排序和空筛选部分组仍有回退。

|数据量、查询、排序、页码和平台（0 为首页）|基线|改后|
|---|---|---|
|10000 wide 0|21262/19393/23496|21454/26390/46726|
|10000 narrow 0|2128/1446/2382|1974/1820/2318|
|10000 wide updated 0|6318/7038/9079|6954/7087/16578|
|10000 wide 60|35673/32865/60548|23336/19266/23336|
|10000 wide 0 quark|1678/672/1678|2079/1091/2079|
|100000 wide 0|155325/152732/170849|168191/160792/168191|
|100000 narrow 0|18730/20802/57135|21993/21293/24583|
|100000 wide updated 0|36963/37475/44437|37599/40398/41747|
|100000 wide 60|287229/327081/346728|158338/160223/220335|
|100000 wide 0 quark|1849/482/1849|1646/849/1646|

独立 EXPLAIN ANALYZE 探针是窄词、已发布、LIMIT 10，1 万行使用 resources_search_idx Bitmap Index Scan，执行时间 0.499 → 0.506 ms。10 万行使用 Seq Scan，0.919 → 0.936 ms。该计划仅代表探针，不代表完整列表或所有数据分布。未对全部在线、组合及并发场景保存完整执行计划。

**本机回环延迟基线**。下面每组各 100 次有效观测，单位毫秒，分别为 P50 / P95。每个用例独立临时库，单客户端串行、两来源并发，沿用每主机 400 ms 间隔。在线从表单语义的 API 提交到第一批非空服务端 HTML 片段、全部完成后 HTML 片段。离线从已确认离线的密封地址读取片段，不含恢复探测。没有计入浏览器绘制和轮询等待。未测同协议旧版，不计算提速比例。

|条件|首批|完整|离线读取|
|---|---|---|---|
|无夹具写入，Y 延时 20 ms|382.00 / 407.27|800.73 / 830.06|3.89 / 6.14|
|每 20 ms 插入一条资源，Y 延时 20 ms|394.62 / 423.96|800.10 / 828.30|4.47 / 7.50|
|Y 延时 180 ms|395.17 / 586.03|797.86 / 989.53|9.02 / 19.54|

首次测试假定 X 总是先于 Y 进入首批，改为检查首批卡片数量并在最终验证完整结果。连续提交时 writer、slow 各触发一次 429，测试按原有限额等待窗口后分组重跑。成功组每组恰好 200 次回环请求，离线无新增，成功组中无错误和超时。分组测试与其他本机进程共享 CPU，重试和等待窗口不计为请求延迟。没有宣称 10 万资源下的在线延迟或浏览器端耗时。

## 4　部署、升级及恢复

- 新安装由 `scripts/init.sh` 写入独立随机密码，登录页去掉固定口令。测试首登强制改密、拒绝新旧相同口令、匿名拒绝、改密后可访问后台、重复初始化保留账号。日志核对未发现本次生成的密码或内部令牌。私有模式默认关闭。
- 隔离 Docker Compose 两次使用唯一项目名、独立测试卷、关闭外网的 Worker/浏览器网络。在 Worker 启动前暂停采集、禁用 30 个来源。为避免外部构建依赖，用本机编译 Linux arm64 二进制与缓存的 PG16.16 基础镜像，测试覆盖文件替换了健康检查，未发布镜像。轻量模式运行 postgres/web/worker，浏览器地址为空，迁移容器正常退出。完整模式增加 browser，Worker 读 `/json/version` 得 200。两种模式资源数均 0。真实发布 Dockerfile、镜像下载、一键远程安装未测。
- 初次仅用 Docker internal 网络，宿主机未得到端口映射。容器内 readyz 和登录页 200，匿名首页、RSS、API、MCP 均 401。重试时只给 Web 增加本机桥接并绑定 127.0.0.1:51739，宿主机访问得到 401。默认 7373 配置保留，未验证任何远端端口。浏览器渲染另由 TestRemoteLazyPage 使用本机 Chrome 及静态夹具验证。
- 升级前先由原源码生成迁移至 0023 的样本，含 30 来源、1 抑制、1 链接、1 人工分类锁资源、一项设置和一个 queued 在线任务。初次 PG17 客户端恢复到 PG16 因 transaction_timeout 不兼容而失败，改用 PG16 容器内 pg_dump -Fc 与 pg_restore --exit-on-error -O -x。旧快照恢复到独立空库，核对上述统计、状态和抽样标题。未调用替换式恢复脚本。
- 在旧快照验证库注入与 classifier_progress 同名的测试表，触发 0025 中断。实测仅 24 项迁移，next_attempt_at 不存在。重命名注入表后连续 migrate 两遍到 27。旧作业 cancelled、任务 failed，无归属及证据，其他抽样不变。加入一条订阅和一条未读后重新备份，在恢复专用空库比对上述摘要、未读与账号散列相同。独立新库重复 migrate 至 27，账号散列一致。没有验证真实数据规模、故障库增量对账或旧 Worker 读取新结构。
- TestReceiptRetention 向临时库注入 1002 个任务及同量证据，相关表和索引共 548864 字节。一次实测清理 1001 个过期任务用时 13.21 ms，保留一个有效任务、对应证据及库中链接。此为短时夹具，不能作为持续运行增长率或磁盘回收承诺。
- 具体升级、凭据恢复、回退命令见 [运维手册第 5–6 节](OPERATIONS.md)。停止所有旧写入进程并核验备份，单独迁移后先启同版 Web、再启 Worker。**不支持应用单独降级**。保留故障库，升级前快照恢复到另一空库，核验后切换旧版并单独对账备份后的新增和变更。

### 测试入口

要求 TEST_DATABASE_URL 已设置为专用可建库的 PG16。LR_TEST_BROWSER 指向临时 Chrome 的回环调试端点。Node 可加载本机 Playwright，且已安装 Chrome。LR_CORE_BROWSER 启用真实浏览器，LR_SCALE 允许生成十万行。仅对测试机使用这些变量。

```bash
git status --short
git rev-parse HEAD
go version
export LR_CORE_BROWSER=1 LR_SCALE=1
go vet ./...
go test -v -count=1 ./...
go test -race -count=1 ./internal/jobs ./internal/worker ./internal/ingest ./internal/netsearch ./internal/web ./internal/acceptance
go test -race -count=3 -run 'Test(Intent|LeaseFence|AtomicStage|DuplicateReceipt|ExitSignals|Offline|RecoverySequence|PriorityCheck|SavedFlow|SearchWindow)' ./internal/{acceptance,worker,web}
node --test internal/acceptance/testdata/poll.test.cjs
go test -v -count=1 -run 'TestRounds|TestReadOnlyLegacySearch|TestEngineStorageRecovery' ./internal/acceptance
go test -v -count=1 -run 'TestScale|TestSyntheticQuality' ./internal/web
LR_LATENCY=1 go test -v -count=1 -run TestRoundLatency -timeout 15m ./internal/acceptance
git diff --check
```

用例代码位于 `internal/acceptance/{core,admin}_test.go`、`internal/acceptance/testdata/{rounds,poll.test}.cjs`、`internal/worker/recovery_test.go`、`internal/web/{quality,saved}_test.go`。新增的 Node 测试不依赖第三方库。CI 配置含 PG16、TEST_DATABASE_URL、Go 测试和模拟 JS。未触发云端 CI，浏览器、长测及性能测试需要显式环境。首次全量运行后新增翻译触发 TestTemplateStringsTranslated 失败，补齐各语言模板词条及 17 个动态提示。译文未做逐语言人工校对。

**观察方法**。仅启动测试 PostgreSQL，保持外部采集、DHT、模型关闭。下列测试复用同一临时库和 Worker 处理函数，约每 5 秒执行两个回环来源、一次增量入库、任务及卡片核验，每 720 次触发保留清理。无生产调度器。用外部进程监控补充宿主机 RSS 和磁盘数据。

```bash
LR_SOAK=24h go test -count=1 -timeout 25h -v -run '^TestIsolatedSoak$' ./internal/acceptance > isolated-soak.log 2>&1
```

核对日志相邻 elapsed_ms、处理延迟、积压、获取连接累计用时和池耗尽次数、Go 堆、库大小、重试和失败。若采样中断需从头计时。实际只完成 `LR_SOAK=20s` 的竞态短测，5 个样本跨度约 20 秒，积压、重试、失败均为 0，延迟 485–536 ms，累计获取连接时间 27–28 ms，空池获取 2 次，Go 堆约 189–199 MB，PG 库约 11 MB。无 24 小时连续运行证明。


### 本次收尾结果和发布判断

|检查|实际结果|
|---|---|
|go vet、gofmt、git diff --check|通过。提交前还应检查新增未跟踪文件是否纳入版本控制|
|全量 Go，加 LR_SCALE 和本机浏览器|47.653 秒，171 个顶层测试通过，含子测试共 180 个 PASS，0 失败。跳过 TestPublicDHT、TestRoundLatency，后者另行显式运行三个分组|
|指定六包 race|81.66 秒，6 包通过。收尾仅修改了浏览器测试等待条件，随后独立 race 重跑 TestRoundsBrowser 两次均通过|
|关键故障与并发用例 race 重复三次|acceptance、worker、web 均通过，分别 15.269、34.087、5.374 秒|
|可控 Node 与真实 Chrome|10/10 模拟通过。一次全量运行在 X 已渲染但 Y 仍等待限速时读到 1 次请求，原测试要求 2 次。改为最多等 5 秒直至 Y 到达模拟服务再释放，保留请求数量断言。随后全量及两次独立浏览器回归通过|

**发布判断为阻止发布。** 阶段 2 的 P0 证据仍不齐，阶段 3 和 4 属于继续进行的隔离开发和验证，不能视为前置验收全部满足。主要缺口包括多 Worker 健康出口选择与假时钟全时序，执行中撤权和取消、租约及崩溃交错，历史词池与高负载双向公平性，在线/离线切换期间跨入口的完整权限矩阵。还有逐来源跳过原因、部分诊断空值、全部 UI 语言和私有提醒边界未完全验收。未进行公网 DHT、真实资源采集、付费模型、真实服务器、远程 CI、正式镜像及 24 小时测试。未提交或推送，不对线上效果作判断。

## 2026-12-20 访客与采集回归

[分项证据、测量及未验收项](ACCEPTANCE-20261220.md)与[桌面接入](DESKTOP_INTEGRATION.md)。沿用上述独立临时数据库和 Chrome 环境。可将 LR_QA_DIR 指向一个预先创建的空目录，运行 `go test -v -count=1 -run 'TestVisitorForms|TestDesktopContractReplay|TestDemoIsolation' ./internal/acceptance`。新浏览器用例直接提交实际表单，原 round 兼容用例继续保留。桌面夹具位于 testdata/desktop-contract.json。
