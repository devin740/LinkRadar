<div align="center">

<a href="https://linkradar.net"><img src="docs/images/banner.webp" alt="LinkRadar" width="100%"></a>

<h3>自架的全網資源爬蟲與搜尋引擎</h3>

<p>LinkRadar 全天候搜尋全球網路，自動收集雲端硬碟分享、磁力連結、ed2k、直接下載連結、開源專案與網站。<br>自動移除重複項目、分類並檢查連結是否有效。連網時只顯示本次找到的連結。確認執行個體離線後，才查詢自己的索引。</p>

[English](README.md) · [简体中文](README.zh-CN.md) · **繁體中文** · [日本語](README.ja.md) · [한국어](README.ko.md) · [Deutsch](README.de.md) · [Français](README.fr.md) · [Español](README.es.md) · [Русский](README.ru.md) · [Português](README.pt-BR.md)

<a href="https://github.com/devin740/LinkRadar/stargazers"><img src="https://img.shields.io/github/stars/devin740/LinkRadar?style=flat-square&logo=github&label=stars&color=ce2236" alt="stars"></a>
<a href="https://github.com/devin740/LinkRadar/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/devin740/LinkRadar/ci.yml?branch=main&style=flat-square&label=CI" alt="CI"></a>
<img src="https://img.shields.io/badge/version-v1.1.0-ce2236?style=flat-square" alt="version">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-242427?style=flat-square" alt="license"></a>
<img src="https://img.shields.io/badge/Go-1.25-242427?style=flat-square&logo=go&logoColor=white" alt="Go">
<img src="https://img.shields.io/badge/PostgreSQL-16-242427?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
<a href="https://github.com/devin740/LinkRadar/pkgs/container/linkradar"><img src="https://img.shields.io/badge/docker-amd64%20%7C%20arm64-242427?style=flat-square&logo=docker&logoColor=white" alt="Docker"></a>
<img src="https://img.shields.io/badge/MCP-ready-242427?style=flat-square" alt="MCP">

