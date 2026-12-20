# LinkRadar Desktop 开发进度

## 0.14.0 · 2026-12-20

- 合并 7 个上游提交至 32c29b1。保留桌面数据目录、设备权限、已移除的界面入口和本地构建流程。增加 Web 与客户端共用的 internal/app/store，按平台、分类、标签和替代品提供发行包搜索与详情。
- 同步多语变体、版本优先、同名结果分散、Kiwix 目录和多语种站点发现。搜索卡片复用 Go 镜像状态判定，区分重复搜到、已验证元数据与有效链接。按服务商分配检查名额，避免直链被历史积压挤出队列。
- 补充设备能力标记、协议模型、Windows 进程 CPU 采样与发现种子统计。修复首次保存分类返回旧树、编辑资源后侧栏统计滞后、卡片平台选择和标签溢出。
- 综合结果使用 Web 的偏好与排序，新增对轻量任务进度的复用。官方发行目录增加 Ubuntu，查询受限时保留 GitHub 发行页和有来源的内置软件记录。
- 增加 10 万条模拟资源验收、并发缓存与清除测试、原生窗口商店及 CPU 控件测试。修正持续集成脚本写死旧安装包名的问题。见 [本轮验收](ACCEPTANCE.md) 和 [功能对照](DOCKER_PARITY.md)。

## 0.13.0 · 2026-12-19

- 基于 e852516。Windows 隔离安装、清单、重启、恢复、联网采集和卸载通过。桌面模块测试、go vet、Web 包、搜索与桌面专项 PostgreSQL 回归、类型检查、构建、14 项 Vitest、协议与路由清点通过。
- Windows WebView2 独立实例用正式后台验证 Ubuntu 关键词。原站 2 次请求，发布站点 4 次请求，合计 20 条命中，核对列表后从资源详情再次提交搜索。真实返回数随时间及网络变化。未开启第三方搜索授权。
- 代码页 300 条项目，改为每页 12 条后翻至第二页、跳至第三页，再恢复 24 条并返回第一页。GitHub API 限流时，ShareX 安装包弹窗提供官方发行页，未取得具体文件。联网界面测试没有未处理的页面错误。
- Ubuntu 26.04.1 独立解包环境通过采集测试。第 21 秒记录 3 个资源、3 个网站、300 个项目。个别 RSS 网络错误。未对现有 Docker 实例写入。macOS 完成交叉打包、清单验证、DMG 往返和 Apple_HFS 核验，尚未签名公证或在实机启动。
- 本机证据位于 desktop/build/out/evidence/0.13.0，view13b 使用固定数据，viewlive13b 使用真实联网数据。状态页、列表分页、详情页搜索均有截图。未验证全部引擎、所有语言及所有缩放比例。

## 0.12.0 · 2026-12-19

- 基于 e852516，证据目录为 desktop/build/out/evidence/0.12.0。Windows 安装、清单、进程重启、备份恢复、联网采集和卸载通过。独立库第 20 秒有 20 条资源、4 个网站和 300 个代码项目。不同来源响应速度会影响实际数量。
- Windows WebView2 用例验证关闭窗口保持会话、重新打开本机库跳过工作方式、分类切换稳定性、目录筛选、侧栏数量、状态与详情页。view12final 为测试数据，viewlive12final 使用正式后台程序。未在三平台逐一验证实际窗口尺寸或远程凭据恢复。
- 根工程测试含临时 PostgreSQL 通过。最后的状态与目录修复后重跑 Web、TestExplicitLocalSearchScopes、TestClientRounds 和 TestDesktopParity 通过。桌面模块测试和 go vet 通过，前端类型检查、构建和 11 项 Vitest 通过。
- Ubuntu 26.04.1 解包 DEB 并核验清单后跑通后台联网采集，20 秒有 7 条资源和 3 个网站，GitHub 当时降级，项目数为零。两端均观察到个别 RSS 网络错误。未修改现有 Docker 实例。
- macOS arm64 完成交叉编译、包内清单复核、DMG 解回与原映像逐字节比对和 Apple_HFS 分区检查。尚未签名公证或在 Mac 实机启动。
- 本次新增仪表快照迁移。升级请先备份，回退请在独立实例恢复旧备份。

## 0.11.0 · 2026-12-19

Windows 安装向导改为浅色正文，保留深色品牌侧栏。首启语言选择与本机资源偏好联动，分区侧栏及分类页排序参照网页。连接实例后关闭窗口进入后台，托盘可恢复和完全退出。三端内测包与配套 Linux 服务端已校验，详见[验收记录](ACCEPTANCE.md)。

