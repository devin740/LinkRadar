# 桌面端接入与验收 · 2026-12-20

范围为 Wails v3、React、TypeScript 与 Go 的配套工程。本仓库只交付接口约定、[共享夹具](../testdata/desktop-contract.json)和服务侧测试。下表事件名是建议的本地桥接协议，尚未发布为 API。桌面工程需要在私有仓库接入和验收。

## 进程与界面

本机管理独立数据目录、数据库迁移、Web 和 Worker。复用服务端的权限、配置、队列、冷却和内容过滤。无需远端账号或 NAS。首次设置一组语言选项，英语在前，选择后预览，确认后同步界面与资源偏好。首次本地来源就绪后即可搜索。不得把查询或索引上传到平台。

侧栏保留所有分类，空类可折入更多。主区按搜索、异常或任务摘要、近期独立资源排列。宽屏右侧显示来源健康，窄屏移到主内容后面。趋势、服务商分布和 CPU 明细归状态页。没有 CPU 样本时显示「尚未采样」，单点趋势显示数值和时间。

|操作与事件|本机服务及界面约定|
|---|---|
|search.submit|传 q、scope、request_id 与语言、筛选。只显示联网 online 和本地 library。通过本机 Go 服务使用原会话调用 POST /api/search/online，重试同一意图沿用 ID。200 使用会话内地址，202 记录 task_id。精确链接留在本机。|
|search.update|沿用 GET /api/search/tasks/{id}，保留任务归属和 result_version，翻页固定 v。丢弃旧任务、过期与倒序事件，筛选不重发查询。partial 保留已返回的结果，不自动补历史。旧综合入口先核实是否 hybrid，明确标注本地补充和仅看本轮切换。|
|作品与排序|复用 Go 列表投影，传资源 ID、组内 ID、章节序号、平台与版本、可见链接数、检查状态与时间。现有 JSON API 仍是逐条记录，不在 React 端把单页结果自行合并。私有工程需绑定 Go 分组视图或复用 Web 页面。|
|来源异常|管理员本机源列表按 state 筛选，显示 lastSuccess、retryAt 和下一动作。限流等冷却，超时等重试，已停用单列，配置异常才提示修正。点击异常数字打开同一过滤条件，人工重试沿用配额。|
|collector.offline / pause / restart / resume|仅服务确认离线时显示本地回退。manual、disk 分开记录。任一为真即禁止自动恢复。窗口重开读取真实心跳、磁盘与队列，唤醒后按原租约回收与去重规则渐进补采。|
|window.close / app.quit|若有托盘驻留，关窗明确告知后台继续，真正退出停止服务并释放租约。断网和系统睡眠各有提示。睡眠时不承诺持续工作，不修改开机启动或休眠策略。|

## 验收

服务端运行 `go test -count=1 -run 'TestDesktopContractReplay|TestVisitorForms' ./internal/acceptance`，先按 [CORE_ACCEPTANCE](CORE_ACCEPTANCE.md) 准备隔离库与 Chrome。夹具 A 只有历史，B 本轮再次命中，旧镜像排除，C 新命中，Y 超时。联网 B、C，混合 A、B、C，本地按当前入库快照。章节按 1、2 展开。针对相同夹具还须在桌面端测试迟到版本、分组翻页、离线、暂停后重启和异常入口。Windows、macOS、Linux 安装包、托盘、退出、息屏、睡眠与唤醒均待实机验收。
