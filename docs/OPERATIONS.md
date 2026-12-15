# 运维手册（OPERATIONS）

## 1. 部署

前提：Linux 服务器（已验证目标见 ACCEPTANCE.md）、Docker Engine 24+ 与 Compose v2、可访问来源站点（必要时配置出口代理）。

```bash
git clone <your repo> LinkRadar && cd LinkRadar
./scripts/init.sh                 # 生成 .env（随机数据库口令、内部令牌、管理员口令），只显示一次管理员口令
docker compose up -d --build      # 构建 linkradar 镜像，启动 postgres / migrate / web / worker
docker compose ps                 # migrate 应为 Exited (0)，web healthy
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
* 全网爬虫（来源 `webcrawl`）：每分钟调度一轮，每轮最长 8 分钟、默认 32 个并发、最多 3000 页；每个网站两次请求至少间隔 3 秒（robots.txt 的 Crawl-delay 更长时取其值，上限 60 秒），429/Retry-After 会暂停该网站。普通网站只抓首页附近少量页面用于描述和分类；标题像资源站的网站最多 150 页；发现过网盘/磁力链接的网站最多 20000 页、深度 8，首页与列表页每 6 小时回访。种子网址与排除域名在「管理后台 → 网址库」编辑，其余参数写在来源配置 JSON（`site_pages`、`candidate_pages`、`resource_site_pages`、`max_depth`、`resource_max_depth`、`new_hosts_per_page`、`recrawl_hours`、`resource_recrawl_hours`、`queue_cap`、`run_minutes`）。遇到验证码/人机验证页面只记录为“访问受限”，不做绕过。
* 网址库分类规则在表 `site_rules`（与资源分类同一套规则引擎）；后台可逐个修改网站分类或隐藏网站，人工修改会锁定，点「自动」解除。
* 关键词采集（网盘聚合搜索）：每 15 分钟一轮，每轮 `topics_per_run`（默认 6）个关键词，来源与复查间隔：用户热门搜索（6 小时）、近 3 天站点新采集影视作品的片名（7 天，用于在其他网盘找到同一作品）、内置主题词与人工关键词（24 小时）。人工关键词写在 `netsearch` 来源配置 `{"topics": ["关键词1", ...]}`，优先执行。记录在 `harvest_topics` 表（`runs`、`last_found`、`total_found`）。
* 采集速度：站点来源的回补默认每 2 分钟一轮（每轮 5 个列表页、最多 60 个详情页，请求间隔 2 秒），回补完成后自动停止；可在来源详情页调整“回补间隔 / 请求间隔 / 页数 / 详情页预算”。
* 网盘搜索引擎：每个引擎是一个 `search-<引擎>` 来源，可在「来源」页单独停用；连续 3 次失败自动冷却（翻倍，最长一天）。`docker compose exec worker linkradar search 关键词` 可直接查看各引擎在当前网络下的结果与耗时；`linkradar check-link <链接>` 检查单个分享链接。

## 3. 后台系统设置（运行时，无需重启）

后台“系统设置”中的项目保存在数据库（`settings` 表 `app` 键），web 与 worker 在 10 秒内生效：

| 分组 | 设置 |
| --- | --- |
| 采集与发布 | 暂停全部自动采集（手动“立即运行”仍可执行）、新资源自动发布、显示成人内容（默认关闭） |
| 站点与外观 | 站点名称、副标题、Logo、公告、页脚、默认主题、每页条数、公开运行状态页、热门搜索 |
| 搜索 | 在线补充搜索开关、每 IP 每分钟在线/本地搜索次数、单次在线搜索预算 |
| 链接检查 | 开关、有效链接复查间隔、每批数量 |
| 数据保留 | 运行记录、事件、已完成任务的保留天数 |

环境变量（下一节）只提供首次默认值与部署级参数（并发、代理、外部服务地址等）。

## 3.1 关键配置（`.env`）

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `LR_WORKERS_BACKGROUND / INTERACTIVE / CHECK / MAINTENANCE` | 3 / 2 / 1 / 1 | 各通道并发；在线搜索走 interactive，不会挤占后台采集 |
| `LR_FETCH_MAX_BYTES` | 8 MiB | 单个响应上限 |
| `LR_SEARCH_TASK_BUDGET`、`LR_SEARCH_POLL_SCHEDULE` | 90s、0s,3s,7s,12s,20s,32s,50s | 联网搜索预算与读取日程（连续两次无新增即完成） |
| `LR_ONLINE_SEARCH_PER_MINUTE` / `LR_LOCAL_SEARCH_PER_MINUTE` | 6 / 120 | 每 IP 限流 |
| `LR_CHECK_INTERVAL`、`LR_CHECK_BATCH` | 168h、20 | 链接复查周期与每批数量（每 10 分钟一批） |
| `LR_AUTO_PUBLISH` | true | false 时新资源进入“待审核” |
| `LR_HIDE_ADULT` | true | 「成人」分类默认不在前台显示（后台设置可随时切换） |
| `LR_RETAIN_*`、`LR_RAW_SAMPLE_MAX_ROWS` | 30/14/7 天、200 | 运行记录、事件、已完成任务、原始样本的保留 |
| `LLM_PROVIDER` 等 | none | 可选模型辅助分类，见 README |
| `LR_DEMO_MODE` | false | 仅演示环境：允许 `linkradar demo-load` 导入带“测试数据”标记的离线样本 |

来源级预算（页数、详情数、请求间隔、超时、重试、冷却）在后台来源页设置。

## 4. 磁盘与日志保留

* 容器日志：json-file，单文件 20 MB × 3~5 个。
* 数据库：`retention` 任务每小时清理过期运行记录（每来源至少保留最近 50 次）、事件、已完成任务、过期搜索任务、限流计数、过期会话、超过 180 天的检查记录；原始页面样本最多保留 `LR_RAW_SAMPLE_MAX_ROWS` 条（每条 ≤256 KB）。
* 资源、链接、来源记录长期保存，不自动删除。
* 实测（约 3.9k 资源 / 5.2k 链接）数据库 31 MB；空闲时 web ≈8 MB、worker ≈9 MB、PostgreSQL ≈47 MB 内存（全网爬虫运行时 worker 随并发数增加）。没有长时间、大规模的容量测试，**不提供容量保证**；全网爬虫长期运行后网址库与爬取队列会持续增长，请监控磁盘。

## 5. 备份与恢复

```bash
./scripts/backup.sh          # backups/linkradar-<UTC>.dump，保留最近 14 份
./scripts/restore.sh backups/linkradar-20261213T203206Z.dump   # 交互确认后替换库
```

恢复流程：停 web/worker → 重建库 → `pg_restore` → `linkradar migrate`（只向前迁移）→ 启动。已实测：备份后 `docker compose down && up` 数据不变；恢复到新库后资源/链接/出现记录/来源/游标计数一致（见 ACCEPTANCE.md）。

卷：`pgdata`（全部数据）。也可用卷级快照，但需先停 postgres 或使用 `pg_dump`。

## 6. 升级、兼容性与回滚

1. `./scripts/backup.sh --all`
2. 拉取新代码 → `docker compose build` → `docker compose up -d`。`migrate` 先运行；web/worker 在迁移完成前只等待，不处理请求以外的任务。
3. 检查：`docker compose run --rm migrate check`（数据库与待执行迁移）。

* 迁移只向前、带 checksum 校验：已应用的迁移文件被修改会拒绝启动。
* **回滚限制**：没有自动 down 迁移。新版本引入迁移后，回滚到旧版本需要恢复升级前的备份（会丢失之后采集的数据，可再次采集）。不含迁移的版本可直接切回旧镜像。

## 7. 故障排查

| 现象 | 排查 |
| --- | --- |
| 首页为空 | 后台概览是否有存活 worker；来源是否启用；任务中心是否有 dead 任务；`docker compose logs worker` |
| 某来源一直 0 产出 | 来源详情页“零产出原因”与“原始页面样本”（纯文本查看）：`structure_changed` → 站点改版需更新解析；`access_restricted` → 验证页/403，已自动冷却，不要尝试绕过；`network_error` → 检查出口/代理 |
| 来源被冷却 | 来源页显示冷却截止时间；“解除冷却”可立即恢复（若原因未解除会再次冷却） |
| 联网搜索没有结果 | 「来源」页各 `search-*` 引擎的状态与最近错误；`linkradar search 关键词` 逐引擎诊断；联网搜索失败不影响本地检索 |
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
