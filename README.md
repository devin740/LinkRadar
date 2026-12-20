<div align="center">

<a href="https://linkradar.net"><img src="docs/images/banner.webp" alt="LinkRadar" width="100%"></a>

<h3>A self-hosted web crawler and search engine for online resources</h3>

<p>LinkRadar crawls the web 24/7 for cloud storage shares, magnet links, ed2k links, direct downloads, open-source projects and websites. It removes duplicates, sorts resources and checks links automatically. Hybrid search includes indexed resources alongside live matches. You can also view only the current round.</p>

**English** · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Deutsch](README.de.md) · [Français](README.fr.md) · [Español](README.es.md) · [Русский](README.ru.md) · [Português](README.pt-BR.md)

<a href="https://github.com/devin740/LinkRadar/stargazers"><img src="https://img.shields.io/github/stars/devin740/LinkRadar?style=flat-square&logo=github&label=stars&color=ce2236" alt="stars"></a>
<a href="https://github.com/devin740/LinkRadar/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/devin740/LinkRadar/ci.yml?branch=main&style=flat-square&label=CI" alt="CI"></a>
<img src="https://img.shields.io/badge/version-v1.1.0-ce2236?style=flat-square" alt="version">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-242427?style=flat-square" alt="license"></a>
<img src="https://img.shields.io/badge/Go-1.25-242427?style=flat-square&logo=go&logoColor=white" alt="Go">
<img src="https://img.shields.io/badge/PostgreSQL-16-242427?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
<a href="https://github.com/devin740/LinkRadar/pkgs/container/linkradar"><img src="https://img.shields.io/badge/docker-amd64%20%7C%20arm64-242427?style=flat-square&logo=docker&logoColor=white" alt="Docker"></a>
<img src="https://img.shields.io/badge/MCP-ready-242427?style=flat-square" alt="MCP">