## 0.10.0 · 2026-12-19

首页和状态页共用服务端统计，Windows 增加本机 CPU 和内存采样。资源、网站、代码、开源软件可进入整页详情，网站图标保留本地回退。原工作台合入设置，桌面移除保存的搜索与提醒入口。Windows 重做安装向导。内测包和验证边界见[验收记录](ACCEPTANCE.md)。本次未部署到原有服务。

## 历史进度

2026-12-18，main 已同步至 5e2b8520e5689d7f8100b97f2bea93a9179b389d。桌面开发保留在当前工作树，未提交、推送或发布。原服务未改动。测试使用隔离实例。

Windows 11 x64，系统版本 10.0.26300，Go 1.26.12，Node 24.24.0，npm 12.2.3，Wails 3.1.0，PostgreSQL 16.16，WebView2 159.0.4402.55。根模块仍声明 Go 1.25。已追加 0028_desktop.sql、0029_resource_language.sql、0030_operations.sql 和 0035_desktop_language.sql。证据目录为 desktop/build/out/evidence，构建与命令见[开发指南](README.md)。

## 0.9.0

- 快进 16 个上游提交，合并原桌面改动。迁移新增 0035_language_revision 至 0048_sampler_cooldowns。保留同序号的桌面语言迁移。
- Web 与客户端复用 internal/app/search。来源登记、采集调度、磁盘保护和远程系统设置详见[对照报告](DOCKER_PARITY.md)。
- 新版内测安装包和配套 Linux 服务端已生成并核对校验值。升级和测试边界见[验收记录](ACCEPTANCE.md)。

## 模块跟踪与历史工作

|工作|依赖|状态|改动与验证|下一步|
|---|---|---|---|---|
|D01|无|进行中|desktop/go.mod、main.go、frontend、.github/workflows/desktop.yml。双模块测试、Windows 构建已通过|macOS 原生执行与 Ubuntu 24.04 验证|
|D02|D01|进行中|internal/platform、client、cmd/agent。TestIPC、TestAgentRestart 已通过|多用户、重复启动激活和崩溃重连|
|D03|D02|进行中|internal/pgmanager、build/versions.json。TestRestart、smoke.ps1 已通过|补异常中断、端口冲突重试以及程序与临时目录均无 ASCII 路径的覆盖|
|D04|D03|进行中|根 internal/bootstrap、desktop/internal/agent。无默认管理员、环境隔离、默认暂停采集|系统凭据服务锁定后的解锁引导|
|D05|无|进行中|internal/app/search、internal/web。TestClientRounds、TestRounds、TestIntent 等已通过|多出口、多 Worker 与撤权交错|
|D06|D02 D05|进行中|internal/clientapi、api/client/v1、desktop/internal/bridge。生成 20 个绑定，协议字段检查已通过|退避、过期状态及更多权限契约测试|
|D07|D04 D06|进行中|frontend/src。npm test、npm run build、WebView2 测试通过|拆分工作区、无障碍与多语校对|
|D08|D04 D05|进行中|internal/worker/runtime.go、desktop/main.go。等待出口监测停止，提供托盘、登录启动与退出|休眠、低电量、暂停后台联网和长测|
|D09|D03 D08|进行中|internal/backup、internal/worker/backup.go、bridge/export.go。真实归档已恢复到独立空库|受控切换和升级回退|
|D10|D06 D07|进行中|cmd/linkradar/devices.go、clientapi/api.go、client/remote_test.go。两台隔离 HTTPS 测试服务、权限拒绝及撤销通过|私有 CA 配置和真实 NAS 联调|
|D11|D07 D08|进行中|0028、app/search/saved.go、clientapi/directory.go。订阅重启读回通过|补提醒并发、标签与排名筛选、目录详情测试|
|D12|全部|进行中|desktop/build。三平台内测包已产出，见 0.9.0 记录|原生打包、签名、干净系统与持续 24 小时验证|

## 0.8.0 工作台、采集与初始化修复

- D03 在 Windows 中文程序目录复现 initdb 启动失败。仅对初始化输入目录使用短路径或临时副本，退出时清理。使用打包 Agent 重启及恢复演练通过。
- D06、D07 复用 Web 控制器，桌面规则和来源支持分页、关键词和启停过滤。来源统计改为分组查询。站点设置按提交范围更新。桌面协议保留表单 step、pattern 和 422 校验信息，前端不再丢失输入或触发 WebView 传输错误。
- D04、D08 本机工作台与采集进程使用相同的分类流水线。刷新可随时暂停。本机只读链接指向受保护的资源详情接口。新增可选服务测试和列表规范化。
- 升级 chromedp 至 v0.14.2，保留根模块 Go 1.25。独立 Edge 在旧版出现 Loopback 协议事件解析错误，升级后延迟页面采集通过。未增加迁移。
- D12 已生成三个内部验证包和配套服务端，见 [本轮验收](ACCEPTANCE.md) 与 [功能对照](DOCKER_PARITY.md)。

