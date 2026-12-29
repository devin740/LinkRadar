# 运维手册（OPERATIONS）

## 1. 部署

前提：Linux 服务器（已验证目标见 ACCEPTANCE.md）、Docker Engine 24+ 与 Compose v2、可访问来源站点（必要时配置出口代理）。

```bash
git clone <your repo> LinkRadar && cd LinkRadar
./scripts/init.sh                 # 生成 .env（随机数据库口令和内部令牌），权限 600
docker compose up -d --build      # 构建 linkradar 镜像，启动 postgres / migrate / web / worker
docker compose ps                 # migrate 应为 Exited (0)，web healthy
docker compose exec web linkradar setup-admin  # 交互式创建首个管理员
```

新安装的宿主机端口默认为 `7373`，容器内部仍监听 `8080`。安装脚本会保留已有 `.env` 的 `LR_HTTP_PORT`。若端口冲突，可把它改为本机空闲的端口，执行 `docker compose up -d web` 并同步调整反向代理、书签和 MCP 地址。直接运行二进制时用 `LR_LISTEN` 配置监听地址。

访问 `http://<服务器>:7373/`，后台 `/admin`。另建管理员 / 重置口令：

```bash
docker compose run --rm migrate admin create --username alice
docker compose run --rm migrate admin reset --username admin
```

> 若项目目录路径包含非 ASCII 字符（如中文），Docker BuildKit 可能报 `x-docker-expose-session-sharedkey contains value with non-printable ASCII characters`。把项目放在纯 ASCII 路径（或通过 ASCII 符号链接进入）后再构建。

### 无法访问 proxy.golang.org 的服务器

在 `.env` 中设置 `GOPROXY=https://goproxy.cn,direct`（或其他 Go 模块代理）。Docker Hub 拉取慢或失败时请配置 Docker 的 registry-mirrors。

### 端口与网络

| 端口 | 服务 | 是否公开 |
| --- | --- | --- |
| 7373/tcp（`LR_HTTP_PORT`） | web | 是（建议放在 HTTPS 反向代理后，设置 `LR_PUBLIC_URL=https://...` 与 `LR_TRUST_PROXY=true`） |
| 5432 PostgreSQL | 内部 | **否**，只在 compose 内部网络 |

只想绑定本机（例如前面有 nginx）：`.env` 中 `LR_HTTP_BIND=127.0.0.1`。

### 出口代理

服务器不能直连部分来源时：`.env` 设置 `LR_FETCH_PROXY=http://代理:端口`（站点适配器、全网爬虫、搜索引擎、链接检查都经此出口）。爬虫从不隐式使用 `HTTP(S)_PROXY`；经代理时仍先解析并校验目标地址（拒绝内网）。

## 2. 自动采集如何配置、如何确认在运行

* 来源在后台“来源”页启停、调整间隔/预算/请求间隔/冷却，或编辑适配器 JSON 配置。保存后下个调度周期（≤10 秒）生效。
* **无需任何人访问网页**：worker 内的调度器每 10 秒检查到期来源并入队。确认方法：
  1. 后台“概览”→ Worker 心跳为“存活”；
  2. “来源”页“最近成功”“下次运行”在推进；“任务中心”有 discover 任务和运行记录；
  3. 命令行：`docker compose exec worker linkradar observe --hours 6`。
