<div align="center">

<a href="https://linkradar.net"><img src="docs/images/banner.webp" alt="LinkRadar" width="100%"></a>

<h3>Selbst gehosteter Webcrawler und Suchmaschine für Ressourcen im Netz</h3>

<p>LinkRadar durchsucht das Web rund um die Uhr nach Cloud-Freigaben, Magnet- und ed2k-Links, Direktdownloads, Open-Source-Projekten und Websites.<br>Es entfernt Dubletten, ordnet Funde ein und prüft Links automatisch. Online zeigt LinkRadar nur Links aus der aktuellen Suche. Erst wenn die Instanz nachweislich offline ist, durchsucht sie den lokalen Index.</p>

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · **Deutsch** · [Français](README.fr.md) · [Español](README.es.md) · [Русский](README.ru.md) · [Português](README.pt-BR.md)

<a href="https://github.com/devin740/LinkRadar/stargazers"><img src="https://img.shields.io/github/stars/devin740/LinkRadar?style=flat-square&logo=github&label=stars&color=ce2236" alt="stars"></a>
<a href="https://github.com/devin740/LinkRadar/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/devin740/LinkRadar/ci.yml?branch=main&style=flat-square&label=CI" alt="CI"></a>
<img src="https://img.shields.io/badge/version-v1.1.0-ce2236?style=flat-square" alt="version">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-242427?style=flat-square" alt="license"></a>
<img src="https://img.shields.io/badge/Go-1.25-242427?style=flat-square&logo=go&logoColor=white" alt="Go">
<img src="https://img.shields.io/badge/PostgreSQL-16-242427?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
<a href="https://github.com/devin740/LinkRadar/pkgs/container/linkradar"><img src="https://img.shields.io/badge/docker-amd64%20%7C%20arm64-242427?style=flat-square&logo=docker&logoColor=white" alt="Docker"></a>
<img src="https://img.shields.io/badge/MCP-ready-242427?style=flat-square" alt="MCP">