[**Website**](https://linkradar.net) · [**Quick start**](#-quick-start) · [**At a glance**](#-at-a-glance) · [**Features**](#-features) · [**AI & API**](#-ai-mcp--api) · [**Docs**](docs/ARCHITECTURE.md)

<p><strong>Powerful web crawling + resource search + automatic organization</strong></p>

<img src="docs/images/home-en.png" alt="LinkRadar home page" width="100%">

</div>

[Download LinkRadar Desktop](https://linkradar.net/app/) · [Desktop guide](desktop/README.md) · [Docker feature comparison](docs/desktop/DOCKER_PARITY.md)

> [!TIP]
> Start building your own searchable library with one command.
> ```bash
> curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
> ```

## ⚡ At a glance

**From a single link to a library of your own.** Before you type a query, LinkRadar is already looking. Give it a public course catalog and it follows links to lecture videos, notes and sample code. If several lessons link to the same shared folder, it appears just once in your library. On return visits, the crawler picks up new material.

<table>
  <tr>
    <th width="33%">🕷️ Crawl</th>
    <th width="33%">🧠 Organise</th>
    <th width="33%">🔍 Search</th>
  </tr>
  <tr valign="top">
    <td>Crawls the open web around the clock from 870 fixed entry points and 36,700 rotating hostnames, discovers new sites on its own, reads sitemaps and feeds, renders JavaScript pages and harvests GitHub.</td>
    <td>Extracts links for 35+ cloud drives, magnet, ed2k and direct downloads, deduplicates them by share ID, sorts them into 40+ categories (214 for code) and checks that they still work.</td>
    <td>Local index lookups can take just milliseconds. Live results appear in batches as sources respond. When LinkRadar confirms it’s offline, it switches to the local index. Includes a web UI in 12 languages, an MCP server and a JSON API.</td>
  </tr>
</table>

<div align="center">

**37,715** seed URLs · **35+** link providers · **40+** categories · **214** code categories · **12** languages · **1** command to install

</div>

**[Search coverage](docs/international-search/sources.md)** · 12 interface languages. Local replay tests cover English, Japanese and Chinese. Enable optional online sources in Admin → Collection. Background crawling and link recognition have separate coverage. A recognized link may still be unverified.

## ✨ Features

### 🕷️ A crawler that never sleeps

See the [collection report](docs/DISCOVERY.md) for tested listings, feeds and source limitations.

- **Optional native DHT discovery.** Set `LR_NATIVE_DHT=true` in `.env`, run `docker compose run --rm --no-deps migrate` with the database running, then `docker compose up -d --no-deps worker`. The worker uses outbound IPv4 UDP and TCP. Public nodes and peers can see your egress IP. It checks v1 info hashes against the metadata, skips private torrents and indexes file names and sizes. It never downloads or serves content pieces. No published P2P port is needed. You can still sync a separate bitmagnet index with `LR_BITMAGNET_URL`.

- **Not tied to any site.** The crawler rotates through [international directories](docs/DISCOVERY.md) hourly, follows public links and recognizes multilingual downloads, cloud shares, magnets, ed2k and direct files. Reach depends on connectivity, site policies and crawl budgets.
- **Crawls like a professional.** It follows robots.txt, adapts its speed to each site (AutoThrottle), skips unchanged pages (ETag and Last-Modified), avoids trap URLs, and reads sitemaps and RSS/Atom feeds to find every detail page and new post.
- **Gets smarter as it runs.** Sites that yield resources are crawled deeper and more often, and their feeds are subscribed automatically. Headless Chrome renders JavaScript-only pages.
- **Local and online search** share a single results view. By default online results show only links returned by authorized sources in this round. Explicit hybrid mode and legacy mixed links label historical additions separately. Manage saved queries in Settings.
- **Crawler performance** in Settings controls concurrent pages and admission rate. Low, medium (default) and high target 20%, 50% and 80% of CPU available to the worker. These are soft targets. Container quotas, host delays, robots rules and disk protection still apply. Discovered download sites and healthy sites with at least ten resource links join the recurring seed queue.
- **Software → Open source** at `/apps` lets you find alternatives, filter by system and download client builds from GitHub Releases. Each app has a page with available architectures, file sizes and publisher-provided checksums.
- **Collects every kind of link**: 35+ cloud drives (Baidu, Quark, Aliyun, 115, 123, PikPak, OneDrive, Google Drive, MEGA, Dropbox and more), magnet (BTIH v1, BTMH v2 and hybrid), ed2k, and direct downloads (archives, installers, ISOs, APKs, e-books, audio, video, `thunder://`).
- **Harvests open source, too.** It continuously collects public GitHub repositories, slicing star and date windows to get past the 1,000-result search limit, and records stars every day.
- **Shows its work.** A live console shows the pages being crawled right now, with pages per minute, new resources per hour, per-source health, and CPU, memory, disk, network and database usage.

### 🔍 A search engine that is always fresh

- **Live search.** Each submission starts a fresh search. Only links observed in this round are shown. Paging and refresh are read-only. Positive keywords in `"Open Data" -preview` go to enabled providers. Title filters apply within the round. Exact links and hashes stay local. Only confirmed loss of connectivity enables fallback.
- **Private alerts.** Admins can save filters at `/admin/saved`. New public matches generate in-app alerts. Running the saved query again sends its keywords to enabled providers.
- **Clean results.** Links are keyed by platform and share ID, magnets are normalised (hex and Base32), chapters with matching edition evidence can be expanded together, and copy suffixes, adverts and navigation junk are filtered out.
- **Organised for browsing.** LinkRadar weighs titles, file extensions, file sizes and source labels to distinguish series, courses, music, software and datasets. Browse by genre, region and year. Uncertain matches stay unclassified. Enable adult categories in Settings to show them in Video and Sites.
- **Project discovery** combines three levels of categories with language, platform, and topic filters. Search by GitHub URL or keyword. Project details show classification signals, licenses, observed star history and related projects.
- **Open source projects** support sorting by stars, date added, last push, creation date, seven-day star gains, forks and rising projects. Switching the order keeps your query and filters. Choose the page size on each list. LinkRadar caches site icons and GitHub owner avatars locally.
- **A website directory**: every site the crawler reaches is profiled and filed into 20+ categories.
- **Links you can trust**: validity checks for the major drives and single-byte range checks for direct downloads; links are never deleted just because a check failed.

### 🧩 A platform built to run for years

- **AI-native**: an MCP server for Claude, Cursor and other agents, plus a read-only JSON API.
- **Fast and lean**: one Go binary, PostgreSQL as the only store, SWR page cache, gzip, and hashed static assets.
- **Operable**: settings apply without a restart, HTTP/SOCKS5 egress proxy, one-click and scheduled backups, federation between instances, and administrator setup on first use.
- **For everyone**: 12 languages with automatic detection, dark and light themes, and a responsive layout for every screen size.

## 📸 Screenshots

<table>
  <tr>
    <td width="50%"><img src="docs/images/code-en.png" alt="Open-source code radar"></td>
    <td width="50%"><img src="docs/images/status-en.png" alt="Live operations and status"></td>
  </tr>
  <tr>
    <td align="center"><b>Open-source code radar</b>: 214 categories, weekly star gains</td>
    <td align="center"><b>Live status</b>: what the crawler is doing right now</td>
  </tr>
</table>

## 🚀 Quick start

**Requirements:** Linux or macOS with Docker 24+ and Docker Compose v2. 2 CPU cores and 4 GB RAM are recommended.

### One-line install (recommended)

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
```

The installer downloads LinkRadar into `~/linkradar`, generates random secrets, pulls the prebuilt multi-arch image (amd64 and arm64) and starts everything. If the image cannot be pulled, it builds from source instead. Run it again at any time to upgrade; your `.env` and data are kept.

| Option | Default | Meaning |
| --- | --- | --- |
| `LINKRADAR_DIR` | `~/linkradar` | Install directory |
| `LR_HTTP_PORT` | `7373` | Web port |
| `LINKRADAR_REF` | `main` | Branch or tag to install |
| `LINKRADAR_BUILD` | `0` | `1` = build from source |

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | LR_HTTP_PORT=80 bash
```

### Docker Compose (manual)

```bash
git clone https://github.com/devin740/LinkRadar.git && cd LinkRadar
./scripts/init.sh        # creates .env with random secrets
docker compose up -d     # add --build to build from source
```

Open `http://<server>:7373` on a trusted network. Enter `LR_SETUP_TOKEN` from the server’s `.env`, choose your language and create the first administrator. There is no default login. Sign in at `/admin`. Existing accounts are preserved. Anyone who can reach the service can browse and search by default. Enable private mode to restrict access.

For a browser-free install use `docker compose -f compose.yaml -f compose.light.yaml up -d`. Set `LR_PRIVATE_MODE=true` for session-only access (default off). Stop old workers and web processes and verify a backup before migration. See [operations](docs/OPERATIONS.md) and [validation](docs/CORE_ACCEPTANCE.md).

<details>
<summary><b>Upgrade, back up, uninstall</b></summary>

```bash
cd ~/linkradar
docker compose pull && docker compose up -d                      # upgrade
scripts/backup.sh                                                # back up to backups/*.dump
scripts/restore.sh backups/linkradar-<time>.dump                 # restore on any machine
docker compose down                                              # stop (data volumes are kept)
docker compose down -v                                           # remove everything, data included
```

Backups can also be made, downloaded and scheduled from **Admin → Backups**.
</details>

## 🧭 How it works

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

The **web** and **worker** processes share one image and one PostgreSQL database. Collection runs in the worker on its own schedule, whether or not anyone visits the site. See [Architecture](docs/ARCHITECTURE.md) and [Operations](docs/OPERATIONS.md).

## 🤖 AI, MCP & API

Connect LinkRadar to any MCP client (Claude Desktop, Claude Code, Cursor and others) over Streamable HTTP:

```json
{
  "mcpServers": {
    "linkradar": { "url": "http://<server>:7373/mcp" }
  }
}
```

Tools: `search_resources`, `get_resource`, `list_categories`, `search_sites`. The same data is available as JSON:

```bash
curl "http://<server>:7373/api/v1/search?q=ubuntu&limit=10"
curl "http://<server>:7373/api/v1/resources/123"
curl "http://<server>:7373/api/v1/categories"
```

Access is read-only and rate-limited per client, and an access token can be required from the admin panel. Full reference: `/ai` on your instance.

## ⚙️ Configuration

Most settings live in **Admin → Settings** and **Admin → Collection** and take effect within 10 seconds, with no restart: crawl speed and depth, seeds and exclusions, live search, link checks, proxy, adult-content visibility and statistics. Site branding is fixed at deployment. Deployment options are in `.env`:

| Variable | Purpose |
| --- | --- |
| `LR_HTTP_PORT` / `LR_HTTP_BIND` | Published web port and bind address |
| `LR_PUBLIC_URL` | Public base URL (an `https://` URL enables secure cookies) |
| `LR_TRUST_PROXY` | Trust `X-Forwarded-For` when running behind your own reverse proxy |
| `LR_FETCH_PROXY` | Egress proxy for the crawler when the server cannot reach sources directly |
| `LR_BROWSER_URL` | Headless Chrome for JavaScript-rendered pages (empty = off) |
| `LR_IMAGE` | Image to run (default `ghcr.io/devin740/linkradar:latest`) |
| `DATABASE_URL` | Use an external PostgreSQL 16 instead of the bundled one |

## 🛠️ Development

```bash
go test ./...                                              # unit tests
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/postgres?sslmode=disable go test ./...
                                                           # plus PostgreSQL integration and end-to-end tests
DATABASE_URL=... go run ./cmd/linkradar migrate            # then: web | worker
```

One binary, several roles: `linkradar web | worker | migrate | admin | check | observe | version`.

## 🤝 Contributing

Issues and pull requests are welcome: new link providers, seeds, classification rules, translations and UI improvements especially. Please run `go vet ./...` and `go test ./...` before you open a pull request.

If LinkRadar is useful to you, a ⭐ helps more people find it.

<a href="https://star-history.com/#devin740/LinkRadar&Date"><img src="https://api.star-history.com/svg?repos=devin740/LinkRadar&type=Date" alt="Star history" width="600"></a>

## ⚖️ Disclaimer

LinkRadar is an indexing tool. It only records links that appear on publicly accessible pages and **never hosts, stores or distributes any files**. Whether a link works depends on the third-party service that holds it. Operators are responsible for complying with the laws of their jurisdiction and with the terms of the sites they crawl, and for handling takedown requests. The crawler honours robots.txt by default.

## 📄 License

[GNU Affero General Public License v3.0](LICENSE). If you run a modified LinkRadar as a network service, you must make your source code available to its users. Third-party components are listed in [NOTICE.md](NOTICE.md).
