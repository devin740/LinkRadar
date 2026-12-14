# LinkRadar（资源库）

自部署的网盘与磁力资源库：从可配置的公开来源**持续自动**发现资源 → 抓取详情 → 提取网盘/磁力链接与提取码 → 规范化去重 → 规则分类 → 入库 → 网页浏览与搜索。自动采集由后台 worker 独立调度，不依赖有人访问网页或提交搜索。产品名称、Logo、站点标题可在后台修改。

* 链接按“平台 + 分享 ID”去重；磁力 BTIH 十六进制/Base32 归一，BTMH（v2）如实保留不当作 v1。
* 搜索默认联网：每次关键词搜索先显示本地结果，同时自动在全部启用的网盘搜索引擎上并行搜索（内置 9 个，每个对应一个外部网盘搜索网站，可单独启停），哪个引擎先返回就先入库并实时出现在列表中；同一关键词 30 分钟内复用结果，不重复请求上游。
* 全网爬虫：不依赖特定网站。从种子网址（网址导航站、资源博客等）出发沿链接发现新网站，遵守 robots.txt 和每个网站的访问间隔；任何页面上的网盘/磁力链接都会进入资源库，发现过资源链接的网站会被抓得更深、更频繁。
* 网址导航（`/sites`，与资源页面分开）：爬虫到达的每个网站读取首页标题与简介，按规则自动分到 20 多个类别（资源下载、影视、动漫、技术开发、AI 工具、设计素材、新闻、购物、政府机构等），记录网站之间的引用关系。
* 链接识别：百度、夸克、阿里、UC、迅雷、天翼、移动、联通、115、123、PikPak、光鸭、蓝奏、腾讯微云、坚果云、城通、文叔叔、奶牛快传、小飞机、飞猫、OneDrive、Google Drive、MEGA、Dropbox，以及磁力链接和 ed2k。
* 成人内容：归入「成人」分类，后台一个开关决定前台显示或隐藏（资源与网址库都适用），随时可切换，数据不删除。
* 关键词采集：后台按“用户热门搜索 + 新采集到的片名 + 内置主题词”在全部搜索引擎上轮询搜索并入库。
* 链接有效性检查（内置）：百度、夸克、阿里、UC、天翼、123；其他平台显示“不支持检查”，从不因检查删除链接。
* 两级分类：影视（电影/电视剧/动漫/综艺/纪录片/短剧）、软件（Windows/Mac/安卓/iOS）、游戏（PC/主机/手机）、课程（考试/编程/外语）、书籍（小说/有声书/漫画）、音乐（无损）等；只有子类明显领先时才归入子类，否则保留在大类。标题里看不出类型的联网结果（如只有片名），参考资源库中从站点采集到的同名作品的分类。
* 管理后台：仪表盘（运行状态、48 小时趋势、来源健康、分布图、Worker、事件）、来源（含界面内新增 RSS/sitemap 来源）、任务中心、事件日志、资源编辑/隐藏/合并/拆分/批量分类、分类规则、集成状态。
* 系统设置（无需重启，10 秒内生效）：一键暂停全部采集、自动发布、成人内容隐藏、在线搜索开关与限流、链接检查周期、数据保留天数、站点名称/公告/页脚/默认主题/每页条数。
* 前台：实时状态条、公开“运行状态”页（可关闭）、热门搜索、浅色/深色主题、RSS 订阅（`/feed.xml`，可按分类）、`/sitemap.xml`。

文档：[架构](docs/ARCHITECTURE.md) · [复用审计](docs/REUSE_AUDIT.md) · [来源](docs/SOURCES.md) · [运维](docs/OPERATIONS.md) · [验收](docs/ACCEPTANCE.md) · [第三方声明](NOTICE.md)

## 快速开始

```bash
./scripts/init.sh              # 生成 .env 与随机密钥，打印一次管理员口令
docker compose up -d --build   # postgres + migrate + web + worker
docker compose ps
```

打开 `http://<服务器>:8080/`，后台 `http://<服务器>:8080/admin`。

* 只暴露 8080（web）；数据库仅在内部网络。
* 服务器无法直连来源站点时，在 `.env` 设置 `LR_FETCH_PROXY`。
* 项目路径含中文等非 ASCII 字符时，Docker BuildKit 可能构建失败，请放在 ASCII 路径下构建（见 OPERATIONS.md）。

## 判断自动采集是否在运行

* 后台“概览”：Worker 心跳“存活”、24 小时运行/新增统计。
* 后台“来源”：每个来源的最近成功、最近产出（含零产出原因）、下次运行时间。
* 命令行：`docker compose exec worker linkradar observe --hours 6`。

## 命令

`linkradar web | worker | migrate | admin create|reset | check | observe | demo-load | version`（同一镜像，见 `cmd/linkradar/main.go`）。

## 开发

```bash
go test ./...                                         # 单元测试
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/postgres?sslmode=disable go test ./...
                                                      # 含 PostgreSQL 集成与端到端验收测试（会创建/删除临时库）
```

本地运行：`DATABASE_URL=... linkradar migrate && linkradar web & linkradar worker`。

## 可选：模型辅助分类

默认关闭；规则分类与未分类流程不依赖任何付费服务。启用时只处理规则判为“未分类”的条目，有每日预算、缓存、超时和失败回退，输出经 JSON schema 约束与二次校验，抓取内容作为不可信数据传入，模型没有任何工具。

```
LLM_PROVIDER=anthropic
LLM_API_KEY=...            # 只保存在服务端环境变量
LLM_MODEL=claude-opus-5-5  # 默认值；分类量大时可自行改为更便宜的型号
LLM_DAILY_BUDGET=200
```

## 离线演示

`LR_DEMO_MODE=true` 时可执行 `docker compose run --rm migrate demo-load` 导入 `testdata/fixtures` 中的样本，所有条目带“测试数据”标记，页面顶部显示演示横幅。生产环境默认不会注入任何假数据。

## 许可

第三方组件及其许可见 [NOTICE.md](NOTICE.md) 与 `third_party/`。本项目自身的许可证由项目所有者决定（仓库暂未附带项目 LICENSE）。
