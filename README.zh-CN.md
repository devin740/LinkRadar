<div align="center">

<a href="https://linkradar.net"><img src="docs/images/banner.webp" alt="LinkRadar" width="100%"></a>

<h3>自托管的全网资源爬虫与搜索引擎</h3>

<p>7×24小时搜寻全网资源，自动收集网盘分享、磁力链接、ed2k、直链下载、开源项目与网站；<br>统一去重、分类、校验有效性。综合搜索可同时查看本轮命中与已收录的资源，也可只看本轮。</p>

[English](README.md) · **简体中文** · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Deutsch](README.de.md) · [Français](README.fr.md) · [Español](README.es.md) · [Русский](README.ru.md) · [Português](README.pt-BR.md)

<a href="https://github.com/devin740/LinkRadar/stargazers"><img src="https://img.shields.io/github/stars/devin740/LinkRadar?style=flat-square&logo=github&label=stars&color=ce2236" alt="stars"></a>
<a href="https://github.com/devin740/LinkRadar/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/devin740/LinkRadar/ci.yml?branch=main&style=flat-square&label=CI" alt="CI"></a>
<img src="https://img.shields.io/badge/version-v1.1.0-ce2236?style=flat-square" alt="version">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-242427?style=flat-square" alt="license"></a>
<img src="https://img.shields.io/badge/Go-1.25-242427?style=flat-square&logo=go&logoColor=white" alt="Go">
<img src="https://img.shields.io/badge/PostgreSQL-16-242427?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
<a href="https://github.com/devin740/LinkRadar/pkgs/container/linkradar"><img src="https://img.shields.io/badge/docker-amd64%20%7C%20arm64-242427?style=flat-square&logo=docker&logoColor=white" alt="Docker"></a>
<img src="https://img.shields.io/badge/MCP-ready-242427?style=flat-square" alt="MCP">