[**官網**](https://linkradar.net) · [**快速開始**](#-快速開始) · [**一圖看懂**](#-一圖看懂) · [**功能**](#-功能亮點) · [**AI 與 API**](#-ai-接入mcp-與-api) · [**文件**](docs/ARCHITECTURE.md)

<p><strong>強大的網路爬蟲 + 資源搜尋引擎 + 自動分析整理</strong></p>

<img src="docs/images/home.png" alt="LinkRadar" width="100%">

</div>

> [!TIP]
> 只要一行指令，就能用爬蟲建立自己的資源庫。
> ```bash
> curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
> ```

## ⚡ 一圖看懂

**從一條連結，到一座資源庫。** 你還沒搜尋，爬蟲已經在找。從一份公開的課程目錄出發，LinkRadar 會沿著連結找到教學影片、講義和範例程式碼。即使好幾個章節都指向同一個分享資料夾，也只會收錄一次。下次造訪時，爬蟲還會找出新增的教材。

<table>
  <tr>
    <th width="33%">🕷️ 爬取</th>
    <th width="33%">🧠 整理</th>
    <th width="33%">🔍 搜尋</th>
  </tr>
  <tr valign="top">
    <td>從 37570 個種子網址出發 7×24 小時全網爬取，自動發現新網站，讀取 sitemap 與訂閱源，渲染 JavaScript 頁面，並持續採集 GitHub。</td>
    <td>識別 35+ 網盤、磁力、ed2k 與直連，依分享 ID 精準去重，自動分入 40+ 分類（程式碼 214 類），並定期校驗連結是否仍然有效。</td>
    <td>本機索引查詢可在幾毫秒內完成。連網搜尋會依各來源的回應速度分批顯示結果。確認離線後，自動改用本機索引。提供 12 種介面語言、MCP 伺服器與 JSON API。</td>
  </tr>
</table>

<div align="center">

**37570** 個種子網址 · **35+** 種連結來源 · **40+** 個分類 · **214** 個程式碼分類 · **12** 種語言 · **1** 行指令安裝

</div>

**[搜尋涵蓋範圍](docs/international-search/sources.md)** · 介面支援 12 種語言。已在本機重播中文、英文、日文測試。可在後台的採集設定啟用其他線上來源。背景採集和連結辨識分開統計，已辨識的連結仍可能尚未驗證。

## ✨ 功能亮點

### 🕷️ 永不休眠的網路爬蟲

- [**DHT**](docs/DISCOVERY.md) · `LR_NATIVE_DHT=true` · 原生 DHT 可獨立探索磁力資源。公開節點可見出口 IP。系統核對雜湊後索引檔名與大小，不傳輸檔案內容。
- **全天候全網爬蟲**：不綁定任何特定網站。從 37570 個內建種子出發自動發現新網站，遵守 robots.txt 與每站存取間隔，讀取 sitemap 與 RSS/Atom 訂閱，越有資源的網站抓得越深、越勤。
- **涵蓋所有連結類型**：35+ 網盤（百度、夸克、阿里、115、123、PikPak、OneDrive、Google Drive、MEGA、Dropbox 等）、磁力（BTIH v1 / BTMH v2）、ed2k，以及一般直連下載（壓縮檔、安裝檔、映像檔、APK、電子書、影音、`thunder://`）。
- **開源程式碼雷達**：持續採集 GitHub 公開儲存庫（依星標與日期區間切片，突破 1000 筆搜尋上限），歸入 214 個三層分類，每日記錄星標，呈現本週漲星最快的專案。
- **即時維運面板**：即時抓取主控台、48 小時趨勢、各來源健康度、CPU/記憶體/磁碟/網路/資料庫用量，前台「運行狀態」頁可隨時關閉。

### 🔍 永遠新鮮的搜尋引擎

- **即時搜尋**。每次送出關鍵字都會重新連網搜尋，只顯示這次找到的連結。重新整理或翻頁不會重搜。分享連結與雜湊值只在本機查詢。確認離線後才會改用本機索引。
- **精準去重**：依「平台 + 分享 ID」識別連結，磁力十六進位/Base32 統一正規化，不同網站的同一作品自動合併。
- **智慧分類**：資料庫規則 + 標題結構特徵（年份、片源規格、季集、版本號、年級、格式等）+ 來源網站佐證，分入 10 大板塊、40+ 子類，並提供題材、地區、年份篩選；規則變更後自動重新分類。
- **網址目錄**：爬蟲到達的每個網站都會讀取簡介並自動分入 20+ 類，順手得到一份精選網址導覽。
- **連結有效性檢查**：內建主流網盤有效性檢查，直連以單位元組範圍請求校驗；從不因檢查失敗刪除連結。

### 🧩 可以穩定運行多年的平台

- **AI 原生**：內建 MCP 伺服器，可直接接入 Claude、Cursor 等智慧體，另有唯讀 JSON API。
- **生產級架構**：單一 Go 執行檔，PostgreSQL 為唯一儲存；頁面快取背景更新、gzip、靜態資源指紋快取、HTTP/SOCKS5 出口代理、一鍵與定時備份、多實例資料共享。
- **12 種介面語言**：自動符合瀏覽器語言，深色/淺色主題，適配從手機到大螢幕的各種尺寸。

## 📸 介面預覽

<table>
  <tr>
    <td width="50%"><img src="docs/images/code.png" alt="開源程式碼雷達"></td>
    <td width="50%"><img src="docs/images/status.png" alt="運行狀態"></td>
  </tr>
  <tr>
    <td align="center"><b>開源程式碼雷達</b>：214 個分類，本週漲星</td>
    <td align="center"><b>運行狀態</b>：爬蟲此刻正在做什麼</td>
  </tr>
</table>

## 🚀 快速開始

**環境需求**：Linux 或 macOS，Docker 24+ 與 Docker Compose v2；建議 2 核 CPU、4 GB 記憶體。

### 一鍵安裝（推薦）

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
```

安裝腳本會把 LinkRadar 下載到 `~/linkradar`，產生隨機金鑰，拉取預先建置的多架構映像（amd64 / arm64）並啟動所有服務；映像拉取失敗時自動改為從原始碼建置。再次執行即可升級，`.env` 與資料都會保留。

| 選項 | 預設值 | 說明 |
| --- | --- | --- |
| `LINKRADAR_DIR` | `~/linkradar` | 安裝目錄 |
| `LR_HTTP_PORT` | `7373` | 網頁連接埠 |
| `LINKRADAR_REF` | `main` | 安裝的分支或標籤 |
| `LINKRADAR_BUILD` | `0` | `1` = 從原始碼建置 |

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | LR_HTTP_PORT=80 bash
```

### Docker Compose 手動部署

```bash
git clone https://github.com/devin740/LinkRadar.git && cd LinkRadar
./scripts/init.sh        # 產生帶隨機金鑰的 .env
docker compose up -d     # 加 --build 則從原始碼建置
```

首次在可信任的網路開啟 `http://<伺服器>:7373`，輸入伺服器 `.env` 內的 `LR_SETUP_TOKEN`，選擇介面語言並建立管理員帳號與密碼。沒有預設帳密。之後從 `/admin` 登入，升級保留既有帳號。

<details>
<summary><b>升級、備份與解除安裝</b></summary>

```bash
cd ~/linkradar
docker compose pull && docker compose up -d                      # 升級
scripts/backup.sh                                                # 備份到 backups/*.dump
scripts/restore.sh backups/linkradar-<time>.dump                 # 在任意機器上還原
docker compose down                                              # 停止（保留資料卷）
docker compose down -v                                           # 完全移除，包括資料
```

也可以在 **後台 → 資料備份** 一鍵備份、下載並設定定時自動備份。
</details>

## 🧭 運作原理

```mermaid
flowchart LR
    subgraph Discover
      A[Web crawler<br/>37570 seeds · sitemaps · feeds] --> Q[(Crawl frontier)]
      DHT[Optional native DHT<br/>BEP 51 · BEP 9] --> S
      B[Live web search] --> S
      C[GitHub harvester] --> R[(Repos & stars)]
    end
    Q --> P[Fetch & render<br/>robots.txt · AutoThrottle · ETag]
    P --> X[Extract links<br/>drives · magnet · ed2k · direct]
    X --> S[Normalise & dedupe]
    S --> K[Classify<br/>rules + features + site evidence]
    K --> D[(PostgreSQL)]
    D --> W[Web UI · 12 languages]
    D --> M[MCP server & JSON API]
    D --> H[Link health checks]
```

**web** 與 **worker** 兩個行程共用一個映像與一個 PostgreSQL 資料庫。採集由 worker 依排程獨立執行，不依賴有人造訪網站。詳見 [架構](docs/ARCHITECTURE.md) 與 [維運](docs/OPERATIONS.md)。

## 🤖 AI 接入：MCP 與 API

透過 Streamable HTTP 將 LinkRadar 接入任何 MCP 用戶端（Claude Desktop、Claude Code、Cursor 等）：

```json
{
  "mcpServers": {
    "linkradar": { "url": "http://<server>:7373/mcp" }
  }
}
```

提供工具：`search_resources`、`get_resource`、`list_categories`、`search_sites`。同樣的資料也可透過 JSON 取得：

```bash
curl "http://<server>:7373/api/v1/search?q=ubuntu&limit=10"
curl "http://<server>:7373/api/v1/resources/123"
curl "http://<server>:7373/api/v1/categories"
```

介面唯讀，依用戶端限流，可在後台要求存取權杖。完整說明見你實例上的 `/ai` 頁面。

## ⚙️ 設定

大多數設定都在 **後台 → 系統設定** 與 **後台 → 採集設定**，無需重啟，10 秒內生效：爬取速度與深度、種子與排除、即時搜尋、連結檢查、網路代理、成人內容顯示、站點名稱、Logo、主題等。部署相關選項在 `.env`：

| 變數 | 用途 |
| --- | --- |
| `LR_HTTP_PORT` / `LR_HTTP_BIND` | 對外連接埠與綁定位址 |
| `LR_PUBLIC_URL` | 公開存取網址（`https://` 開頭時啟用 Secure Cookie） |
| `LR_TRUST_PROXY` | 部署在你自己的反向代理之後時，信任 `X-Forwarded-For` |
| `LR_FETCH_PROXY` | 伺服器無法直連來源站點時，爬蟲使用的出口代理 |
| `LR_BROWSER_URL` | 用於 JavaScript 渲染頁面的無頭 Chrome（留空 = 關閉） |
| `LR_IMAGE` | 執行的映像（預設 `ghcr.io/devin740/linkradar:latest`） |
| `DATABASE_URL` | 使用外部 PostgreSQL 16 取代內建資料庫 |

## 🛠️ 開發

```bash
go test ./...                                              # 單元測試
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/postgres?sslmode=disable go test ./...
                                                           # 加上 PostgreSQL 整合與端對端測試
DATABASE_URL=... go run ./cmd/linkradar migrate            # 接著: web | worker
```

一個執行檔，多種角色：`linkradar web | worker | migrate | admin | check | observe | version`。

## 🤝 參與貢獻

歡迎提交 Issue 與 Pull Request，尤其是新的網盤支援、種子網站、分類規則、翻譯與介面改進。提交前請執行 `go vet ./...` 與 `go test ./...`。

如果 LinkRadar 對你有幫助，點一顆 ⭐ 能讓更多人發現它。

<a href="https://star-history.com/#devin740/LinkRadar&Date"><img src="https://api.star-history.com/svg?repos=devin740/LinkRadar&type=Date" alt="Star history" width="600"></a>

## ⚖️ 免責聲明

LinkRadar 是一個索引工具，只記錄公開頁面上出現的連結，**不託管、不儲存、不散布任何檔案**；連結能否使用取決於保存它的第三方服務。部署者應自行遵守所在地法律及被抓取網站的條款，並負責處理刪除請求。爬蟲預設遵守 robots.txt。

## 📄 授權條款

[GNU Affero General Public License v3.0](LICENSE)。若你將修改後的 LinkRadar 作為網路服務執行，需要向其使用者提供原始碼。第三方元件見 [NOTICE.md](NOTICE.md)。
