# LinkRadar 本地验收 · 2026-12-20

工作基线为 main 的 e90a5f3f1939d62e69ac0cb040b65ce0310a522b。运行环境为 macOS arm64、Go 1.25.0、PostgreSQL 17.11 和 Chrome 159.0.8154.110。测试仅使用一次性数据库、合成资料、独立 cookie 及本机回环来源。本文没有使用线上数据库、真实查询、生产密钥或公网搜索，也没有发布版本。

## 分项结论

|编号|基线|本次变更、证据与边界|
|---|---|---|
|P0-01 访客与权限|部分满足。已有安装码、会话、私有模式与额度。关闭状态后首页及活动接口仍有缺口。|已测默认访客、私有模式 HTML/JSON、静态资源、探活、后台、RSS、站点地图、只读令牌、MCP 与联邦拒绝路径。关闭 PublicStatus 时隐藏状态入口和后台数据，动态响应不缓存，公开抓取轨迹仅显示主机名。状态页保留既有已登录管理员例外。见 TestAnonymousAccessMatrix、TestReadTokenAndVisibility、TestPublicStatusOff、TestInitialAdminMustChangePassword、TestVisitorForms。未逐项重放旧生产配置及所有联邦双向授权组合。|
|P0-02 官方演示|缺少完整隔离。原有开关与演示导入。|迁移在锁内核对独立空库并写入模式标识，拒绝接管有数据的库。固定 5 条示例使用 .invalid 地址。演示模式仅本地搜索、分类、章节与软件版本、虚构检查状态。关闭后台工作，按允许列表限制请求。TestDemoIsolation 验证重复初始化仍为 5 条，外部替身调用、任务及作业均为 0，普通模式对照能访问回环来源。未做操作系统级网络抓包。|
|P1-01 搜索|复现普通表单混入历史，原 round 测试未覆盖。|保留原 rounds.cjs，另加无请求改写的 visitor.cjs。首页、顶栏及结果页共用在线证据。精确定位留在本地，保留显式混合、旧链接、API 和旧任务的独立参考区。部分失败、限流、过期、离线、分页、版本、刷新、重传见 TestRounds 系列、TestMergedFormAndIdlePoll、TestReadOnlyLegacySearch、TestDesktopContractReplay 和 poll.test.cjs。|
|P1-02 首屏|用户要求沿用文档前 e90a5f3 的页面设计。|R26 恢复桌面顶部全部十项分类和搜索框、首页两排分类、资源摘要及右侧图表。开启公开状态时直接显示六项统计和实时采集，磁盘告警放回采集区域。保留重启快照和刷新时间。链接指标限定有效分母，软件与代码互链。完成 Web 测试，未做全页对比度仪器审计、真实读屏或浏览器原生 200% 缩放。没有可用的 Wails 源码，交付[桌面接入说明](DESKTOP_INTEGRATION.md)与 JSON 夹具，未验收桌面包。|
|P1-03 作品、分类与链接|已有链接身份、人工锁、错开排序和分段检查，缺少展开。|部分满足。Web 先限权、筛选、取本轮证据，再用同一事务批量投影和分页，保留独立 ID、镜像与检查时间。TestWorkWindow、TestEditionBoundaries、TestWorkHoldout、TestExistingFileHintsAndLockedCategory、TestBatchSiteVotesAndManualLocks、TestLinkEvidenceDenominators 覆盖关键边界。限制及质量结果见下。|
|P1-04 存储|已有 95%/94% 保护与手动暂停。|复用 Worker 的 5 秒检测，加去重卷、预算、预留、7/30 天采样、重启和渐进补采。TestMultiVolumePolicy、TestStorage*、TestBackupPreflightFailure、TestBudgetMigrationReplay 覆盖阈值、不可读、手动暂停、已排队维护、故障及迁移重放。测试中发现手动暂停后发现作业可能重复排队，已消除跳过与回队竞争。未实际灌满磁盘、等待 30 天或测试操作系统睡眠。|

## 页面复测