* “立即运行 / 立即运行回补 / 暂停 / 恢复 / 解除冷却 / 重置回补”在来源详情页。
* 失败任务在“任务中心”按状态筛选（dead = 重试耗尽），可单条重试；入库失败的暂存条目可“全部重新入库”。
* 在 `/admin/collect` 分别管理网站发现、资源采集与 GitHub。先检查 `/api/status` 快照时间、`engines` 的最近一小时新增、成功轮次及队列。站点未增长时检查 `directory_frontier.reason`、`next_at` 和网站发现开关。项目未增长时检查配额、游标、来源冷却和 `repo_discoveries`，不要通过扩大资源权限解决。详见[发现规则](DISCOVERY.md)。
* `/admin/collect#automatic` 可查看自主爬虫探查过的网站、其中发现资源的网站和待处理页数。迁移 0074 增加独立任务标记与目录线索，默认关闭自动探查。启用后若队列无进展，检查网站发现、跨域发现、资源提取开关、排除域名和全局暂停状态。`directory_frontier.resource_lead` 标出从资源页发现的新站，`probed_at` 记录实际探查，`crawl_frontier.automatic` 标记自动页面。发现资源后先看资源管理的待审核列表。恢复旧程序前须暂停采集，旧版本无法识别自动任务标记，建议恢复配套的迁移前备份。
* 自主爬虫卡片的首行显示累计探查数和当前队列。近 24 小时的新站线索按首次提交统计，收录数只计其中本期首次入库且当前正常的网站。新增链接按首次入库的自动页面去重，包含待审核或隐藏的链接。项目统计涵盖由自主爬虫发现或探查过的网站，待核验数只统计本期提交且仍在队列中的线索。新增数来自升级后已结束的 GitHub 轮次 `crawl_runs.stats.site_projects`，只计网页核验实际创建的项目，排除 GitHub 常规搜索和已有项目更新。现存队列与收录状态可能随复查变化。统计缓存 30 秒，刷新页面查看。
* 网址库分类规则在表 `site_rules`（与资源分类同一套规则引擎）；后台可逐个修改网站分类或隐藏网站，人工修改会锁定，点「自动」解除。
* 关键词采集（网盘聚合搜索）：每 15 分钟一轮，每轮 `topics_per_run`（默认 6）个关键词，来源与复查间隔：用户热词（需同时开启热搜与后台复用，6 小时）、近 3 天站点新采集影视作品的片名（7 天，用于在其他网盘找到同一作品）、内置主题词与人工关键词（24 小时）。人工关键词写在 `netsearch` 来源配置 `{"topics": ["关键词1", ...]}`，优先执行。记录在 `harvest_topics` 表（`runs`、`last_found`、`total_found`）。
* 采集速度：站点来源的回补默认每 2 分钟一轮（每轮 5 个列表页、最多 60 个详情页，请求间隔 2 秒），回补完成后自动停止；可在来源详情页调整“回补间隔 / 请求间隔 / 页数 / 详情页预算”。
* 网盘搜索引擎：每个引擎是一个 `search-<引擎>` 来源，可在「来源」页单独停用；连续 3 次失败自动冷却（翻倍，最长一天）。`docker compose exec worker linkradar search 关键词` 可直接查看各引擎在当前网络下的结果与耗时；`linkradar check-link <链接>` 检查单个分享链接。

## 3. 后台系统设置（运行时，无需重启）

后台侧栏“设置”各分组的运行参数保存在数据库（`settings` 表 `app` 键），web 与 worker 在 10 秒内生效：

| 分组 | 设置 |
| --- | --- |
| 采集与发布 | 暂停全部自动采集（手动“立即运行”仍可执行）、新资源自动发布、显示成人内容（默认关闭） |
| 运行与统计 | 公开运行状态页、搜索记录、后台复用近期搜索 |
| 搜索 | 在线补充搜索开关、每 IP 每分钟在线/本地搜索次数、单次在线搜索预算 |
| 链接检查 | 开关、有效链接复查间隔、每批数量 |
| 数据保留 | 运行记录、事件、已完成任务的保留天数 |

环境变量（下一节）只提供首次默认值与部署级参数（并发、代理、外部服务地址等）。

## 3.1 关键配置（`.env`）

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `LR_WORKERS_BACKGROUND / INTERACTIVE / CHECK / MAINTENANCE` | 3 / 2 / 1 / 1 | 各通道并发；在线搜索走 interactive，不会挤占后台采集 |
| `LR_FETCH_MAX_BYTES` | 8 MiB | 单个响应上限 |
| `LR_SEARCH_TASK_BUDGET` | 90s | 单次执行预算。页面读取结果不重新发起外部搜索 |
| `LR_ONLINE_SEARCH_PER_MINUTE` / `LR_LOCAL_SEARCH_PER_MINUTE` | 6 / 120 | 每 IP 限流 |
| `LR_CHECK_INTERVAL`、`LR_CHECK_BATCH` | 168h、20 | 链接复查周期与每批数量（每 10 分钟一批） |
| `LR_AUTO_PUBLISH` | true | false 时新资源进入“待审核” |
| `LR_HIDE_ADULT` | true | 「成人」分类默认不在前台显示（后台设置可随时切换） |
| `LR_RETAIN_*`、`LR_RAW_SAMPLE_MAX_ROWS` | 30/14/7 天、200 | 运行记录、事件、已完成任务、原始样本的保留 |
| `LLM_PROVIDER` 等 | none | 可选模型辅助分类，见 README |
| `LR_DEMO_MODE` | false | 仅演示环境使用独立空库。migrate、web、worker 同设为 true，迁移自动装入固定虚拟样本。demo-load 可幂等重放，不接受外部文件。worker 空闲，禁止外部搜索和导出。切回普通模式必须换回普通库。 |

来源级预算（页数、详情数、请求间隔、超时、重试、冷却）在后台来源页设置。

