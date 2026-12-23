# 验收记录（ACCEPTANCE）

日期：2026-12-14。下表“证据”列区分三类：**[自动测试]** 可重复的离线测试（真实 PostgreSQL + 本地假上游/离线样本）；**[真实运行]** 在 Docker Compose 完整部署中对真实来源的有界运行；**[未验证]** 受环境限制未能证明的部分。离线样本不计为真实来源验证。

复现：
```bash
TEST_DATABASE_URL=postgres://user:pass@127.0.0.1:55432/postgres?sslmode=disable go test -count=1 -v ./...
```
结果：8 个包、46 个测试全部通过（`internal/acceptance` 为端到端场景）。

## 任务书验收场景

| 场景 | 结果 | 证据 |
| --- | --- | --- |
| 无人访问、未提交搜索，已启用来源仍被调度并入库 | 通过 | [自动测试] `TestUnattendedCollectionStagingAndRecovery`：仅调度器 tick 即生成 discover 任务并入库、分类。[真实运行] `docker compose up -d` 后无人访问，10 分钟内 worker 自动完成 datedlist/categorylist/inlineepisodes/articlesitemap 增量与回补（合计 3,800+ 资源，见 SOURCES.md）。 |
| 采集中断后重启：从持久状态恢复，未提交条目不被游标跳过 | 通过 | [自动测试] 同上：discover 后“崩溃”，暂存条目与游标在同一事务落库，新 runtime 处理暂存区后 2 条全部入库；失败详情页记为 failed，下次运行重抓。[自动测试] `TestQueueLifecycle`：租约过期回收、旧持有者的迟到完成不覆盖新持有者。[真实运行] 本地对 worker 执行 `kill -9`，3 个运行中任务在租约到期后被新进程接管（attempts 1→2，事件 `lease_reaped`）；随后发现并修复“游标租约 30 分钟不释放”问题——现在游标租约随持有任务失效立即可接管。 |
| 同批重复、并发写入：规范化链接不重复，不同来源记录保留 | 通过 | [自动测试] `TestConcurrentWritersNoDuplicates`（40 并发 → 1 链接/1 资源/16 出现记录），`TestIdempotentAndEquivalentForms`（`/s/1xxx` 与 `share/init?surl=xxx`、带跟踪参数的夸克链接归一），重复运行统计为 unchanged。[真实运行] categorylist 与 datedlist 共享的百度分享合并到同一资源且两条来源记录都在；不同来源的相同磁力 infohash 合并。 |
| 联网搜索的首批与后续结果 | 通过 | [自动测试] `TestOnlineSearchEnginesStreamIntoLibrary`（多个引擎并行，快引擎不被慢引擎阻塞，失败引擎只影响自身来源并记失败运行，结果入库后本地搜索可查到、提取码保存，同关键词复用任务，跨站请求 403）、`TestSearchStartsOnlineSearchAutomatically`。[真实运行] 「庆余年」9 个引擎并行，首批 1 秒，8 秒内全部返回。 |
| 导入接口部分成功 | 通过 | [自动测试] `TestImportAPIPartialSuccessAndIdempotency`：HTTP 200 + 逐项 created/rejected/failed 与 `retry_failed`；含失败的批次不缓存，重试真实执行；全部成功的批次按 Idempotency-Key 重放；同键不同请求体 409；无令牌 401。 |
| 一个来源超时或限流 | 通过 | [自动测试] `TestSourceFailureIsolation`：403 验证页来源 → `access_restricted` 零产出原因 + 冷却，另一来源正常入库，本地搜索可用。`TestBodyLimitAndRateLimit`：429 + Retry-After 封禁主机。[真实运行] inlineepisodes 直连超时 → network_error，3 次失败后进入冷却；其他来源不受影响。 |
| 全网爬虫：robots.txt、网站发现与分类、资源提取 | 通过 | [自动测试] `TestWholeWebCrawler`（种子 → 发现第二个网站、首页分类、详情页链接与提取码入库、链接关系、robots 禁止的页面不抓取）。[真实运行] 5 分钟内读取 657 页、发现约 3,500 个网站、101 个资源站。 |
| 无模型密钥 | 通过 | 所有测试与真实运行均在 `LLM_PROVIDER=none` 下进行；`TestMp4AloneIsNotVideo`、`TestZipAloneIsNotSoftware`、`TestRulesCombine`（歧义保持未分类）。真实运行 3,857 条中 3,616 条被规则归类，其余保留未分类。 |
| 人工修正后重新采集 | 通过 | [自动测试] `TestManualPriorityAndSuppression`：人工标题/分类/隐藏在上游更新后保持；`TestCodeConflictsKept`：人工提取码不被覆盖、冲突提取码全部保留。 |
| 本地搜索与在线补充 | 通过 | 见上；本地检索只查数据库（5 秒超时），中文二元组检索实测「凡人」命中「凡人修仙传」。 |
| 已隐藏资源再次被发现 | 通过 | [自动测试] 被删除/隐藏资源的链接写入 `suppressions`，新页面再发现时生成隐藏资源，不公开。 |
| 容器重建和数据库恢复 | 通过 | [真实运行] `scripts/backup.sh` → `docker compose down && up` → 计数一致（资源 3857 / 链接 5248 / 出现记录 5649 / 来源 7 / 游标 13）；`pg_restore` 到新库后计数一致。升级时 `linkradar migrate` 自动重建了 3,394 条缺失的检索向量。 |
| 恶意 URL 与抓取内容 | 通过 | [自动测试] `TestSSRFBlocked`（回环、元数据地址、file/gopher/javascript、带凭据 URL、IPv6 回环）、`TestRedirectToPrivateBlocked`、`TestProxyStillBlocksPrivateTargets`、`TestMaliciousContentRenderedSafely`（脚本/onerror/javascript: 页面 URL 均以文本渲染，CSP 生效）、`TestRejectsInvalidLinksPerItem`、`TestChallengeDetected`。 |

