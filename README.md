<div align="center">

<a href="https://linkradar.net"><img src="docs/images/banner.svg" alt="LinkRadar" width="100%"></a>

<h3>A self-hosted search engine that never stops crawling.<br>Cloud-drive shares, magnets, direct downloads, open-source code and websites, found, deduplicated, classified and checked on your own server.</h3>

**English** · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Deutsch](README.de.md) · [Français](README.fr.md) · [Español](README.es.md) · [Русский](README.ru.md) · [Português](README.pt-BR.md)

<a href="https://github.com/devin740/LinkRadar/stargazers"><img src="https://img.shields.io/github/stars/devin740/LinkRadar?style=flat-square&logo=github&label=stars&color=2f81f7" alt="stars"></a>
<a href="https://github.com/devin740/LinkRadar/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/devin740/LinkRadar/ci.yml?branch=main&style=flat-square&label=CI" alt="CI"></a>
<img src="https://img.shields.io/badge/version-v1.1.0-2f81f7?style=flat-square" alt="version">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-0aa37f?style=flat-square" alt="license"></a>
<img src="https://img.shields.io/badge/Go-1.25-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go">
<img src="https://img.shields.io/badge/PostgreSQL-16-4169E1?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
<a href="https://github.com/devin740/LinkRadar/pkgs/container/linkradar"><img src="https://img.shields.io/badge/docker-amd64%20%7C%20arm64-2496ED?style=flat-square&logo=docker&logoColor=white" alt="Docker"></a>
<img src="https://img.shields.io/badge/MCP-ready-8b5cf6?style=flat-square" alt="MCP">

[**Website**](https://linkradar.net) · [**Quick start**](#-quick-start) · [**Features**](#-features) · [**AI & API**](#-ai-mcp--api) · [**Docs**](docs/ARCHITECTURE.md)

<img src="docs/images/home-en.png" alt="LinkRadar home page" width="100%">

</div>

> [!TIP]
> One command, about a minute, and your own resource radar is online:
> ```bash
> curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
> ```

## ✨ Features

- **Never-idle web crawler** that is not tied to any particular site. Starting from 425 built-in seeds, it discovers new websites on its own, follows robots.txt and per-site rate limits, reads sitemaps and RSS/Atom feeds, and crawls productive sites deeper and more often.
- **Live search on every query.** You see indexed results instantly while a live search runs across the web; new hits stream into the page and into the library as they arrive.
- **Every link type**: 25+ cloud drives (Baidu, Quark, Aliyun, 115, 123, PikPak, OneDrive, Google Drive, MEGA, Dropbox and more), magnet (BTIH v1 and v2), ed2k, and ordinary direct downloads (archives, installers, ISOs, APKs, e-books, audio and video, `thunder://`).
- **Precise deduplication**: links are keyed by platform and share ID, magnets are normalised (hex and Base32), and the same work from different sites is merged.
- **Smart classification**: database rules, structural title features (years, release specs, seasons, versions, grades, formats) and evidence from the source site sort everything into 10 sections and 40+ subcategories, with genre, region and year facets. Rule changes reclassify automatically.
- **Open-source code radar**: continuously harvests public GitHub repositories (slicing star and date windows to get past the 1,000-result limit), files them into a 214-category, 3-level taxonomy, and tracks daily stars to surface what is trending this week.
- **Website directory**: every site the crawler reaches is profiled and categorised (20+ categories), so you get a curated web directory for free.
- **Link health**: built-in validity checks for the major drives, plus single-byte range checks for direct downloads. Links are never deleted just because a check failed.
- **Live operations view**: real-time crawl console, 48-hour activity charts, per-source health, CPU, memory, disk, network and database usage, all on a public status page you can switch off.
- **AI-native**: an MCP server for Claude, Cursor and other agents, plus a read-only JSON API.
- **Built for production**: one Go binary, PostgreSQL as the only store, SWR page cache (pages served in 10–40 ms), gzip, hashed static assets, HTTP/SOCKS5 egress proxy, one-click and scheduled backups, multi-instance federation.
- **12 languages** with automatic browser-language detection, dark and light themes, and a responsive layout for every screen size.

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
| `LR_HTTP_PORT` | `8080` | Web port |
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

Open `http://<server>:8080`. The admin panel is at `/admin`. The first sign-in is **admin / linkradar**, and you must choose a new password right away.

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
      A[Web crawler<br/>425 seeds · sitemaps · feeds] --> Q[(Crawl frontier)]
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
    "linkradar": { "url": "http://<server>:8080/mcp" }
  }
}
```

Tools: `search_resources`, `get_resource`, `list_categories`, `search_sites`. The same data is available as JSON:

```bash
curl "http://<server>:8080/api/v1/search?q=ubuntu&limit=10"
curl "http://<server>:8080/api/v1/resources/123"
curl "http://<server>:8080/api/v1/categories"
```

Access is read-only and rate-limited per client, and an access token can be required from the admin panel. Full reference: `/ai` on your instance.

## ⚙️ Configuration

Most settings live in **Admin → Settings** and **Admin → Collection** and take effect within 10 seconds, with no restart: crawl speed and depth, seeds and exclusions, live search, link checks, proxy, adult-content visibility, site name, logo, theme and more. Deployment options are in `.env`:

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