[**官网**](https://linkradar.net) · [**快速开始**](#-快速开始) · [**一图看懂**](#-一图看懂) · [**功能**](#-功能亮点) · [**AI 与 API**](#-ai-接入mcp-与-api) · [**文档**](docs/ARCHITECTURE.md)

<p><strong>强大的网络爬虫 + 资源搜索引擎 + 自动分析整理</strong></p>

<img src="docs/images/home.png" alt="LinkRadar 首页" width="100%">

</div>

[下载桌面端](https://linkradar.net/app/) · [桌面使用指南](docs/desktop/README.md) · [Docker 版功能对照](docs/desktop/DOCKER_PARITY.md)

> [!TIP]
> 只需一条命令，用爬虫建立起你的资源库。
> ```bash
> curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
> ```

## ⚡ 一图看懂

**从一条链接，到一座资源库。** 你还没搜，爬虫已经在找。把一个公开的课程目录设为起点，LinkRadar 就会沿着链接逐页查找课程视频、讲义和示例代码。多个章节引用同一个网盘链接，资源库里只留一条记录。后续回访时，爬虫还会继续收集新增的资料。

<table>
  <tr>
    <th width="33%">🕷️ 爬取</th>
    <th width="33%">🧠 整理</th>
    <th width="33%">🔍 搜索</th>
  </tr>
  <tr valign="top">
    <td>从 870 个固定入口和 36,700 个轮换域名出发，全天候爬取公开网页，自动发现新网站，读取 sitemap 与订阅源，渲染 JavaScript 页面，并持续采集 GitHub。</td>
    <td>识别 35+ 网盘、磁力、ed2k 与直链，按分享 ID 精准去重，自动分入 40+ 分类（代码 214 类），并定期校验链接是否仍然有效。</td>
    <td>本地索引查询可在毫秒级响应。联网搜索分批显示结果，耗时取决于网络和来源。确认断网后自动切换到本地索引。支持 12 种界面语言、MCP 和 JSON API。</td>
  </tr>
</table>

<div align="center">

**37,715** 个种子网址 · **35+** 种链接来源 · **40+** 个分类 · **214** 个代码分类 · **12** 种语言 · **1** 条命令安装

</div>

**[搜索覆盖范围](docs/international-search/sources.md)** · 支持 12 种界面语言。中文、英文、日文已做本地回放。可在「后台 → 采集设置」启用可选在线来源。后台采集与分享识别另行统计，能识别链接不代表已验证可用。

## ✨ 功能亮点

### 🕷️ 永不休眠的网络爬虫

- **不依赖任何特定网站**：每小时轮换一批[国际目录](docs/DISCOVERY.md)，沿公开外链发现新网站。识别多语种下载入口、网盘分享、磁力、ed2k 和文件直链。实际覆盖取决于网络、站点规则和抓取预算。
- **专业级抓取策略**：遵守 robots.txt，按各网站响应速度自动调节节奏（AutoThrottle），ETag / Last-Modified 跳过未变化页面，避开陷阱链接，读取 sitemap 与 RSS/Atom，追踪详情页、新帖子和连续分页。
- **越跑越聪明**：发现过资源的网站会被抓得更深、更勤，其订阅源自动加入采集；无头 Chrome 渲染只靠 JavaScript 显示内容的页面。
- **收集所有类型的链接**：35+ 网盘（百度、夸克、阿里、115、123、PikPak、OneDrive、Google Drive、MEGA、Dropbox 等）、磁力（BTIH v1、BTMH v2、混合）、ed2k，以及直链下载（压缩包、安装包、镜像、APK、电子书、音视频、`thunder://`）。
- **同步采集开源世界**：持续收集 GitHub 公开仓库，按星标与日期区间分片突破 1000 条搜索上限，每天记录星标变化。
- **工作过程全透明**：实时控制台显示此刻正在抓取的页面、每分钟页数、每小时新增、各来源健康度，以及 CPU、内存、磁盘、网络与数据库占用。

[主动采集与分类实测](docs/DISCOVERY.md) 记录了 XCili、动漫花园、蜜柑、Academic Torrents 等来源的抓取结果。可选的原生 DHT 采集默认关闭。需要时在 `.env` 设置 `LR_NATIVE_DHT=true`，保持数据库运行，依次执行 `docker compose run --rm --no-deps migrate` 和 `docker compose up -d --no-deps worker`。公网节点和对端可见出口 IP。采集器只请求种子元数据，核对哈希后索引文件名与大小，不下载或上传资源分块。另可通过 `LR_BITMAGNET_URL` 同步自建 bitmagnet。

### 🔍 永远新鲜的搜索引擎

- **实时搜索**。每次提交关键词都发起新一轮在线检索，只显示本轮命中的公开资源和链接。刷新、排序、翻页不重搜。`"Open Data" -预告` 会发送允许的正向关键词，在本轮结果内按标题筛选。分享链接、磁力标识和哈希仅作本地定位。来源失败或返回空不会自动切到历史库。
- **私人提醒**。管理员可在 `/admin/saved` 保存条件。新公开匹配在站内提醒，手动重搜才会向在线来源发送该条件。
- 能访问此服务的人默认可浏览与搜索。需要限制访问时可启用私有模式。
- **搜索范围**可选联网搜索或本地搜索。联网搜索默认只显示本轮获准来源返回的链接。显式混合模式和旧混合链接会标明本地补充数量。可在「系统设置 → 保存的搜索」管理提醒。
- **爬虫性能**在「系统设置 → 采集与发布」中选择低、中、高，对应采集进程可用 CPU 的 20%、50%、80% 目标。默认中档。爬虫调节并发与任务间隔，繁忙时退让。容器配额、站点限流、robots 规则和磁盘保护仍然生效。发现的下载站或累计至少 10 条资源链接的正常站点按批次加入种子队列。
- **软件 → 开源软件**（`/apps`）支持按系统、用途和可替代的商业软件查找客户端。选中平台即可从 GitHub Releases 直接下载，详情页列出可用架构、大小和上游提供的校验值。
- **干净的结果**：按「平台 + 分享 ID」识别链接，磁力十六进制/Base32 统一归一，同版章节在证据充分时可分组展开，过滤副本后缀、广告与导航垃圾。
- **自动分类**结合标题、文件后缀、大小占比和来源线索，区分影视、课程、音乐、软件及数据集等资源。证据不足时保留为未分类。系统设置中的「显示成人内容」控制影视和网址中的成人分类。
- **开源项目**支持按领域、平台、语言和话题组合筛选，也可粘贴 GitHub 仓库网址。详情页展示分类依据、近期星标变化、许可证与同类项目。
- **开源项目**可按星标、最新收录、最近更新、创建时间、近 7 天涨星、Fork 和新秀排序。切换时保留搜索词和筛选条件。项目头像和站点图标由本机缓存，列表支持选择每页条数。
- **网址目录**：爬虫到达的每个网站都会被读取简介并分入 20+ 类。
- **值得信赖的链接**：主流网盘有效性检查，直链单字节范围请求校验；从不因检查失败删除链接。

### 🧩 可以稳定运行多年的平台

- **AI 原生**：内置 MCP 服务器，可直接接入 Claude、Cursor 等智能体，另有只读 JSON API。
- **快且轻**：单个 Go 二进制，PostgreSQL 为唯一存储，页面缓存后台刷新、gzip、静态资源指纹缓存。
- **好运维**：设置无需重启即时生效，HTTP/SOCKS5 出口代理，一键与定时备份，多实例数据共享，首次使用时创建管理员。
- **人人可用**：12 种界面语言自动识别，深色/浅色主题，适配从手机到大屏的所有尺寸。

## 📸 界面预览

<table>
  <tr>
    <td width="50%"><img src="docs/images/code.png" alt="开源代码"></td>
    <td width="50%"><img src="docs/images/status.png" alt="运行状态"></td>
  </tr>
  <tr>
    <td align="center"><b>开源代码雷达</b>：214 个分类，本周涨星</td>
    <td align="center"><b>运行状态</b>：爬虫此刻正在做什么</td>
  </tr>
</table>

## 🚀 快速开始

**环境要求**：Linux 或 macOS，Docker 24+ 与 Docker Compose v2；推荐 2 核 CPU、4 GB 内存。

### 一键安装（推荐）

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
```

安装脚本会把 LinkRadar 下载到 `~/linkradar`，生成随机密钥，拉取预构建的多架构镜像（amd64 / arm64）并启动全部服务；镜像拉取失败时自动改为从源码构建（国内网络会自动切换 Go 模块代理）。再次运行即可升级，`.env` 与数据都会保留。

| 选项 | 默认值 | 说明 |
| --- | --- | --- |
| `LINKRADAR_DIR` | `~/linkradar` | 安装目录 |
| `LR_HTTP_PORT` | `7373` | 网页端口 |
| `LINKRADAR_REF` | `main` | 安装的分支或标签 |
| `LINKRADAR_BUILD` | `0` | `1` = 从源码构建 |

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | LR_HTTP_PORT=80 bash
```

### Docker Compose 手动部署

```bash
git clone https://github.com/devin740/LinkRadar.git && cd LinkRadar
./scripts/init.sh        # 生成带随机密钥的 .env
docker compose up -d     # 加 --build 则从源码构建
```

首次在可信网络打开 `http://<服务器>:7373`，从服务器 `.env` 读取 `LR_SETUP_TOKEN`，选择界面语言并自行创建管理员账号和密码。没有默认登录凭据。之后从 `/admin` 登录，升级保留已有账号。

轻量安装可用 `docker compose -f compose.yaml -f compose.light.yaml up -d`，不启动动态浏览器。仅允许登录用户访问时设置 `LR_PRIVATE_MODE=true`，默认关闭。更新前须停止旧版 Web 和 Worker，并验证备份。参见[运维与兼容性](docs/OPERATIONS.md)及[本轮验收](docs/CORE_ACCEPTANCE.md)。

<details>
<summary><b>升级、备份与卸载</b></summary>

```bash
cd ~/linkradar
docker compose pull && docker compose up -d                      # 升级
scripts/backup.sh                                                # 备份到 backups/*.dump
scripts/restore.sh backups/linkradar-<时间>.dump                  # 在任意机器上恢复
docker compose down                                              # 停止（数据卷保留）
docker compose down -v                                           # 彻底删除，包括数据
```

也可以在 **后台 → 数据备份** 中一键备份、下载并设置定时自动备份。
</details>

## 🧭 工作原理

```mermaid
flowchart LR
    subgraph 发现
      A[全网爬虫<br/>37570 种子 · sitemap · 订阅源] --> Q[(抓取队列)]
      DHT[可选原生 DHT<br/>哈希采样与元数据校验] --> S
      B[实时联网搜索] --> S
      C[GitHub 采集] --> R[(仓库与星标)]
    end
    Q --> P[抓取与渲染<br/>robots.txt · 自适应限速 · ETag]
    P --> X[提取链接<br/>网盘 · 磁力 · ed2k · 直链]
    X --> S[规范化与去重]
    S --> K[分类<br/>规则 + 特征 + 来源佐证]
    K --> D[(PostgreSQL)]
    D --> W[网页界面 · 12 种语言]
    D --> M[MCP 服务器与 JSON API]
    D --> H[链接有效性检查]
```

**web** 与 **worker** 两个进程共用一个镜像和一个 PostgreSQL 数据库。采集由 worker 按计划独立运行，不依赖有人访问网站。详见 [架构](docs/ARCHITECTURE.md) 与 [运维](docs/OPERATIONS.md)。

## 🤖 AI 接入：MCP 与 API

通过 Streamable HTTP 把 LinkRadar 接入任意 MCP 客户端（Claude Desktop、Claude Code、Cursor 等）：

```json
{
  "mcpServers": {
    "linkradar": { "url": "http://<服务器>:7373/mcp" }
  }
}
```

提供工具：`search_resources`、`get_resource`、`list_categories`、`search_sites`。同样的数据也可以通过 JSON 获取：

```bash
curl "http://<服务器>:7373/api/v1/search?q=ubuntu&limit=10"
curl "http://<服务器>:7373/api/v1/resources/123"
curl "http://<服务器>:7373/api/v1/categories"
```

接口只读，按客户端限流，可在后台要求访问令牌。完整说明见你的实例上的 `/ai` 页面。

## ⚙️ 配置

大多数设置都在 **后台 → 设置** 与 **后台 → 采集设置** 中，无需重启，10 秒内生效：爬取速度与深度、种子与排除、实时搜索、链接检查、网络代理、成人内容显示、运行统计等。后台不提供站点品牌编辑。部署相关选项在 `.env` 中：

| 变量 | 作用 |
| --- | --- |
| `LR_HTTP_PORT` / `LR_HTTP_BIND` | 对外端口与绑定地址 |
| `LR_PUBLIC_URL` | 公开访问地址（`https://` 开头时启用 Secure Cookie） |
| `LR_TRUST_PROXY` | 部署在你自己的反向代理之后时，信任 `X-Forwarded-For` |
| `LR_FETCH_PROXY` | 服务器无法直连来源站点时，爬虫使用的出口代理 |
| `LR_BROWSER_URL` | 用于 JavaScript 渲染页面的无头 Chrome（留空 = 关闭） |
| `LR_IMAGE` | 运行的镜像（默认 `ghcr.io/devin740/linkradar:latest`） |
| `DATABASE_URL` | 使用外部 PostgreSQL 16 代替内置数据库 |

## 🛠️ 开发

```bash
go test ./...                                              # 单元测试
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/postgres?sslmode=disable go test ./...
                                                           # 加上 PostgreSQL 集成与端到端测试
DATABASE_URL=... go run ./cmd/linkradar migrate            # 然后：web | worker
```

一个二进制，多种角色：`linkradar web | worker | migrate | admin | check | observe | version`。

## 🤝 参与贡献

欢迎提交 Issue 与 Pull Request，尤其是新的网盘支持、种子网站、分类规则、翻译与界面改进。提交前请运行 `go vet ./...` 与 `go test ./...`。

如果 LinkRadar 对你有帮助，点一个 ⭐ 能让更多人发现它。

<a href="https://star-history.com/#devin740/LinkRadar&Date"><img src="https://api.star-history.com/svg?repos=devin740/LinkRadar&type=Date" alt="Star history" width="600"></a>

## ⚖️ 免责声明

LinkRadar 是一个索引工具，只记录公开页面上出现的链接，**不托管、不存储、不分发任何文件**；链接能否使用取决于保存它的第三方服务。部署者应自行遵守所在地法律及被抓取网站的条款，并负责处理删除请求。爬虫默认遵守 robots.txt。

## 📄 许可证

[GNU Affero General Public License v3.0](LICENSE)。如果你把修改后的 LinkRadar 作为网络服务运行，需要向其用户提供源代码。第三方组件见 [NOTICE.md](NOTICE.md)。
