# 安装、试运行和回滚

> 本文记录旧版测试与配置。当前默认来源见[采集设置](../SOURCES.md)。联网搜索与 DHT 默认关闭。

以下命令在含本次改动的工作区根目录执行。新程序已在两台测试机启动。使用 `docker compose exec -T worker /usr/local/bin/linkradar` 可以运行同版 CLI。命令不输出已有秘密，备份与 .env 应放在受限目录。

## 新实例

```sh
bash scripts/init.sh
docker compose up -d --build
docker compose ps
curl -fsS http://127.0.0.1:7373/readyz
docker compose exec web linkradar setup-admin
```

首次安装在终端按提示创建管理员，然后打开网站的 `/admin` 登录。保留初始化生成的数据库密钥。CPU 由 scripts/cpu-budget.sh 按机器计算，浏览器独立容器也计入。既有实例升级不会自动打开新可选源。LR_NATIVE_DHT 与 LR_BITMAGNET_URL 各自控制独立能力，公开 DHT 会暴露出口 IP。不要将外部检索密钥放入 URL、清单、测试日志或仓库。

## 旧实例

先确认实际工作目录、Compose 项目名、数据库卷和镜像。用原 Compose 配置备份。保留原源代码副本和原镜像，在维护期执行。以下示例适用于仓库默认 PostgreSQL 用户与库名，备份目录位于源码树外。

```sh
set -eu
umask 077
backup="$(mktemp -d "$HOME/linkradar-upgrade.XXXXXXXX")"
cp .env compose.yaml "$backup/"
docker inspect --format '{{.Image}}' "$(docker compose ps -q web)" > "$backup/image-id"
docker image tag "$(cat "$backup/image-id")" "linkradar:rollback-$(basename "$backup")"
docker compose exec -T postgres pg_dump -U linkradar -Fc linkradar > "$backup/database.dump"
docker compose exec -T postgres pg_restore -l < "$backup/database.dump" > "$backup/contents"
docker compose exec -T postgres pg_restore -f /dev/null < "$backup/database.dump"
docker compose build web
docker compose stop worker
docker compose run --rm --no-deps -T migrate
docker compose up -d --no-deps --wait --wait-timeout 150 web worker
curl -fsS http://127.0.0.1:7373/readyz
```

0040 建立登记历史和综合搜索标志。0041 在 resources 上建表达式索引，常规建索引期间会影响写入，大库应预留维护时间和额外磁盘。0042 建立导入分片记录。原有 DOI、标题或文件名词项不自动全库重写。两台测试机使用的是基于先前镜像复制同一 Linux 二进制和 fixtures 的本地测试镜像，未上传仓库或镜像服务。

## 来源与使用

```sh
catalog="$HOME/Downloads/LinkRadar-Sources.json"
docker compose exec -T worker /usr/local/bin/linkradar registry dry-run < "$catalog"
docker compose exec -T worker /usr/local/bin/linkradar registry apply < "$catalog"
docker compose exec -T worker /usr/local/bin/linkradar registry apply < "$catalog"
```

在 `/admin/registry` 看映射与失败原因，在采集来源设置中按站点核实许可、地区、署名、缓存与公开展示范围，选择需要的来源。CLI 的 `registry lock guten` 暂停该记录后续覆盖，`registry unlock guten` 解除。`registry withdraw 批次号` 只撤回登记版本，资源及开关仍保留。停用实际来源应在采集设置单独操作。仅支持运行程序中预定义的适配器，更新清单不改变可执行入口。授权条件无法满足时保持关闭。不要把未授权的查询接口当成常驻批量源。

首页和搜索页可选“综合搜索”，后台设置 `hybrid_default` 可切换默认。关闭该选项恢复原始默认。外部关键词授权、在线功能、本机 DHT 为独立开关。综合任务页面可选“仅本轮”，同一个任务的 API 读取可加 `?scope=online`。本库、本机 DHT 和精确标识不会提交关键词给外部引擎。保留旧在线页面的独立索引预览，严格当轮统计以结果集和 search_evidence 为准。新开关不交叉授权。停用来源后仍需复核其既有共享资源和历史证据的可见性。

先在后台启用可信目录，再将经过外部真实性和许可检查的明文分片送入容器标准输入。可用只读目录挂载或从宿主机重定向，无需给容器写入挂载权限。示例为 Open Library 单个 works TSV 分片。校验值应来自已核验的源文件分片清单。

```sh
part=/path/to/verified/works-part.tsv
digest="$(shasum -a 256 "$part" | cut -d' ' -f1)"
docker compose exec -T worker /usr/local/bin/linkradar import-metadata meta-openlib "$digest" < "$part"
```

单片最多 10,000 条、单行 1 MiB、总计 48 MiB，10 分钟超时。每片单独提交，重播同一摘要跳过。中断后从未提交分片重试。分片不会据缺失项删除全库数据。传输校验和无法替代来源签名，压缩包应先在独立受限环境核验和拆分。大型快照、跨分片原子版本切换和全局日流量池仍待完善。

## 监控与重现

SQL 均只读。持续观察时可定时执行下列命令并把结果留在本机。结构化计数仅从升级时开始，统计为空时保留空值。dht-yield.sql 的 before/after 以 0042 为界，涵盖试验版本。单轮明细可从 crawl_runs.stats 的 dht 对象查看。按暂存记录算入库率时注意清理周期。