## 测试中发现并已修复的问题

1. 无简介的资源检索向量为 NULL（短剧条目不可搜索）→ 修复并在 `linkradar migrate` 中自动重建。
2. 通用人机验证识别把正常页面中的统计脚本误判为验证页 → 只把明确的验证页标记判为受限，弱标记仅在近乎空白的页面上计数。
3. 游标租约固定 30 分钟，崩溃后替补 worker 拿不到游标 → 改为绑定持有任务。
4. jsonb 与 Go 编码字节不同，导致每次重同步都被计为“更新” → 语义比较。
5. 同一详情页的多个链接被拆成多条结果 → 按来源页合并。
6. 站点推广链接可能把无关页面归为同一资源 → 运行内样板链接剔除 + 跨页阈值。

## 平台

| 平台 | 状态 |
| --- | --- |
| macOS arm64 + Docker Desktop 29.6.2（linux/arm64 容器） | 完整 compose 部署实际运行验证 |
| Ubuntu 26.04.1 LTS x86_64（原生 amd64，4 核 / 7.1 GB，Docker 29.10.1，Compose v5.8.1） | 完整 compose 部署在局域网测试服务器上构建并运行（无法访问 proxy.golang.org：使用 `GOPROXY=https://goproxy.cn,direct`）；全部测试在该机原生运行通过；datedlist / categorylist / articlesitemap 自动采集入库，联网搜索与链接检查返回真实结果。一个旧版来源在该网络直连超时（network_error → 冷却）。 |
| linux/amd64（Docker Desktop 仿真） | 早期在 macOS 上用 buildx 构建 amd64 镜像并在仿真下运行测试通过。 |

镜像 digest：postgres:16.16-bookworm `sha256:cd0e9518…`，golang:1.25.5-bookworm `sha256:d9132cce…`，debian:bookworm-slim `sha256:88200866…`（完整值见 compose.yaml / Dockerfile）。

## 长期运行

本次实际连续运行时间不足 1 小时，**未进行 24 小时稳定性测试，不声称通过**。持续观察工具：`linkradar observe`、`scripts/observe.sh`（见 OPERATIONS.md §8）。

## 尚未验证 / 需要额外条件

* 模型辅助分类：代码已实现并编译，未使用真实密钥调用（需要 `LLM_API_KEY`，属付费服务）。
* 链接检查内置支持百度、夸克、阿里、UC、天翼、123；迅雷、115、移动云盘等暂不支持检查（显示“不支持检查”）。
* 大规模容量与长时间运行指标。