## 4. 资源保护与日志保留

* 初始化脚本按 Docker 可见逻辑 CPU 数生成配额。默认四个常驻容器合计最多使用 80% 的 CPU 时间，PostgreSQL、Worker、Web、浏览器分别占整机的 42%、19%、10%、9%。各容器独立限额。整机 CPU 统计还包含其他服务，负载升高不会暂停采集。更换核心数后可用 `bash scripts/cpu-budget.sh` 重新计算，核对并更新 `.env` 中的 `LR_CPUS_*` 再重建容器。
* Worker 每 5 秒检查根目录、备份卷和配置的 `LR_STORAGE_PATH`。任一盘使用率达到 95% 时暂停后台采集，全部低于 94% 才解除磁盘保护。管理员手动暂停仍然有效。若数据库另挂数据盘，请将同一文件系统的目录以只读方式挂载给 Worker，并把容器内路径设为 `LR_STORAGE_PATH`。搜索、日志和数据库维护仍可能占用空间。

* 容器日志：json-file，单文件 20 MB × 3~5 个。
* 数据库：`retention` 任务每小时清理过期运行记录（每来源至少保留最近 50 次）、事件、已完成任务、过期搜索任务、限流计数、过期会话、超过 180 天的检查记录；原始页面样本最多保留 `LR_RAW_SAMPLE_MAX_ROWS` 条（每条 ≤256 KB）。
* 资源、链接、来源记录长期保存，不自动删除。
* 实测（约 3.9k 资源 / 5.2k 链接）数据库 31 MB；空闲时 web ≈8 MB、worker ≈9 MB、PostgreSQL ≈47 MB 内存（全网爬虫运行时 worker 随并发数增加）。没有长时间、大规模的容量测试，**不提供容量保证**；全网爬虫长期运行后网址库与爬取队列会持续增长，请监控磁盘。

## 5. 搜索、隐私和部署模式

默认端口为 `7373`。一键安装在服务就绪后提示输入管理员用户名（直接回车使用 `admin`），再输入两次密码（12–72 字节，输入时不显示）。数据库只保存密码哈希。直接打开网站即可浏览，进入 `/admin` 时用刚创建的账号登录。公网登录请使用 HTTPS。

手动部署时，先运行 `./scripts/init.sh` 生成随机密钥，执行 `docker compose up -d`，服务就绪后运行 `docker compose exec web linkradar setup-admin`。如果首次安装中断或没有交互终端，请在安装目录（默认 `~/linkradar`）用交互终端执行同一条开户命令。旧版未完成的网页向导仍支持显式配置的 `LR_SETUP_TOKEN`，新安装默认留空。

已有管理员时 `/setup` 关闭，升级不会修改其密码。旧版使用安装时生成的 `LR_ADMIN_PASSWORD`，已改密时用当前密码。忘记密码请在受保护的本机终端运行上方重置命令，将 `admin` 换成实际用户名。无人值守安装仍支持显式提供 `LR_ADMIN_USER` 和 `LR_ADMIN_PASSWORD`，首次登录须更改初始密码。未配置设置码与初始密码时，使用本机 CLI 创建管理员。

### 跨机器导入与导出

1. 在源机的管理后台「数据备份」创建并下载文件，或运行 `scripts/backup.sh`。备份包含账号哈希、来源和应用配置，按敏感数据保存。新导出排除活动登录会话。独立保存部署环境变量，数据库包不含 `.env`。
2. 在目标机安装同版或更新版代码，先在目标机器的受保护环境启动 Compose 服务。复制可信的自有备份，运行 `scripts/restore.sh backups/文件名.dump`，核对后输入 `restore`。目标机需有足够空间同时保留原库和导入库。不要用不可信的数据库转储。
3. 导入在独立数据库进行。脚本清除历史会话、核对迁移和校验和，升级成功后才暂停服务并在事务中切换库名。启动新实例时执行 `docker compose up -d`。使用源账号重新登录，检查 `/readyz`、来源开关和资源计数。
4. 脚本输出 `lr_previous_…` 为原数据库。需要回退时先停止 Web、Worker 和其他写入进程，连接 `postgres` 管理库，在同一事务中将现库重命名为保留名、将原库改回 `linkradar`，恢复对应的应用版本。确认无误后由管理员决定原库保留时间。

