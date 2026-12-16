<div align="center">

<a href="https://linkradar.net"><img src="docs/images/banner.webp" alt="LinkRadar" width="100%"></a>

<h3>Собственный веб-краулер и поисковая система на вашем сервере</h3>

<p>LinkRadar круглосуточно обходит интернет и собирает ссылки на файлы в облаке, магнет-ссылки, ссылки ed2k, прямые ссылки на скачивание, проекты с открытым кодом и сайты.<br>Система автоматически удаляет дубликаты, распределяет находки по категориям и проверяет ссылки. При наличии сети LinkRadar показывает только ссылки, найденные в текущем поиске. Поиск по локальному индексу включается после подтверждения потери связи у сервера.</p>

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Deutsch](README.de.md) · [Français](README.fr.md) · [Español](README.es.md) · **Русский** · [Português](README.pt-BR.md)

<a href="https://github.com/devin740/LinkRadar/stargazers"><img src="https://img.shields.io/github/stars/devin740/LinkRadar?style=flat-square&logo=github&label=stars&color=ce2236" alt="stars"></a>
<a href="https://github.com/devin740/LinkRadar/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/devin740/LinkRadar/ci.yml?branch=main&style=flat-square&label=CI" alt="CI"></a>
<img src="https://img.shields.io/badge/version-v1.1.0-ce2236?style=flat-square" alt="version">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-242427?style=flat-square" alt="license"></a>
<img src="https://img.shields.io/badge/Go-1.25-242427?style=flat-square&logo=go&logoColor=white" alt="Go">
<img src="https://img.shields.io/badge/PostgreSQL-16-242427?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
<a href="https://github.com/devin740/LinkRadar/pkgs/container/linkradar"><img src="https://img.shields.io/badge/docker-amd64%20%7C%20arm64-242427?style=flat-square&logo=docker&logoColor=white" alt="Docker"></a>
<img src="https://img.shields.io/badge/MCP-ready-242427?style=flat-square" alt="MCP">

