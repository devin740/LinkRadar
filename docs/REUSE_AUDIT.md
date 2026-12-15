# 复用审计（REUSE_AUDIT）

核查日期：2026-12-15。授权部分是对公开文本的事实记录，不构成法律意见。

## 结论

LinkRadar 的采集、聚合搜索、链接识别与分类代码由本项目实现。默认部署包括 web、worker、PostgreSQL 和浏览器渲染服务。配置 `LR_BITMAGNET_URL` 后，worker 通过 GraphQL 读取独立运行的 bitmagnet，LinkRadar 镜像中没有打包它的实现。参考项目、代码位置与验证范围见 [主动采集与分类](DISCOVERY.md)。

网盘聚合搜索的每个“搜索引擎”（`internal/netsearch`）对应一个公开网站：使用该网站网页本身发出的搜索请求，并读取结果列表或结果详情页。请求地址、表单字段、页面选择器等属于这些网站的公开接口事实；解析与入库代码为本项目编写。链接有效性检查（`internal/linkcheck`）同样只调用各网盘分享页本身使用的公开查询接口。

不做的事：不破解验证码，不绕过 Cloudflare 等人机验证，不伪造浏览器指纹规避检测，不使用需要登录才能访问的接口。遇到这些情况，相应网站或引擎会记为“访问受限”。

## Go 依赖（go.mod / go.sum 锁定）

| 依赖 | 许可证 | 用途 |
| --- | --- | --- |
| jackc/pgx v5 | MIT | PostgreSQL 驱动 |
| PuerkitoBio/goquery | BSD-3-Clause | HTML 解析 |
| golang.org/x/net、x/text、x/crypto | BSD-3-Clause | 字符集解码、公共后缀表（网站按主域名归并）、全半角/NFKC 归一、bcrypt |
| google/uuid | BSD-3-Clause | 任务 ID |
| anthropics/anthropic-sdk-go | MIT | 可选的模型辅助分类（默认关闭） |

## 镜像

`golang`（构建）、`debian:bookworm-slim`（运行）、`postgres:16.16-bookworm`。实际使用的 digest 见 `compose.yaml` 与 `Dockerfile`。

## 评估后未采用

| 项目 | 核查结果 | 不采用原因 |
| --- | --- | --- |
| xiageba2（liumingye/xiageba2） | README 写 “License: MIT”，但仓库根目录没有 LICENSE 文件；数据模型按完整 URL 记录、无平台+分享 ID 唯一约束。 | 许可证文本不明确，不复制、不分发其代码；数据模型与本项目“规范化身份 + 多来源记录”需求差异大。 |
| Asynq（hibiken/asynq） | MIT，Redis 队列。 | 任务与业务状态放在同一 PostgreSQL 事务中（`FOR UPDATE SKIP LOCKED` + 租约），避免双写，少部署 Redis。 |
| Colly（gocolly/colly） | Apache-2.0。 | 需要逐次拨号 SSRF 校验、跨进程按主机限速、响应体上限与错误分类，直接用 `net/http` + goquery 更容易保证。 |
| Scrapling（D4Vinci/Scrapling） | BSD-3-Clause，Python。 | 参考了其“自适应解析 + 并发爬取 + 动态页面渲染”的思路，在 Go 中自行实现通用爬虫；其用于规避反爬检测的隐身抓取（指纹伪装、绕过 Cloudflare 验证）不采用。 |
| Jackett / Prowlarr | GPL-2.0 / GPL-3.0。 | 未部署。RSS 适配器可对接其 Torznab RSS 输出（需自行部署并评估 GPL 义务）。 |