## 0.7.0 管理工作台与 Docker 功能核对

按 [功能对照](DOCKER_PARITY.md) 跟踪 Web 入口与桌面差异。状态延续上表，以下为增量记录。

|编号和依赖|状态|代码与验证|待办|
|---|---|---|---|
|D04、D06、D07，依赖 D02 和 D05|进行中|internal/web/workbench.go 与 workspace_controls.go 复用控制器，desktop/frontend/src/Workbench.tsx 渲染结构化控件。parity.mjs 核对 77 个注册项。TestClientRounds 验证管理读写和边界。|超大列表、完整本地化和更多表单回归。|
|D07、D08，依赖 D04 和 D06|进行中|internal/clientapi/origins.go 与 admin_collect.go 同步两处采集预算。desktop/internal/agent/access.go、services.go 和 LocalAccess.tsx 增加本机会话服务与独立配置。TestOptionalServices、TestAgentRestart、Windows WebView2 通过。|外部可选服务实际联调。|
|D09、D10，依赖 D03 和 D06|进行中|download.go 和 desktop/internal/bridge/export.go 增加受限下载，备份比对、恢复演练、权限隔离通过。工作台要求新管理授权。|可视化正式恢复和多设备并发。|
|D12，依赖各交付项|进行中|Windows 隔离安装、升级、卸载，Ubuntu 解包启动与采集，macOS 镜像往返。详细命令见 README 和验收记录。|签名、公证、目标平台实机全流程。|

## 0.6.0 原站搜索与多语言偏好

- 2026-12-17 拉取 origin/main 至 c84180a。保留 0.5.0 桌面工作区，合并命令入口、搜索、保存的搜索和查询代码。Web 与桌面共享搜索计划、证据快照、语言排序、出版信息和启动时的索引修复。
- 区分联网、收录库与 DHT 索引。来源中心分列已启用和当前可用数量，显示外部授权、爬虫与 SearXNG 限制。新增显式授权开关，旧请求未携带授权字段时保留原设置。
- 同一关键词更换范围或偏好可立即再次提交。记录搜索请求、引擎命中和写入数，标明索引没有可复查页面的情况。卡片支持多语言、跨语言和来源主机。精确语言筛选、订阅与分类计数采用一致的索引。
- 验证与产物见 [验收记录](ACCEPTANCE.md)。仍需 macOS 真机、Ubuntu 24.04、签名、公证与长期稳定性测试。未自动开启 DHT 节点或第三方关键词转发。未迁移现有生产部署。

## 0.5.0 分类切换、采集和任务中心

2026-12-17。对照 Docker 的公开状态、分类、筛选、活动接口和仓库的 admin_jobs、admin_run、admin_events、admin_collect 实现。部署版管理页面要求登录，未登录后台，未更改生产部署。

|范围|本轮交付|后续工作|
|---|---|---|
|D05、D07、D11|启动请求最大化。常驻分区栏和独立筛选侧栏。分类切换保留列表，按实例、会话、任务和审核范围隔离。选中整分区时使用列表实际总数。|大库频繁写入、目录返回位置、更多语言和缩放比例。|
|D04、D06、D08|任务中心加入队列、采集记录、入库条目、爬虫动态、运行统计和事件日志。心跳与租约同时有效才计为运行。支持条件取消、重试、失败入库多选重排、发布资源跳转和操作记录。新增爬虫预算和保留期设置。|事件按类型脱敏展示。批量站点与来源管理、资源合并拆分、分类规则编辑还未完全对齐。|
|D03、D09、D10、D12|0030_operations 增加任务、运行和入库查询索引。复用服务端统计采集器，按实例缓存。三端内测包和配套服务端已生成。|完整站点设置、外部集成、多节点联邦、升级回退、真实 NAS HTTPS 配对、Mac 真机、签名和长期验证仍待完成。|

详见[使用说明](README.md)和[验收记录](ACCEPTANCE.md)。未覆盖用户现有桌面端，未向外发布。

## 0.4.0 来源、筛选与目录