默认 `LR_PRIVATE_MODE=false`，访客可浏览、搜索，设置及管理操作需要管理员登录。修改后请重建 Web 服务。显式设置 `LR_PRIVATE_MODE=true` 时，除静态文件、存活和就绪检查、登录外要求有效后台会话，首次改密完成后才能访问资源。RSS、MCP、API 以及原有额外令牌检查也受此限制。只会传令牌的客户端无法访问私有部署。反代须禁用动态页面缓存，切换时清理旧缓存。管理员入口建议使用 HTTPS。

完整模式使用 `docker compose up -d`。新装轻量模式用 `docker compose -f compose.yaml -f compose.light.yaml up -d`。从完整模式切换前先 `docker compose stop browser`。每次重建保持相同文件组合。单独清空 `LR_BROWSER_URL` 只关闭动态渲染。演示导入需要明确开启 `LR_DEMO_MODE`，请用独立项目、端口和数据库，避免统计混用。

- 关键词经 `POST /search` 后跳转。旧 `/search?q=…` 只预填，精确标识仍本地定位。分享链接请使用表单，避免把原文写入 GET 访问日志。在线结果的资源详情展示库中其他可见链接，卡片只计本轮命中。普通搜索 1–60 字，启用的来源会收到允许的正向词。无 JS 可提交并手动刷新，离线后需再次明确提交才能重查。
- `POST /api/search/online` 接受 JSON 或表单的 `q`、可选 `request_id`。保留 Cookie 并按意图使用不同随机标识。相同会话重传同一意图复用任务，冲突返回 409。旧客户端不提供标识时每次新建。202 后读取 `GET /api/search/tasks/{id}?page=1&per_page=100`，翻页带上首次 `result_version` 对应的 `v`。精确或离线提交返回 200 和会话内读取地址。无归属历史任务不能重放。只读资源 API 和 MCP 仍查询本地公开库。
- 任务保留 30 分钟的读取窗口，过期返回 410，物理清理后返回 404。按小时清理，任务及离线回执每批 500，单次每类至多 20 批。离线直接回退只保存带会话校验的一次性摘要、匿名计数，地址令牌加密。在线查询会写任务，可能进入热搜。热搜默认开启，`reuse_searches` 默认关闭。两者均开启才允许热词进入后台采集。热词按最近 7 天展示，搜索计数按当前分钟及之前 1439 分钟计算，8 天后清理统计桶。旧累计值不补写。避免记录完整 URL、Cookie、请求体或数据库转储。
- 保存搜索仅限当前管理员。首次保存、改条件、暂停后恢复均以当时可见内容建立基线。仅改名不清空。全部已读只确认页面展示的通知边界。站内提醒由本机作业消费，不自动代用户发起外部搜索。

系统设置按表单写入，保存一个分组不会覆盖其它分组的新值。站点来源列表的调度间隔以秒为单位，旧客户端提交的分钟数仍兼容。

首页统计过期时先显示上一次的数字和采样时间，并在后台重新统计。采集进程的在线状态和磁盘暂停标记单独刷新。进程正常退出后从在线计数中移除，意外中止时按心跳过期时间判断。

## 6. 升级、备份与回退

0024–0027 添加搜索证据、租约代次、暂存重试、分类进度、统计和私有提醒。禁止新旧版本混跑。记录当前镜像摘要、配置、卷和备份时间。以下以完整模式为例，轻量安装保持覆盖文件。

1. 关闭外部写入口，停用同库所有副本的 Worker、Web、定时任务和导入脚本。执行 `docker compose stop worker web`。保留 PostgreSQL 和原卷。确认无旧消费者。
2. 使用与数据库同主版本的工具生成唯一命名的备份。下例的 `CHECK_DB` 须为新建验证库名。验证失败即暂停切换。备份含会话、私有提醒和密钥，限制权限并加密保管。

```bash
set -eu
umask 077
DUMP="linkradar-$(date -u +%Y%m%dT%H%M%SZ)-$$.dump"
CHECK_DB="lr_verify_$(date +%s)_$$"
docker compose exec -T postgres pg_dump -U linkradar -Fc linkradar > "$DUMP"
docker compose exec -T postgres createdb -U linkradar "$CHECK_DB"
docker compose exec -T postgres pg_restore --exit-on-error -U linkradar -O -x -d "$CHECK_DB" < "$DUMP"
docker compose exec -T postgres psql -U linkradar -d "$CHECK_DB" -c 'SELECT count(*) FROM schema_migrations'
```