```sh
docker compose exec -T postgres psql -X -U linkradar -v ON_ERROR_STOP=1 < scripts/discovery-report.sql
docker compose exec -T postgres psql -X -U linkradar -v ON_ERROR_STOP=1 < scripts/dht-yield.sql
docker compose exec -T postgres psql -X -U linkradar -v ON_ERROR_STOP=1 -v cut=2026-12-17T13:52:13Z -v seconds=600 < scripts/discovery-compare.sql
docker compose exec -T postgres psql -XqAt -U linkradar -v ON_ERROR_STOP=1 < scripts/discovery-sources.sql > jp.cover
```

比较脚本的 cut 为最终版启动 UTC，国内用 13:52:15Z。更换实例时替换时间。用 `-v seconds=1800` 比较升级前和最终版各 30 分钟，时间尚未到则没有数据。仅当第一版窗口能完整落在两次升级之间才会显示 pilot。统计入库数时只计结束时间也在窗口内的任务，首次可搜资源仍需结合数据库可见性复核。保留两地 cn.cover 和 jp.cover、before.txt、after.txt、tests.tsv 在同一目录后运行 `python3 scripts/discovery-results.py "$catalog" docs/global-discovery` 生成清单和配对排名。明细导出只包含公开站点 ID、指标和错误类别。

仅在隔离 PostgreSQL 设置 TEST_DATABASE_URL，角色应可创建测试库或测试 schema。不得指向日常实例。Playwright 应能解析 playwright 包并启动本机 Chrome。核验时 Go 1.25、PostgreSQL 17.11、Node 24.14，Docker 测试机 PostgreSQL 16.16。

```sh
go vet ./...
go test -count=1 ./...
node --test internal/acceptance/testdata/poll.test.cjs
go test -race -count=1 ./internal/dht ./internal/sources ./internal/netsearch ./internal/crawler ./internal/worker ./internal/web ./internal/seed
LR_CORE_BROWSER=1 go test -count=1 -timeout 180s ./internal/acceptance
git diff --check
LR_SCALE_ROWS=100000 go test -v -count=1 -timeout 10m -run 'TestSearchPairs|TestGlobalScale|TestGradedRetrieval' ./internal/web
LR_SCALE_ROWS=1000000 go test -v -count=1 -timeout 10m -run '^TestGlobalScale$' ./internal/web
LR_SCALE=1 go test -count=1 -run '^TestScale$' ./internal/web
LR_LATENCY=1 go test -v -count=1 -timeout 12m -run '^TestRoundLatency$' ./internal/acceptance
go test -count=1 -run 'TestRegistryLifecycle|TestPartitionReplay|TestHybridEvidence|TestCatalogFrontier|TestNativeWorkerDiscovery' ./internal/web ./internal/acceptance ./internal/dht
```

配对集默认 testdata/global-cases.jsonl，可用 LR_CASES 指定输入。基线使用开工前快照加同一评测文件。下列项单独启用，公网 HTTPS 会暴露服务器出口地址，DHT 会向公网对端发送常规协议请求。动态页面测试连接一次性 Chrome 的回环调试端口。

```sh
LR_TEST_BROWSER=http://127.0.0.1:9222 go test -count=1 -run TestRemoteLazyPage ./internal/render
LR_TEST_ORIGIN=true go test -count=1 -v -run TestLivePublisherOrigin ./internal/acceptance
LR_TEST_PUBLISHERS="academic mods openlib" go test -v -count=1 -timeout 5m -run TestPublisherIngestion ./internal/acceptance
LR_TEST_PUBLIC_DHT=true go test -v -count=1 -run TestPublicDHT ./internal/dht
```

公开来源验收进程有任意命中即可退出成功，逐源状态必须检查 SOURCE 行。公网 DHT 短探针不会写库。首次延迟测试设置的 4 分钟总超时过短，前两场各 100 次完成，慢源场单独用 8 分钟上限完成。Chrome 动态渲染用 Playwright 启动隔离 Chrome 后通过，出现 CDP Loopback 枚举解析警告。[检查摘要](checks.txt)含分场数据。

## 关闭与回滚

优先关闭综合默认、停用新增来源或暂停采集，保留数据。两台测试机各自的 `~/lr-yield-20261217-225013` 有第一版程序、配置和镜像名。`~/lr-metadata-20261217-221705` 是整次升级之前的程序、配置、0040 之前的数据库转储及 pg_restore 可读性校验。第二个部署目录内的转储复用最初备份。程序回退对两次部署均不自动回退数据库。

在目标测试机进入原 Compose 目录，本地为 `~/linkradar`，东京为 `/opt/linkradar-test`。以下示例回到第一版，同为 0042。启动前先确认待回退配置未发生新的人工修改。

```sh
b="$HOME/lr-yield-20261217-225013"
test -s "$b/old.tar.gz" && test -s "$b/old.env" && test -s "$b/old.image" || exit 1
docker compose stop worker web
tar -xzf "$b/old.tar.gz"
cp "$b/old.env" .env
docker compose up -d --no-deps --wait web worker
curl -fsS http://127.0.0.1:7373/readyz
```

如需恢复升级前数据库，先为当前库另做完整备份，将旧转储还原至**单独的空库**并用隔离 Compose 验证，处理备份后新增数据再切换。禁止对使用中数据库直接执行清空或删除卷操作。以下仅示范隔离恢复，不切换服务。先检查磁盘余量。

```sh
b="$HOME/lr-metadata-20261217-221705"
docker compose exec -T postgres createdb -U linkradar lr_restore_check
docker compose exec -T postgres pg_restore -U linkradar --exit-on-error --no-owner -d lr_restore_check < "$b/db.dump"
docker compose exec -T postgres psql -U linkradar -d lr_restore_check -c 'SELECT max(version) FROM schema_migrations'
```