截图有初次复现 before、同夹具对照 baseline-matched 和最终 after 三个目录。前后同名图包括 home、results、category、status、admin、mobile、version、storage、disk-pause 和 home-1440-zh-CN 等。README 采用新版[中文](images/home.png)和[英文](images/home-en.png)的合成示意。另存 welcome、empty、chapters、all-sections。1440×900、1366×768、1024×768、390×844、320×760、683×384 在明暗色与减少动画抽样中未出现整页横向溢出。最后一项是等效布局宽度测试。键盘验证 /、Enter、Esc 恢复焦点和关闭菜单，无 JS 提交也能取得本轮结果。

|任务|原版同夹具|新版同夹具|动作与范围|
|---|---|---|---|
|首访查作品|首标题距顶部 928.56 px，A、B、C|518.61 px，B、C|1366×768。接受当前语言一次、输入并回车一次。安装与无 cookie 访客另以全新上下文测试。|
|首页提交到结果|593 ms，online 后 mix=1|438 ms，online|结果部分返回，Y 模拟超时。|
|分类页顶栏提交|454 ms，无 scope 后 mix=1|392 ms，online|输入回车一次。|
|结果页再提交|451 ms，online 后 mix=1|399 ms，online|回车新建任务。切回仅本轮、刷新均保持任务 ID。|
|回访查 Orbit Atlas 2.1|70 ms|65 ms|切换本地、输入回车。校验本地范围及标题，不代表已下载。|
|磁盘告警到状态页|131 ms，点已有状态入口|119 ms，直接点告警内链接|各一次点击。另用测试管理员访问系统设置的数据保留页，未执行清理。|

计时是单次 Chrome 自动化观察，包含等待页面状态的时间，不能据此推算生产加速比例。A 仅历史，B 本轮再次命中且有历史镜像，C 新命中，Y 为超时来源。严格请求不含 B 的历史镜像，显式合并后 A、B、C 均可见。首页、顶栏、结果页均走实际 POST。首访语言选择保留一组，英语排第一，初选仍跟随浏览器。选中即切换弹窗或首装文案，确认才写入偏好，普通访客不会更改全局采集配置。旧默认标语跟随新版，站点自定义标语保留。

## 作品与检索质量

[固定集](../testdata/work-holdout.tsv)每语 20 个查询，10 个足量主题、8 个单目标、2 个无答案。主题按前十不同相关作品除以 100。重复率分母是所有查询实际返回的前十条之和，误合并按展开后跨标签的组计。同一套标签在旧版与新版回放。旧版没有分组，误合并分母为空。

|语言|足量主题前十|重复|空及少结果|单目标首位、无答案正确|新版误合并|
|---|---|---|---|---|---|
|中文|50/100 → 100/100|53/111 → 0/108|前后均空 2/20，少 8/20|前后均 8/8、2/2|0/103|
|英语|50/100 → 100/100|53/111 → 0/108|前后均空 2/20，少 8/20|前后均 8/8、2/2|0/103|
|日语|50/100 → 100/100|53/111 → 0/108|前后均空 2/20，少 8/20|前后均 8/8、2/2|0/103|

原版三语的共同失败是同一作品的不同章挤占前十。样本为对称构造的合成集。实际搜索可能遇到不同拼写、来源和缺失字段，不能把这些比例外推至真实库。另有原 60 对排序样本，每对重复 3 次均通过。

分组只作用于 Web 的有界候选，最多 2,000 条。首页按语言排序后先将 96 条候选按作品分组。若不足 30 组，则扩大到最多 600 条候选，展示至多 30 组。TestHomeFillsAfterGrouping 覆盖连续 120 章和其他 45 部作品。大分类全量浏览、更新流、精确章节、混合视图、原生 DHT 和开放 API 保留逐条路径。来源、语种、版本、作者或人工锁证据冲突时分开，不跨站猜测同名作品。软件详情仅在来源、项目、平台、架构已知且一致时展示其他发布版本。元数据不足的旧记录可能不会聚合。章节数只计已观察的不同章号，不推断完整。无写库合并，无批量提醒回填。