2026-12-17。只读对照部署版首页、影视、书籍、代码、网址、运行状态和更多筛选。公开状态页的一次快照显示 4,453 个收录来源，其中资源站 2,709、种子站 1,500、已启用采集器 315、其中自动 RSS 287。站点按并集计数，RSS 是子集。后续刷新有变化。部署页显示的 37,575 个种子网址与当前仓库内置 37,570 个相差 5 个，公开统计无法确认差异来源。本机新库独立积累，未从原服务迁移或同步数据。

|范围|本轮交付|尚需验证或开发|
|---|---|---|
|D05、D06|搜索列表和筛选共用可见性、链接证据与版本条件，加入单引擎筛选和链接归属。新增目录统计、来源清单和采集设置接口，重建 Wails 类型与 OpenAPI。|批量来源管理、更多服务端管理项、旧版远程服务兼容提示。|
|D07、D11|来源页区分任务、引擎、自动订阅、资源站、种子站、发现网站与种子清单。搜索与资源库提供八个分区、分区标签、平台、时间、语言、状态、紧凑列表和网格。网址和代码使用独立目录。支持带人工分类和标签的事务导入。保存搜索保留新增长期条件。|语言采用本地启发式估计。筛选面板按频率返回最多 1,200 个标签和 100 个来源，支持直接输入精确标签。补完整的站点详情、代码趋势图和其他管理页面。|
|D04、D08|种子网址、域名排除、内置开关、采集主题与任务间隔均可修改。桌面爬虫默认上限保持每轮 120 页、4 并发，用户可主动调整，仍受原来源限制。|自动采集依赖目标站可用性，个别 RSS 仍报告网络错误。未完成休眠、低电量、长期稳定性复核。|
|D03、D09、D10、D12|追加 0029_resource_language，验证隔离升级、备份恢复、独立 Linux Web 服务与 15.5 万条合成资源测试。三端内测包和配套服务端见 desktop/build/out。|macOS 原生执行、Ubuntu 24.04、签名、公证、受控回退及真实 NAS HTTPS 配对待验证。|

本轮没有改动现有服务器、用户数据库或已安装程序。测试详情见[验收记录](ACCEPTANCE.md)。完整 Web 后台功能对齐仍在进行。

## 0.3.0 自动采集修复

Windows 0.2.0 独立空库允许自动采集后，前 105 秒保持一个执行任务及 23 个排队任务，三个目录的可见计数一直为零。桌面旧版把所有普通来源及待入库任务交给同一个后台执行位，长任务会阻塞后续来源。首页还把未暂停等同于正在采集，计数只在进入或手动刷新时读取。

|工作|改动|证据或后续|
|---|---|---|
|D02、D04、D08|桌面按 RSS、GitHub、全网爬虫、关键词、其他来源、待入库分配工作进程内的并发。沿用原后台队列，在领取时分组。保留现有优先级、去重和租约。全网爬虫单次最多 120 页、并发不超过 4。普通服务端继续使用原队列策略。|internal/jobs/jobs.go、internal/worker/runtime.go、discover.go。安装包实测旧队列恢复。|
|D06、D07|受权限保护的采集状态、来源最近完成的运行及入库统计。状态依据心跳和有效租约。任务显示来源，首页加载最近收录，支持点击详情。|internal/clientapi/activity.go、Collection.tsx、Workspace.tsx 和 v1 契约。仍需大型资料库性能测试。|
|D07、D08|支持添加公开 RSS、查看异常和待审核、恢复未执行的到期来源。单独的本机后台联网开关支持取消和恢复。修复快速再次提交被 400 毫秒防重复窗口吞掉的问题。|TestAutomaticCollection、TestClientRounds、WebView2。低电量、休眠恢复和磁盘空间变化策略仍待补。|
|D09、D10、D12|Windows 安装前检查正在使用的程序文件。新旧程序用一个临时实例做升级测试。新 Linux 服务端在独立测试库和本机回环验证。未替换现有 Docker 服务。|Windows 升级保护、归档演练和卸载通过。未完成旧版原地回退、macOS 实机和正式签名。|
|T16|旧版隔离测试第 1,190 个样本累计 5,945,472 毫秒，失败数 0。|旧版测试持续运行，调度路径已变化，不能作为 0.3.0 的 24 小时通过证据。|

版本没有新增数据迁移。首次建库仍须主动选择采集，升级不修改用户开关。本次测试证据位于 desktop/build/out/evidence/0.3.0，检查记录见[验收清单](ACCEPTANCE.md)。

## 0.2.0 内测