3. 比对原库与验证库的资源、链接、来源、抑制、人工锁、任务和已存在的提醒，抽样检查标题和链接身份。使用同一新版镜像执行 `docker compose run --rm migrate` 和 `docker compose run --rm migrate check`。迁移中断排除故障后重跑，校验和冲突应核对版本。不要修改已应用的 SQL。
4. 先启动新版 Web 并检查 `/readyz`、管理员登录和只读资源，再启动匹配版本的 Worker、验证心跳与模拟搜索。确认权限与计数后恢复流量。旧在线作业不作为本轮证据。
5. 本次升级不支持只换回旧程序。停止所有写入，保留故障库及最新快照，在另一个空库恢复升级前备份并对账。旧版应用只指向通过核验的恢复库，按旧版配置启动。备份后新增记录另行导出，核对身份、抑制、锁、账号与提醒后受控补录。不要覆盖原库或对用户实例运行替换式 restore.sh。

## 7. 故障排查

| 现象 | 排查 |
| --- | --- |
| 首页为空 | 后台概览是否有存活 worker；来源是否启用；任务中心是否有 dead 任务；`docker compose logs worker` |
| 某来源一直 0 产出 | 来源详情页“零产出原因”与“原始页面样本”（纯文本查看）：`structure_changed` → 站点改版需更新解析；`access_restricted` → 验证页/403，已自动冷却，不要尝试绕过；`network_error` → 检查出口/代理 |
| 来源被冷却 | 来源页显示冷却截止时间；“解除冷却”可立即恢复（若原因未解除会再次冷却） |
| 联网搜索没有结果 | 「来源」页各 `search-*` 引擎的状态与最近错误；`linkradar search 关键词` 逐引擎诊断；来源故障不会触发离线回退 |
| 链接大量“已失效” | 查看资源详情的检查记录；整批 ≥80% 失效会被判为检查器异常不应用（事件 `checker_anomaly`） |
| 迁移失败 | `docker compose logs migrate`；checksum 不一致说明迁移文件被改动 |

## 8. 长期运行观察

```bash
docker compose exec worker linkradar observe --hours 24        # 文本报告：真实运行时长、各来源产出、错误、恢复事件
docker compose exec worker linkradar observe --hours 24 --json # 结构化
# cron 每小时记录一次快照：
0 * * * * cd /opt/LinkRadar && scripts/observe.sh >/dev/null 2>&1
scripts/observe.sh --summary                           # 汇总最近 7 天
```

报告只陈述数据库中的事实（首次运行时间、实际观察时长、Worker 心跳、各来源完成/部分/失败次数、新增与更新数、租约回收/来源冷却/检查器异常次数、逐小时新增），不给出稳定性结论。

## 容量保护与演示库隔离

系统设置 → 数据保留可以设两个额外阈值，单位均为 MiB，0 表示不启用额外限制。空间预算合计当前数据库和 LinkRadar 管理的备份，数据库已经包含索引。索引大小作为其中一项单列。WAL、临时文件、其他库、系统缓存和正在写入的备份不在这个估值里，仍需监控卷余量。预留量按每个文件系统检查，多个路径落到同一设备只计一次。Web 与 Worker 都需要能读取相同挂载，数据库异盘时将所在卷目录只读挂载并设置 LR_STORAGE_PATH。未配置时无法确认数据库盘，已配置的卷读不到则保护暂停。

Worker 复用 5 秒采样。任一卷达到 95% 或触及额外阈值时暂停后台采集、校验、原生 DHT、扩采与大批量归类，阻止新备份。查询任务、心跳、事件、数据库维护及已有保留策略仍可能写盘。预算不构成文件系统硬配额。已启动的外部操作可能需要时间退出。全部卷低于 94%，已启用的预算使用量低于其 99%，预留余量高于配置的 101% 后解除保护。首分钟每轮最多派发四个到期来源，仍遵守手动暂停与站点冷却。重启参考上一次 Worker 心跳。原备份保留策略不变，空间保护不主动删库或清除备份。手动删除先核对文件、大小和确认框，提交前可取消。

未受保护时每小时尝试记录当天首次容量快照，每个 UTC 日一行。取 7 天或 30 天前的记录和当前实测值，按实际经过时间折算日均净增长。仅在启用预算且净增长为正时估算到预算的天数。无历史样本或净增长非正时给出原因。此估算并不预测宿主机其他程序的用量。

演示必须另建空数据库、独立运行目录、端口和配置。仅演示环境的 migrate、web、worker 同时设置 LR_DEMO_MODE=true，先运行 migrate。首迁移写入数据库标识，演示模式拒绝接管普通库，普通模式也拒绝复用演示库。demo-load 只重放内置样本。无须为演示配置第三方凭证、真实来源、共享、渲染服务或 DHT。搜索只读本地样本，模拟状态不能用于评估公网覆盖。回退时停止演示进程，切回普通配置和原普通库，不要手工移除标识。