[**Сайт**](https://linkradar.net) · [**Быстрый старт**](#-быстрый-старт) · [**Коротко**](#-коротко) · [**Возможности**](#-возможности) · [**ИИ и API**](#-ии-mcp-и-api) · [**Документация**](docs/ARCHITECTURE.md)

<p><strong>Мощный веб-краулер + поиск ресурсов + автоматический анализ и сортировка</strong></p>

<img src="docs/images/home-en.png" alt="LinkRadar" width="100%">

</div>

> [!TIP]
> Запустите краулер одной командой и начните собирать свою библиотеку.
> ```bash
> curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
> ```

## ⚡ Коротко

**От одной ссылки до собственной библиотеки.** Вы ещё не ввели запрос, а краулер уже ищет. Укажите адрес открытого каталога курсов, и LinkRadar пройдёт по ссылкам к видеолекциям, конспектам и примерам кода. Если несколько занятий ссылаются на одну общую папку, она появится в библиотеке только один раз. При следующем обходе краулер найдёт новые материалы.

<table>
  <tr>
    <th width="33%">🕷️ Обход</th>
    <th width="33%">🧠 Упорядочивание</th>
    <th width="33%">🔍 Поиск</th>
  </tr>
  <tr valign="top">
    <td>Круглосуточно обходит открытый веб, начиная с 37570 стартовых адресов, сам находит новые сайты, читает sitemap и ленты, отрисовывает JavaScript-страницы и собирает GitHub.</td>
    <td>Извлекает ссылки более чем 35 облачных хранилищ, magnet, ed2k и прямые загрузки, устраняет дубли по ID раздачи, раскладывает по 40+ категориям (214 для кода) и проверяет, работают ли ссылки.</td>
    <td>Локальный индекс может ответить за миллисекунды. Результаты онлайн-поиска появляются по мере ответа источников. При подтверждённом отсутствии связи LinkRadar переходит на локальный индекс. Доступны веб-интерфейс на 12 языках, MCP-сервер и JSON API.</td>
  </tr>
</table>

<div align="center">

**37570** стартовых адресов · **35+** источников ссылок · **40+** категорий · **214** категорий кода · **12** языков · **1** команда для установки

</div>

**[Охват поиска](docs/international-search/sources.md)** · Интерфейс доступен на 12 языках. Локальные тесты на модельных данных охватывают английский, японский и китайский. Дополнительные источники включаются в настройках сбора. Фоновый сбор и распознавание ссылок учитываются отдельно. Доступность найденной ссылки может быть ещё не проверена.

## ✨ Возможности

### 🕷️ Краулер, который никогда не спит

- [**DHT**](docs/DISCOVERY.md) · `LR_NATIVE_DHT=true` · При включении DHT узлам виден внешний IP сервера. После проверки хеша индексируются имена и размеры файлов без передачи их содержимого.
- **Неутомимый веб-краулер**, не привязанный к конкретным сайтам. Начиная с 37570 встроенных стартовых адресов, он сам находит новые сайты, соблюдает robots.txt и интервалы доступа к каждому сайту, читает sitemap и ленты RSS/Atom и глубже и чаще обходит продуктивные сайты.
- **Любые типы ссылок**: более 35 облачных хранилищ (Baidu, Quark, Aliyun, 115, 123, PikPak, OneDrive, Google Drive, MEGA, Dropbox и другие), magnet (BTIH v1 и v2), ed2k и обычные прямые загрузки (архивы, установщики, ISO, APK, электронные книги, аудио и видео, `thunder://`).
- **Радар открытого кода**: непрерывно собирает публичные репозитории GitHub (окнами по звёздам и датам, обходя лимит в 1000 результатов), раскладывает их по трёхуровневой таксономии из 214 категорий и ежедневно отслеживает звёзды, показывая тренды недели.
- **Мониторинг в реальном времени**: живая консоль обхода, активность за 48 часов, состояние каждого источника, загрузка CPU, памяти, диска, сети и базы данных на публичной странице статуса, которую можно отключить.

### 🔍 Поисковик, который всегда актуален

- **Поиск в реальном времени.** Каждый запрос по ключевым словам запускает новый поиск в сети. На странице видны только ссылки, найденные в этот раз. Обновление страницы и переход между страницами не повторяют поиск. Ссылки общего доступа и хеши проверяются только локально. Поиск по ключевым словам переходит на локальный индекс только при подтверждённом отсутствии связи.
- **Точное устранение дублей**: ссылки определяются по платформе и ID раздачи, хеши magnet (hex и Base32) нормализуются, а одно и то же произведение с разных сайтов объединяется.
- **Умная классификация**: правила в базе данных, структурные признаки названий (год, параметры релиза, сезоны, версии, классы, форматы) и подсказки исходного сайта распределяют всё по 10 разделам и более чем 40 подкатегориям с фильтрами по жанру, региону и году. При изменении правил классификация обновляется автоматически.
- **Каталог сайтов**: каждый сайт, до которого добрался краулер, описывается и классифицируется (более 20 категорий); тематический веб-каталог в подарок.
- **Проверка ссылок**: встроенные проверки для основных облачных хранилищ и однобайтовые Range-запросы для прямых загрузок. Ссылка никогда не удаляется только из-за неудачной проверки.

### 🧩 Платформа для многолетней работы

- **Создан для ИИ**: MCP-сервер для Claude, Cursor и других агентов, а также JSON API только для чтения.
- **Готов к продакшену**: один бинарный файл на Go, PostgreSQL как единственное хранилище, SWR-кеш страниц, gzip, хешированные статические файлы, исходящий прокси HTTP/SOCKS5, резервные копии в один клик и по расписанию, федерация между экземплярами.
- **12 языков** с автоматическим определением языка браузера, тёмной и светлой темами и адаптивной вёрсткой для любых экранов.

## 📸 Скриншоты

<table>
  <tr>
    <td width="50%"><img src="docs/images/code-en.png" alt="Радар открытого кода"></td>
    <td width="50%"><img src="docs/images/status-en.png" alt="Живой статус"></td>
  </tr>
  <tr>
    <td align="center"><b>Радар открытого кода</b>: 214 категорий, рост звёзд за неделю</td>
    <td align="center"><b>Живой статус</b>: чем краулер занят прямо сейчас</td>
  </tr>
</table>

## 🚀 Быстрый старт

**Требования:** Linux или macOS с Docker 24+ и Docker Compose v2. Рекомендуется 2 ядра CPU и 4 ГБ ОЗУ.

### Установка одной командой (рекомендуется)

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
```

Установщик загружает LinkRadar в `~/linkradar`, генерирует случайные секреты, скачивает готовый мультиархитектурный образ (amd64 и arm64) и запускает всё. Если образ недоступен, сборка выполняется из исходников. Запустите его снова в любой момент для обновления; `.env` и данные сохраняются.

| Параметр | По умолчанию | Назначение |
| --- | --- | --- |
| `LINKRADAR_DIR` | `~/linkradar` | Каталог установки |
| `LR_HTTP_PORT` | `7373` | Веб-порт |
| `LINKRADAR_REF` | `main` | Ветка или тег для установки |
| `LINKRADAR_BUILD` | `0` | `1` = собрать из исходников |

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | LR_HTTP_PORT=80 bash
```

### Docker Compose (вручную)

```bash
git clone https://github.com/devin740/LinkRadar.git && cd LinkRadar
./scripts/init.sh        # создаёт .env со случайными секретами
docker compose up -d     # добавьте --build для сборки из исходников
```

Откройте `http://<server>:7373`. Панель администратора находится по адресу `/admin`. Первый вход: **admin / `LR_ADMIN_PASSWORD` (.env)**, после чего нужно сразу задать новый пароль.

<details>
<summary><b>Обновление, резервное копирование, удаление</b></summary>

```bash
cd ~/linkradar
docker compose pull && docker compose up -d                      # обновить
scripts/backup.sh                                                # резервная копия в backups/*.dump
scripts/restore.sh backups/linkradar-<time>.dump                 # восстановить на любой машине
docker compose down                                              # остановить (тома с данными сохраняются)
docker compose down -v                                           # удалить всё, включая данные
```

Резервные копии также можно создавать, скачивать и планировать в разделе **Админ → Резервные копии**.
</details>

## 🧭 Как это работает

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

Процессы **web** и **worker** используют один образ и одну базу данных PostgreSQL. Сбор выполняется в worker по собственному расписанию, независимо от того, посещает ли кто-то сайт. Подробнее: [Архитектура](docs/ARCHITECTURE.md) и [Эксплуатация](docs/OPERATIONS.md).

## 🤖 ИИ: MCP и API

Подключите LinkRadar к любому MCP-клиенту (Claude Desktop, Claude Code, Cursor и другие) через Streamable HTTP:

```json
{
  "mcpServers": {
    "linkradar": { "url": "http://<server>:7373/mcp" }
  }
}
```

Инструменты: `search_resources`, `get_resource`, `list_categories`, `search_sites`. Те же данные доступны в JSON:

```bash
curl "http://<server>:7373/api/v1/search?q=ubuntu&limit=10"
curl "http://<server>:7373/api/v1/resources/123"
curl "http://<server>:7373/api/v1/categories"
```

Доступ только для чтения с ограничением частоты для каждого клиента; в панели администратора можно потребовать токен доступа. Полное описание: страница `/ai` вашего экземпляра.

## ⚙️ Настройка

Большинство настроек находятся в **Админ → Настройки** и **Админ → Сбор** и применяются в течение 10 секунд без перезапуска: скорость и глубина обхода, стартовые адреса и исключения, живой поиск, проверка ссылок, прокси, показ контента для взрослых, название сайта, логотип, тема и другое. Параметры развёртывания задаются в `.env`:

| Переменная | Назначение |
| --- | --- |
| `LR_HTTP_PORT` / `LR_HTTP_BIND` | Публикуемый веб-порт и адрес привязки |
| `LR_PUBLIC_URL` | Публичный базовый URL (`https://` включает защищённые cookie) |
| `LR_TRUST_PROXY` | Доверять `X-Forwarded-For` за вашим собственным обратным прокси |
| `LR_FETCH_PROXY` | Исходящий прокси краулера, если сервер не может напрямую обращаться к источникам |
| `LR_BROWSER_URL` | Headless Chrome для страниц, отрисовываемых JavaScript (пусто = выключено) |
| `LR_IMAGE` | Запускаемый образ (по умолчанию `ghcr.io/devin740/linkradar:latest`) |
| `DATABASE_URL` | Использовать внешний PostgreSQL 16 вместо встроенного |

## 🛠️ Разработка

```bash
go test ./...                                              # модульные тесты
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/postgres?sslmode=disable go test ./...
                                                           # плюс интеграционные тесты PostgreSQL и сквозные тесты
DATABASE_URL=... go run ./cmd/linkradar migrate            # затем: web | worker
```

Один бинарный файл, несколько ролей: `linkradar web | worker | migrate | admin | check | observe | version`.

## 🤝 Участие

Issues и pull requests приветствуются, особенно новые поставщики ссылок, стартовые адреса, правила классификации, переводы и улучшения интерфейса. Перед pull request запустите `go vet ./...` и `go test ./...`.

Если LinkRadar оказался полезен, ⭐ поможет другим найти его.

<a href="https://star-history.com/#devin740/LinkRadar&Date"><img src="https://api.star-history.com/svg?repos=devin740/LinkRadar&type=Date" alt="Star history" width="600"></a>

## ⚖️ Отказ от ответственности

LinkRadar — инструмент индексации. Он лишь записывает ссылки, опубликованные на общедоступных страницах, и **не размещает, не хранит и не распространяет никаких файлов**. Работоспособность ссылки зависит от стороннего сервиса, где она размещена. Операторы несут ответственность за соблюдение законов своей юрисдикции и условий обходимых сайтов, а также за обработку запросов на удаление. По умолчанию краулер соблюдает robots.txt.

## 📄 Лицензия

[GNU Affero General Public License v3.0](LICENSE). Если вы предоставляете изменённый LinkRadar как сетевой сервис, вы обязаны сделать его исходный код доступным пользователям. Сторонние компоненты перечислены в [NOTICE.md](NOTICE.md).