## 分类与可用性

- TestSyntheticQuality 原有 60 条标签保持原样。前后精确匹配均为 48/60，未分类均为 6/60，这 6 条预期即为未分类。分类得分 ≥0.90 的 54 条中，精确匹配 42/54（77.8%，未达到 90%），另有 10 条被细分到正确子类。允许更具体子类时为 52/54（96.3%）。得分不是校准概率。另有 30/30 标题进入前十，重复 ID、误合并和漏合并均为 0。
- 12 条差异分别为音乐→无损 2、课程→语言 2、课程→编程 2、软件→Windows 3、软件→macOS 1。余下「夜空 1080p BluRay」只判影视，「电脑游戏 冰川」只判游戏。已有人工锁测试通过，未观察到覆盖手工分类。未在历史生产库统计。
- 新增回归集与独立检索集分开。TestAdditionalLanguages 30 条手册、科研、课程、软件等短标题从 7/30 提至 30/30。TestMultilingualWebsiteSample 的 20 个合成网站标题，从 8/20 正确、14/20 未分类到 20/20 正确、2/20 未分类，两个信息不足的标题保留未知。来源含下载链接不足以推断站点主题。
- TestCatalogAndLanguageBoundaries 的 10 个编号与 7 个多语显式标识从 0/17 提至 17/17。22 个普通型号、文件、教学和纯数字对照前后均无误报。采用完整系列编号、全半角、分隔符与受限视频后缀，覆盖标题、代表文件名和参考资料。未知系列、纯数字或夹杂任意文字的短码不强判。规则版本升级沿用原有分类进度和人工锁。新增样本是开发回归集，不能代替线上盲审。
- TestLinkEvidenceDenominators 用 6 条在用非磁力链接验证界面分母。有效 2/6，失效 1/6，需提取码 1/6，受限 1/6，待查 1/6。明确判定的有效率为 2/4，覆盖为 4/6，空样本显示待检查。另有磁力链接不计入分母。故障样本刻意混合，不能据此判断公网 90% 目标。网络异常、HTTP 200 错误页、元数据存在均不直接证明文件可下载。
- TestDesktopContractReplay 在 10 次同词端到端服务回放中，X 每次返回 B 和 C，Y 模拟超时。复用真实分享解析器，替身对 B 返回空列表，对 C 返回非空列表。到相关结果且模拟检查可读的 P50/P95 为 363.91/413.78 ms，3 秒内 10/10，空结果 0。X 的 10 次请求只有 1 个可用独立作品，按这组重复查询折算为 100 个/千次，Y 为 0，模拟超时 10/10。未注入限流到这一组。只测页面片段与校验器，不含完整文件下载、真实网络或浏览器绘制。公网可用率、真实限流与各来源长期独立产量待验证。

## 延迟与成本

每个场景 100 次，表格为 P50/P95 毫秒。TestRoundLatency 的首批是服务端渲染首个有证据的片段，不含可用性检查。此项对照在联网路径修复后独立测量。后续语言、显示和存储调整未重跑整组耗时。

|场景|原版本地|改后本地|原版首批|改后首批|
|---|---:|---:|---:|---:|
|空闲|3.39/9.80|2.35/3.84|397.94/421.10|397.63/420.04|
|并发写|2.53/4.13|2.34/6.05|398.56/424.17|399.72/421.09|
|慢来源|1.92/2.81|4.45/12.49|399.59/585.00|399.62/581.75|

并发写和慢来源场景的本地 P95 有上升，均在 300 ms 目标内。100,000 行 TestGlobalScale 测得关系 61,374,464 字节，索引 34,938,880 字节。edition 872 open 命中 resources_search_idx 位图索引扫描，P95 为 4.53 ms。open archive 高频样例为带限制的顺序扫描，P95 为 5.30 ms。该规模测试不能推断百万行分组性能。

## 来源清单与权限

