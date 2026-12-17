# Web、桌面与 NAS 接入

桌面代码未在本仓落地。复用 [服务端处理器](../../internal/web/search.go)、[共享查询计划](../../internal/netsearch/plan.go) 和 [任务执行器](../../internal/worker/search.go)。桌面客户端使用实例会话和下述接口，不再实现一次来源调度、词扩展、排序或断网判断。NAS 连接失败只表示客户端不能访问服务。

## 提交与重放

普通关键词在用户明确提交时调用 `POST /api/search/online`。同一实例同一会话保留 cookie，遵循现有跨站请求限制。使用 JSON 或表单。新提交使用新的唯一标识，传输重试沿用原标识和原参数。

```json
{"q":"ripgrep windows x86_64","request_id":"example-001","language":"en","category":"software","platform":"direct"}
```

- `language` 省略或 `auto` 为自动，也可选 zh、en、ja、ko、de、es、it、fr、pt、ru、th。Web 搜索表单自动从本次输入推断语言，不发送旧的内容偏好。分类页默认显示全部语言，单独展开更多筛选后可以限定资源语言。应用应保持影响外发的条件不变，修改后等待再次提交。
- `category` 可选语义路由提示，`platform` 为链接平台标识。操作系统、架构、版本写在原词内。结果内的 `cat`、`provider`、`sort` 只影响所选版本的展示。语言影响优先级，仍可检索各语种。
- `202` 返回 `task_id`、`status`、`request_id`。同一意图重放使用同一任务。标识冲突为 409，错误输入 400，限流或冷却 429，禁用或不可用 503。不得因上述状态读取历史结果。任务记录执行计划版本、正向原词、别名、硬条件和提交时可用来源 ID。执行时再次应用禁用与冷却。此版本没有把外部服务凭据或全部环境配置固化到任务中。
- 精确链接、哈希或 Worker 已确认离线可返回 `200` 及 `scope` 和实例相对 `url`。仅对当前用户打开该本地视图，不解析或记录密封参数，不将其传给搜索方。精确查询无需在线来源。

## 读取与恢复

`GET /api/search/tasks/{task_id}` 仅查询所有者当前任务。检查 `scope`、`status`、`reason_code`。在 `online` 下可展示本轮已到达的链接，部分成功保留有效部分，全部为空保持空白。`result_version` 是本次可见边界，`latest_version` 是最新进度。使用 `?fixed=1&v=N&page=2` 读取相同快照，展示排序、换页、刷新、轮询不提交任务。`visible_total` 为筛选后的资源数，`found` 和 `new_links` 不能取代它。

`results[]` 含 id、title、category、providers、check、first_seen、source_host、cross_language、page_language、title_language。详情使用 `/r/{id}?task={task_id}&v=N`，防止旧镜像混入。`references[]` 独立显示 title、page、rights 和 variant，只有参考记录时不能宣称发现可下载文件。未知语言或未知状态不转成肯定判断。

从迁移 0039 起，首屏可用同一所有者会话请求 `GET /api/search/tasks/{task_id}?index=1`，单独呈现持久索引预览。`indexed.resources` 和 `indexed.references` 分别含 `title`、`label`、`page`，最多各 24 条。参考资料可按 `indexed.more_references` 和 `ref_page` 独立翻页。预览与联网任务可能重叠，`visible_total` 始终只表示任务内的可见结果。局部刷新不请求预览，保留首屏已显示内容。详见[元数据索引](metadata-index.md)。

普通在线任务只有收到 `offline` 才自动回退到实例本地索引。恢复前核对当前窗口、查询、用户和偏好是否仍匹配，只为最后仍在前台的查询重新提交一次。切换内容语言、后台旧标签页、用户已改词、NAS 断连和精确匹配不触发自动提交。参考 [Web 轮询实现](../../web/static/app.js) 及 [浏览器回归](../../internal/acceptance/testdata/rounds.cjs)。既有只读 JSON 资源接口与 MCP 继续使用本地库。


## 主动查本机

Web 提交 `POST /search` 表单时，用户可以明确选 `scope=library` 或 `scope=dht`。后者只取带 `native-dht` 发现记录的有效关联。两者沿用当前会话的本机视图，均不创建在线任务或触发网络恢复重搜。不要把这些选项作为在线搜索失败的默认值。普通任务的 `origin` 来源只用本机索引定位页面，以当次请求获得的证据生成结果。见[原生发现与实测记录](native-discovery.md)。