|项目|本次结果|限制|
|---|---|---|
|D01、D02|Windows 构建、Linux 与 Apple Silicon 交叉编译。Ubuntu 虚拟桌面实际打开本机库。|macOS 真机、崩溃重连待测。|
|D03、D04|desktop/build/relocate.sh 修复 Linux 移动安装目录后 libpq 加载失败。两平台真实 PG 初始化、重启和备份恢复成功。|Windows 程序文件夹含中文仍有风险。启动中断、密钥服务锁定待演练。|
|D05、D06|客户端 v1、Wails、桌面和 Web 共享查询。internal/acceptance/desktop_test.go 包括设备、资源、筛选、设置、冲突、撤权及每轮计数。|冲突、跨用户并发仍需扩展。|
|D07|官网 mark.svg 与图标、桌面首页、最近搜索、来源报告、目录筛选、资源导入和编辑、待审核、来源调度、设置、存储。见 Workspace.tsx、Controls.tsx。|部分高级管理、长文本、12 语种人工校对待补。|
|D08、D09|本机可配置代理、采集、时限、自动备份。pgmanager/rehearse.go 验证带任务摘要的本机备份，独立临时库恢复和篡改拒绝测试通过。|未实现覆盖原库的回退、跨大版本升级、休眠和电量策略。|
|D10|Ubuntu 独立新版 Web 与数据库测试配对、二次兑换拒绝、资源导入、只读设备与撤销。现有部署缺少协议，未改动。|新 Web 测试使用本机回环。HTTPS 客户端用独立 TLS 测试服务器验证。|
|D11|重搜复用保存条件，支持编辑筛选。网址分类和标签，代码分类、语言和 Stars、Forks、更新排序已接入。|完整提醒并发、实时排名变化、目录返回位置等仍待验证。|
|D12|desktop/build/out 中提供 EXE、DEB、DMG、配套 Linux 测试服务端和 SHA256SUMS。|内测，禁止以正式签名版发布。详见验收记录。|

## T16 隔离业务长测

2026-12-16 21:15:28（北京时间）以单独的新运行开始，目标 24 小时。Ubuntu 测试目录为 ~/linkradar-soak-cQLrlh，容器 lr-test-cQLrlh 限制 1 CPU、1200 MiB、无外部网络，仅挂载本轮隔离目录和测试用户表。使用本机 PostgreSQL 16.16、私有 Unix socket 和两家回环假来源。测试二进制 SHA-256 为 2d4e0420b89c3f212a52ed3bcdd9c2da3329328ac110a1d3ab54bc916869d700，根模块基线 750cd4c 加工作树改动。

首轮在普通宿主网络下 42.77 秒触发额外空查询的请求计数断言，未定位这些请求的来源。失败日志为 soak-interrupted.log。一次容器预检因缺 UID 映射未能初始化，随后单独挂载测试用户表。现有运行沿用同一测试二进制。没有拼接历史时长。soak-progress.json 记录 19 个样本，耗时 90493 ms，延迟 P50 为 475 ms，P95 为 517 ms，队列峰值 0，失败数 0。桌面窗口环节另有约 17 秒的短测 desktop-monitor.jsonl。两项均不能计作整机持续 24 小时通过。

重新接续时先在 Ubuntu 执行下面的命令。正常结束时测试会停止自己的 PostgreSQL，容器自动移除，保留日志和临时数据库。若要提前结束本轮，核对名称和目录后执行 `docker stop --time 45 lr-test-cQLrlh`。中断样本不能作为连续运行证据。

```sh
cd ~/linkradar-soak-cQLrlh
python3 soak-report.py samples.log
tail -5 run.log
if test -f exit-code; then cat ended exit-code; fi
```

## 0.1.0 历史记录

- 最新验证为根 go vet ./...、隔离 TestRootSuite、desktop 下 go test -count=1 -v ./...、go vet ./...、node build/protocol.mjs --check、前端 npm test 与 npm run build、Windows WebView2 三轮联调、安装卸载冒烟。长测和非 Windows 原生流程均未执行。无残留的本轮 Agent、WebView 测试宿主或 PG 进程。
- 下次先执行 git status --short，读取本文件和 ACCEPTANCE.md。首要复现项是将 LR_TEST_PG_BIN 指向含中文的 EDB 程序路径，在 desktop 下运行 go test -count=1 -v -run TestRestart ./internal/pgmanager。已知 ASCII 程序路径配合中文数据路径可通过，不能通过清空已有库重试。
- 本机工具链和中间日志位于 .local，已用本地 Git exclude 排除。两次早期隔离测试目录在系统临时目录内，自动审批阻止删除。最新安装测试确认整目录已移除。