[**Website**](https://linkradar.net) · [**Schnellstart**](#-schnellstart) · [**Auf einen Blick**](#-auf-einen-blick) · [**Funktionen**](#-funktionen) · [**KI & API**](#-ki-mcp--api) · [**Doku**](docs/ARCHITECTURE.md)

<p><strong>Leistungsstarker Webcrawler + Ressourcensuche + automatische Analyse und Sortierung</strong></p>

<img src="docs/images/home-en.png" alt="LinkRadar" width="100%">

</div>

> [!TIP]
> Starte den Crawler mit einem Befehl und baue deine eigene Bibliothek auf.
> ```bash
> curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
> ```

## ⚡ Auf einen Blick

**Von einem einzigen Link zur eigenen Bibliothek.** Noch bevor du suchst, ist der Crawler schon unterwegs. Gib LinkRadar einen öffentlichen Kurskatalog als Startpunkt. Es folgt den Links zu Vorlesungsvideos, Skripten und Codebeispielen. Verweisen mehrere Lektionen auf denselben freigegebenen Ordner, erscheint er nur einmal. Beim nächsten Besuch findet der Crawler auch neue Materialien.

<table>
  <tr>
    <th width="33%">🕷️ Crawlen</th>
    <th width="33%">🧠 Ordnen</th>
    <th width="33%">🔍 Suchen</th>
  </tr>
  <tr valign="top">
    <td>Crawlt das offene Web rund um die Uhr ab 37570 Start-URLs, entdeckt selbst neue Websites, liest Sitemaps und Feeds, rendert JavaScript-Seiten und sammelt GitHub.</td>
    <td>Extrahiert Links für über 35 Cloud-Speicher, Magnet, ed2k und Direktdownloads, dedupliziert sie per Freigabe-ID, ordnet sie in über 40 Kategorien (214 für Code) und prüft, ob sie noch funktionieren.</td>
    <td>Lokale Abfragen können in Millisekunden beantwortet werden. Live-Treffer erscheinen nach und nach, sobald die Quellen antworten. Bei bestätigtem Verbindungsausfall wechselt LinkRadar zum lokalen Index. Mit Weboberfläche in 12 Sprachen, MCP-Server und JSON-API.</td>
  </tr>
</table>

<div align="center">

**37570** Start-URLs · **35+** Link-Anbieter · **40+** Kategorien · **214** Code-Kategorien · **12** Sprachen · **1** Befehl zur Installation

</div>

**[Suchabdeckung](docs/international-search/sources.md)** · Die Oberfläche unterstützt 12 Sprachen. Lokale Tests mit aufgezeichneten Beispielen decken Englisch, Japanisch und Chinesisch ab. Zusätzliche Quellen lassen sich in der Verwaltung aktivieren. Hintergrundsuche und Linkerkennung werden getrennt erfasst. Erkannte Links können noch ungeprüft sein.

## ✨ Funktionen

### 🕷️ Ein Crawler, der nie schläft

- [**DHT**](docs/DISCOVERY.md) · `LR_NATIVE_DHT=true` · Die optionale DHT-Suche prüft den Hash und indexiert Dateinamen und Größen. Peers sehen die IP-Adresse des Servers. Dateiinhalte werden nicht übertragen.
- **Ein Web-Crawler, der nie ruht** und an keine bestimmte Website gebunden ist. Ausgehend von 37570 eingebauten Seeds entdeckt er selbstständig neue Websites, beachtet robots.txt und Zugriffsintervalle pro Site, liest Sitemaps und RSS/Atom-Feeds und crawlt ergiebige Sites tiefer und häufiger.
- **Jeder Link-Typ**: über 35 Cloud-Speicher (Baidu, Quark, Aliyun, 115, 123, PikPak, OneDrive, Google Drive, MEGA, Dropbox und mehr), Magnet (BTIH v1 und v2), ed2k sowie gewöhnliche Direktdownloads (Archive, Installer, ISOs, APKs, E-Books, Audio und Video, `thunder://`).
- **Open-Source-Code-Radar**: sammelt fortlaufend öffentliche GitHub-Repositories (in Stern- und Datumsfenstern, um die 1.000-Treffer-Grenze zu umgehen), ordnet sie in eine dreistufige Taxonomie mit 214 Kategorien ein und erfasst täglich die Sterne, um die Trends der Woche zu zeigen.
- **Live-Betriebsansicht**: Echtzeit-Crawl-Konsole, 48-Stunden-Verlauf, Zustand je Quelle, CPU-, Speicher-, Festplatten-, Netzwerk- und Datenbanknutzung, auf einer öffentlichen Statusseite, die sich abschalten lässt.

### 🔍 Eine Suchmaschine, die immer aktuell ist

- **Live-Suche.** Jede Stichwortsuche fragt die Online-Quellen neu ab und zeigt nur die aktuellen Treffer. Aktualisieren oder Blättern löst keine neue Suche aus. Freigabelinks und Hashwerte prüft LinkRadar nur lokal. Bei Stichworten greift es erst bei bestätigtem Verbindungsausfall auf den lokalen Index zurück.
- **Präzise Deduplizierung**: Links werden über Plattform und Freigabe-ID erkannt, Magnet-Hashes (Hex und Base32) normalisiert und dasselbe Werk von verschiedenen Sites zusammengeführt.
- **Intelligente Klassifizierung**: Datenbankregeln, strukturelle Titelmerkmale (Jahr, Release-Angaben, Staffeln, Versionen, Klassenstufen, Formate) und Hinweise der Quell-Site sortieren alles in 10 Bereiche und über 40 Unterkategorien, mit Filtern nach Genre, Region und Jahr. Bei Regeländerungen wird automatisch neu klassifiziert.
- **Website-Verzeichnis**: Jede vom Crawler erreichte Site wird beschrieben und in über 20 Kategorien eingeordnet; ein kuratiertes Webverzeichnis gibt es gratis dazu.
- **Link-Prüfung**: eingebaute Gültigkeitsprüfungen für die großen Cloud-Speicher sowie 1-Byte-Range-Anfragen für Direktdownloads. Links werden nie gelöscht, nur weil eine Prüfung fehlschlug.

### 🧩 Eine Plattform für den Dauerbetrieb

- **KI-nativ**: ein MCP-Server für Claude, Cursor und andere Agenten sowie eine schreibgeschützte JSON-API.
- **Für den Produktivbetrieb gebaut**: ein Go-Binary, PostgreSQL als einziger Speicher, SWR-Seitencache, gzip, gehashte statische Assets, HTTP/SOCKS5-Ausgangsproxy, Backups per Klick und nach Zeitplan, Datenaustausch zwischen Instanzen.
- **12 Sprachen** mit automatischer Erkennung der Browsersprache, dunklem und hellem Design und responsivem Layout für jede Bildschirmgröße.

## 📸 Screenshots

<table>
  <tr>
    <td width="50%"><img src="docs/images/code-en.png" alt="Open-Source-Code-Radar"></td>
    <td width="50%"><img src="docs/images/status-en.png" alt="Live-Status"></td>
  </tr>
  <tr>
    <td align="center"><b>Open-Source-Code-Radar</b>: 214 Kategorien, Sterne dieser Woche</td>
    <td align="center"><b>Live-Status</b>: was der Crawler gerade tut</td>
  </tr>
</table>

## 🚀 Schnellstart

**Voraussetzungen:** Linux oder macOS mit Docker 24+ und Docker Compose v2. Empfohlen werden 2 CPU-Kerne und 4 GB RAM.

### Installation mit einer Zeile (empfohlen)

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
```

Das Installationsskript lädt LinkRadar nach `~/linkradar`, erzeugt zufällige Geheimnisse, holt das vorgefertigte Multi-Arch-Image (amd64 und arm64) und startet alles. Lässt sich das Image nicht laden, wird aus dem Quellcode gebaut. Ein erneuter Aufruf aktualisiert; `.env` und Daten bleiben erhalten.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `LINKRADAR_DIR` | `~/linkradar` | Installationsverzeichnis |
| `LR_HTTP_PORT` | `7373` | Web-Port |
| `LINKRADAR_REF` | `main` | Zu installierender Branch oder Tag |
| `LINKRADAR_BUILD` | `0` | `1` = aus dem Quellcode bauen |

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | LR_HTTP_PORT=80 bash
```

### Docker Compose (manuell)

```bash
git clone https://github.com/devin740/LinkRadar.git && cd LinkRadar
./scripts/init.sh        # erstellt .env mit zufälligen Geheimnissen
docker compose up -d     # mit --build aus dem Quellcode bauen
```

Öffne `http://<server>:7373` in einem vertrauenswürdigen Netz. Gib `LR_SETUP_TOKEN` aus der Datei `.env` des Servers ein, wähle die Sprache und erstelle das erste Administratorkonto. Es gibt keine Standardzugangsdaten. Die Anmeldung erfolgt über `/admin`. Bestehende Konten bleiben erhalten.

<details>
<summary><b>Aktualisieren, sichern, deinstallieren</b></summary>

```bash
cd ~/linkradar
docker compose pull && docker compose up -d                      # aktualisieren
scripts/backup.sh                                                # Sicherung nach backups/*.dump
scripts/restore.sh backups/linkradar-<time>.dump                 # auf jedem Rechner wiederherstellen
docker compose down                                              # stoppen (Daten-Volumes bleiben)
docker compose down -v                                           # alles entfernen, inklusive Daten
```

Backups lassen sich auch unter **Admin → Datensicherung** erstellen, herunterladen und planen.
</details>

## 🧭 Funktionsweise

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

Die Prozesse **web** und **worker** teilen sich ein Image und eine PostgreSQL-Datenbank. Die Sammlung läuft im Worker nach eigenem Zeitplan, unabhängig davon, ob jemand die Website besucht. Siehe [Architektur](docs/ARCHITECTURE.md) und [Betrieb](docs/OPERATIONS.md).

## 🤖 KI: MCP & API

Verbinde LinkRadar per Streamable HTTP mit jedem MCP-Client (Claude Desktop, Claude Code, Cursor und andere):

```json
{
  "mcpServers": {
    "linkradar": { "url": "http://<server>:7373/mcp" }
  }
}
```

Werkzeuge: `search_resources`, `get_resource`, `list_categories`, `search_sites`. Dieselben Daten gibt es als JSON:

```bash
curl "http://<server>:7373/api/v1/search?q=ubuntu&limit=10"
curl "http://<server>:7373/api/v1/resources/123"
curl "http://<server>:7373/api/v1/categories"
```

Der Zugriff ist schreibgeschützt und pro Client begrenzt; im Admin-Bereich lässt sich ein Zugriffstoken verlangen. Vollständige Referenz: `/ai` auf deiner Instanz.

## ⚙️ Konfiguration

Die meisten Einstellungen liegen unter **Admin → Einstellungen** und **Admin → Sammlung** und wirken ohne Neustart innerhalb von 10 Sekunden: Crawl-Tempo und -Tiefe, Seeds und Ausschlüsse, Live-Suche, Link-Prüfung, Proxy, Sichtbarkeit von Erwachseneninhalten, Site-Name, Logo, Design und mehr. Bereitstellungsoptionen stehen in `.env`:

| Variable | Zweck |
| --- | --- |
| `LR_HTTP_PORT` / `LR_HTTP_BIND` | Veröffentlichter Web-Port und Bind-Adresse |
| `LR_PUBLIC_URL` | Öffentliche Basis-URL (`https://` aktiviert sichere Cookies) |
| `LR_TRUST_PROXY` | `X-Forwarded-For` vertrauen, wenn ein eigener Reverse-Proxy davor läuft |
| `LR_FETCH_PROXY` | Ausgangsproxy für den Crawler, wenn der Server Quellen nicht direkt erreicht |
| `LR_BROWSER_URL` | Headless-Chrome für per JavaScript gerenderte Seiten (leer = aus) |
| `LR_IMAGE` | Auszuführendes Image (Standard `ghcr.io/devin740/linkradar:latest`) |
| `DATABASE_URL` | Externes PostgreSQL 16 statt des mitgelieferten verwenden |

## 🛠️ Entwicklung

```bash
go test ./...                                              # Unit-Tests
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/postgres?sslmode=disable go test ./...
                                                           # plus PostgreSQL-Integrations- und End-to-End-Tests
DATABASE_URL=... go run ./cmd/linkradar migrate            # danach: web | worker
```

Ein Binary, mehrere Rollen: `linkradar web | worker | migrate | admin | check | observe | version`.

## 🤝 Mitwirken

Issues und Pull Requests sind willkommen, besonders neue Link-Anbieter, Seeds, Klassifizierungsregeln, Übersetzungen und UI-Verbesserungen. Bitte führe vor einem Pull Request `go vet ./...` und `go test ./...` aus.

Wenn dir LinkRadar nützt, hilft ein ⭐, damit mehr Menschen es finden.

<a href="https://star-history.com/#devin740/LinkRadar&Date"><img src="https://api.star-history.com/svg?repos=devin740/LinkRadar&type=Date" alt="Star history" width="600"></a>

## ⚖️ Haftungsausschluss

LinkRadar ist ein Indexierungswerkzeug. Es erfasst nur Links, die auf öffentlich zugänglichen Seiten stehen, und **hostet, speichert oder verbreitet keinerlei Dateien**. Ob ein Link funktioniert, hängt vom Drittanbieter ab, der ihn bereitstellt. Betreiber sind dafür verantwortlich, die Gesetze ihres Landes und die Bedingungen der gecrawlten Sites einzuhalten und Löschanfragen zu bearbeiten. Der Crawler beachtet standardmäßig robots.txt.

## 📄 Lizenz

[GNU Affero General Public License v3.0](LICENSE). Wer ein verändertes LinkRadar als Netzwerkdienst betreibt, muss den Nutzern den Quellcode zugänglich machen. Komponenten Dritter sind in [NOTICE.md](NOTICE.md) aufgeführt.