TestDefaultInventory 在默认空库、未配置 Bitmagnet、原生 DHT 关闭下读取 79 行。37 行启用、42 行停用。启用标记不保证可以发出请求。查询授权、提供方条件、站点规则和冷却状态继续生效。

|类型|启用 / 停用|用途和限制|
|---|---:|---|
|github、netsearch、webcrawl|各 1 / 0|项目、关键词、站点发现。采集开关和各来源开关控制。|
|site、sitemap、rss|7 / 0、3 / 0、2 / 1|固定适配器、地图和订阅。保留单站间隔、robots、退避。|
|metadata|11 / 17|公开目录与发行元数据。额外目录需单独启用。|
|search|11 / 22|开放目录、origin、publishers、swarm。有效来源还取决于网络授权、爬虫依赖和可用适配器。|
|federation_pull、federation_push|各 0 / 1|仅在用户配置邻居、授权并启用后使用。|
|native_dht、bitmagnet|默认均不加入|前者需 LR_NATIVE_DHT=true，后者需配置 LR_BITMAGNET_URL。退出时关闭来源并撤销相应配置。|

按来源逐个停用，或用采集设置暂停后台工作。在线来源授权独立管理。复现完整 ID 列表可运行 `go test -v -count=1 -run TestDefaultInventory ./internal/seed`。未新增平台上传、集中账号或网络依赖。

## 升级、撤回与复测

1. 保持原有配置、绑定、管理员账号、来源与令牌。升级前做独立备份并验证可恢复。按现有 migrate → Web → Worker 顺序启动，普通库只增加 0054_storage_samples。分类规则版本变动会排队分批重算，可能产生持续 CPU、I/O 和 WAL，未测真实库耗时。检查手工锁、会话、菜单及采集心跳。
2. 隔离库回滚演练只撤下新表和该条迁移记录，重放一次后再次执行为零变更，原设置哨兵保留。空表含索引 8,192 字节。生产回退遵循 [OPERATIONS](OPERATIONS.md) 的独立恢复流程，停止写入、保留故障库，在另一个空库恢复升级前快照并对账，旧程序只指向核验过的恢复库。不要在线删除迁移记录。演示库始终独立。
3. 评审可按访问与演示、搜索与分组、分类、存储、界面与文档分别查看。功能回退可关掉额外预算和预留、保留旧混合设置。整体撤回需同时回退模板与静态资源。新分类只影响重新计算后的记录，不要将回退代码当作恢复旧标签。
4. 按 [CORE_ACCEPTANCE](CORE_ACCEPTANCE.md) 设置 TEST_DATABASE_URL、浏览器环境和独立证据目录。全量 Go 通过 381 个顶层测试，另有 36 个子测试。全量默认跳过 6 项，延迟及十万规模已单跑，未运行 TestPublisherIngestion、TestLivePublisherOrigin、TestPublicDHT 和 TestMillionListings。浏览器渲染包有 Chrome Loopback 枚举解析告警，回环渲染与超时断言通过。go vet、git diff --check、轮询 12/12、六包竞态检查和单独搜索回归均通过。短稳 20 秒五个采样，积压、重试及失败均为 0。未运行 24 小时长稳。

```sh
git diff --check
go vet ./...
node --test internal/acceptance/testdata/poll.test.cjs
LR_SCALE=1 go test -count=1 -v ./...
go test -v -count=1 -run 'TestRounds|TestReadOnlyLegacySearch|TestEngineStorageRecovery' ./internal/acceptance
go test -race -count=1 ./internal/jobs ./internal/worker ./internal/ingest ./internal/netsearch ./internal/web ./internal/acceptance
LR_SCALE_ROWS=100000 go test -v -count=1 -run 'TestSearchPairs|TestGlobalScale' ./internal/web
LR_LATENCY=1 go test -v -count=1 -run TestRoundLatency -timeout 15m ./internal/acceptance
LR_SOAK=24h go test -count=1 -timeout 25h -v -run '^TestIsolatedSoak$' ./internal/acceptance
```
