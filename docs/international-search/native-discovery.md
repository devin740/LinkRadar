# 自主检索与 DHT 验收记录

> 本文记录旧版测试与配置。当前默认来源见[采集设置](../SOURCES.md)。联网搜索与 DHT 默认关闭。

2026-12-17，基于 `750cd4c` 和已有工作区（迁移至 0033）。修改前备份并保留未提交工作。新增 [0034](../../migrations/0034_origin_search.sql)。开发验证后按用户要求部署到国内与东京测试实例。以下将本机模拟、公网站点和待测环境分列。

## 参考实现与取舍

- [bitmagnet 的 DHT 爬虫](https://github.com/bitmagnet-io/bitmagnet/tree/HEAD/internal/dhtcrawler) 将节点发现、采样、哈希筛选和查找对端拆开。参考其优先向采样节点请求对端、按工作量分配预算的做法。LinkRadar 复用已有原生 Worker、入库、审核及分类流程。可选的 bitmagnet 同步来源 `dht` 独立统计。
- [PanSou 搜索服务](https://github.com/fish2018/pansou/blob/221665fb2c9279f22af4684ea2d8c0c331eac1cc/service/search_service.go) 并发查询频道和插件，合并并去重。这里借鉴并发处理、按链接归并，保留 LinkRadar 自己的任务版本和来源证据。没有接入 PanSou 服务，也没有用历史查询缓存回答新任务。
- 国际项目中，[magnetico](https://github.com/boramalper/magnetico) 提供独立 DHT 索引的实例，[OpenDirectoryDownloader](https://github.com/KoalaBear84/OpenDirectoryDownloader) 处理公开目录，[YaCy](https://www.yacy.net/) 将网页抓取和检索放在自有节点。这三类能力分别对应本机元数据、公开资源链接提取和网页词项索引。运行时无需这些项目。

## 第一阶段 · 原生磁力元数据

原有实现每轮重新建立路由，旧默认一次只查 4 个哈希，代码上限 16。新实现保留 30 分钟内最多 96 个确认过的路由节点，遵守 [BEP 51](https://www.bittorrent.org/beps/bep_0051.html) 采样间隔，补充探索新节点。队列充足时直接查找，批量跳过已处理哈希。按事务和发件地址匹配最多 16 个在途请求，得到对端后随即并行获取 [BEP 9](https://www.bittorrent.org/beps/bep_0009.html) 元数据，失败项有限重试。校验原始哈希、大小、分块、私有标记和路径。仅取元数据，不收发文件内容。

新来源每 60 秒调度，50 秒预算，默认采样 24 个节点、查询 32 个哈希。路由提示跨轮复用，UDP 套接字按轮建立，仅支持 IPv4 主动采样。没有实现常驻入站监听、纯 v2 发现或全网关键词广播。网络对端可见实例出口地址。详见[开关、预算与统计字段](../DISCOVERY.md#原生-dht)。

## 第二阶段 · 自有网页索引和实时复查

1. 爬虫从合规公开 HTTPS 页的标题、主标题、关键词、说明和正文开头提取最多 384 个多语种词项，写入 `crawl_frontier.origin_terms` 并建 GIN 索引。保留原有种子、语种偏好、来源排除和审核设置。旧数据可通过已发布资源的网页发现记录定位曾成功抓取的页面，后续回访逐步补齐词项。
2. 用户明确提交普通关键词后，`search-origin` 在本机选址。每个查询变体最多 8 页、每站最多 2 页、最多 4 路并发，受任务预算、站点间隔、robots.txt 与冷却约束。排除带参数、身份信息、敏感路径、分享地址、被排除的站点和已知外部关键词服务。复查只访问选中的公开页面，不向 URL 追加用户原词或传递所选语种。站点仍能看到所访问的路径与出口 IP，可能由此推测兴趣。
3. 复用爬虫提取规则、查询计划、资源去重和 `search_evidence`。只有当前任务新取得的证据能生成在线结果。原站移除资源后，历史记录不能填空。索引尚空时，任务零请求并提示暂无可复查页面。只有 Worker 确认断网才自动回退。翻页、重排、轮询和刷新只读。
4. 新装和升级时，外部关键词授权 `netsearch.config.external_search` 默认关闭。保留原有来源勾选，管理员须先核对发送说明和全部已选来源，再决定是否授权。普通任务和后台关键词采集共用 `enabled_search_sources`。暂停全网爬虫或关闭原站复查会停止使用对应路径。按站点、RSS、站点地图、GitHub 或管理员配置的 bitmagnet 定时采集仍各自受自己的开关控制。
5. Web 可明确选择“本机收录库”或“本机 DHT 索引”。后者要求关联原生 `native-dht` 发现记录。两者走会话绑定的本机视图，无搜索词外发。精确分享和哈希均留在实例，JSON 只读接口与 MCP 保持只读。桌面客户端尚未落地，可接入[同一搜索契约](contract.md)。

## 第三阶段 · 验收

在隔离 PostgreSQL 17 上设置 `TEST_DATABASE_URL`，使用本地 Chrome 和 Playwright 运行浏览器场景。基线为开始修改前的工作区，全量测试有 18 个包通过。最终命令如下。

```sh
go vet ./...
LR_CORE_BROWSER=1 go test -count=1 -timeout 150s ./...
node --test internal/acceptance/testdata/poll.test.cjs
go test -race -count=1 -timeout 120s ./internal/{dht,sources,netsearch,crawler,worker,web,seed}
git diff --check
```

全量 18 个测试包通过，轮询 10 项通过，7 个包竞态检查通过，静态检查及差异空白检查通过。全量命令未开启公网探针。最后单独复跑 `go vet ./internal/dht` 和 `go test -race -count=1 ./internal/dht` 通过。引入外部授权后，原有模拟适配器测试需显式授权，已在测试环境补齐。空索引提示断言已改用接口实际返回的 `message`。

| 环节 | 实测结果 | 限制 |
| --- | --- | --- |
| DHT 协议与恢复 | 本机回环 1 个模拟采样节点，8 个 TCP 对端，10 个 UDP 请求，8 份元数据校验通过。另测批量已知过滤、乱序响应、恢复、超时和不安全数据拒绝 | 模拟节点可控，不代表公网吞吐 |
| 国内 Ubuntu 回环 | 首次 4/8，后续带诊断 4 轮和最终 8 轮均为 8/8。临时探针用后移除 | 首次不足 8 份的原因未复现，保留 TCP 超时、读写及无效元数据计数 |
| 公网 DHT | 国内 Ubuntu 两次、开发机两次，每次 14 个 UDP 请求、0 发送错误、0 收包、0 验证，上述环境公网测试失败 | 无法判定具体拦截位置。东京复测见下文。独立 bitmagnet 的数字不计入本项目 |
| 采集 | 仅提供 [Ubuntu 官方目录](https://releases.ubuntu.com/24.04/) 地址，2 次请求含站点规则，1 页产生 14 个链接。在线提交前 `resources` 仍为空 | 单一英文公开目录 |
| 在线检索 | 对上述实例提交 `ubuntu`，任务只有 `origin`。本轮重新请求 1 次，命中 14，新增 14，拒绝 0，最后一次来源耗时 1983 ms | 非延迟基准。另有固定样本覆盖英、中、日、韩、德、俄、西语、原站移除链接、空索引和停用来源 |
| 只读检索 | 本机库和原生 DHT 范围隔离、会话校验、浏览器不触发在线任务、断网恢复与翻页回归通过 | 不计入在线命中 |
| 分享识别 | 固定页面验证多平台分享、磁力、ed2k 和书名还原，完整分享和哈希本机处理 | 未逐个平台联网检查 |
| 有效性 | 页面上有分发链接仅证明本次观察到，元数据通过仅证明哈希匹配 | 未下载文件，未证明当前可下载或全网覆盖 |

### 单独复测和部署入口

以下网络测试均须显式启用。第一个使用隔离测试库，第二个直接与公网节点通信，无需数据库。

```sh
LR_TEST_ORIGIN=true go test -count=1 -run '^TestLivePublisherOrigin$' -v ./internal/acceptance
LR_TEST_PUBLIC_DHT=true go test -count=1 -run '^TestPublicDHT$' -v ./internal/dht
```

探针通过只说明收到了有效回复，还需检查 `Hashes → WithPeers → Connections → Verified`。再在隔离实例验证 `native-dht` 的去重入库和可见结果，单列 24 小时和 168 小时新增量、失败分布和语种。不要把网页磁力或 bitmagnet 导入算作原生新增。

下列为测试实例升级示例。先备份，确认数据库已启动，按需在 `.env` 中显式配置 `LR_NATIVE_DHT=true`。迁移程序、Web 和 Worker 使用同一份源码构建的镜像。

```sh
docker compose build migrate
docker compose run --rm --no-deps migrate
docker compose up -d --no-deps web worker
```

旧实例的 `native-dht` 不会自动改预算。检查后台该来源的 `page_budget`、`item_budget`、请求间隔及超时。若仍使用旧值，可按 24、32、125 毫秒、50 秒开始对照测试。保持外部关键词授权关闭即可验证独立路径。新库需要先让爬虫抓到相关公开页面。


## 2026-12-17 · 部署复测

两台测试实例已备份并升级至 0034，使用同一份 Linux amd64 程序。首页和 §/readyz§ 通过，首页包含本机 DHT 入口。东京 HTTPS 使用现有自签证书，测试跳过证书校验。两端仅启用原站复查作为关键词来源。保留管理员保存的每轮哈希预算，国内为 4，东京为 16。

东京独立公网探针以 32 个查询预算运行 12.71 秒，51 次 UDP 请求收到 43 个有效回复，采样 40 个哈希，查询 32 个，其中 9 个找到对端，14 次 TCP 连接，验证通过 2 份元数据，另有 10 次 TCP 超时和 1 次无效元数据。探针不写数据库。实际 Worker 入库量和持续吞吐仍需分时观察。
