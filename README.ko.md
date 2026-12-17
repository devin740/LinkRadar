<div align="center">

<a href="https://linkradar.net"><img src="docs/images/banner.webp" alt="LinkRadar" width="100%"></a>

<h3>웹 리소스를 찾는 셀프 호스팅 웹 크롤러와 검색 엔진</h3>

<p>LinkRadar는 24시간 내내 웹을 탐색하며 클라우드 공유 링크, 마그넷 링크, ed2k, 직접 다운로드 링크, 오픈 소스 프로젝트와 웹사이트를 수집합니다.<br>중복 제거부터 분류, 링크 유효성 확인까지 자동으로 처리합니다. 온라인에서는 이번 검색에서 찾은 링크만 표시합니다. 인스턴스의 오프라인 상태가 확인되면 저장된 색인을 검색합니다.</p>

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · **한국어** · [Deutsch](README.de.md) · [Français](README.fr.md) · [Español](README.es.md) · [Русский](README.ru.md) · [Português](README.pt-BR.md)

<a href="https://github.com/devin740/LinkRadar/stargazers"><img src="https://img.shields.io/github/stars/devin740/LinkRadar?style=flat-square&logo=github&label=stars&color=ce2236" alt="stars"></a>
<a href="https://github.com/devin740/LinkRadar/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/devin740/LinkRadar/ci.yml?branch=main&style=flat-square&label=CI" alt="CI"></a>
<img src="https://img.shields.io/badge/version-v1.1.0-ce2236?style=flat-square" alt="version">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-242427?style=flat-square" alt="license"></a>
<img src="https://img.shields.io/badge/Go-1.25-242427?style=flat-square&logo=go&logoColor=white" alt="Go">
<img src="https://img.shields.io/badge/PostgreSQL-16-242427?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
<a href="https://github.com/devin740/LinkRadar/pkgs/container/linkradar"><img src="https://img.shields.io/badge/docker-amd64%20%7C%20arm64-242427?style=flat-square&logo=docker&logoColor=white" alt="Docker"></a>
<img src="https://img.shields.io/badge/MCP-ready-242427?style=flat-square" alt="MCP">

[**공식 사이트**](https://linkradar.net) · [**빠른 시작**](#-빠른-시작) · [**한눈에 보기**](#-한눈에-보기) · [**기능**](#-주요-기능) · [**AI와 API**](#-ai-연동-mcp와-api) · [**문서**](docs/ARCHITECTURE.md)

<p><strong>강력한 웹 크롤러 + 리소스 검색 엔진 + 자동 분석 및 정리</strong></p>

<img src="docs/images/home-en.png" alt="LinkRadar" width="100%">

</div>

> [!TIP]
> 명령어 한 줄로 크롤러를 실행하고 나만의 자료실을 만들어 보세요.
> ```bash
> curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
> ```

## ⚡ 한눈에 보기

**링크 하나에서 시작하는 나만의 자료실.** 검색어를 입력하기 전부터 크롤러는 자료를 찾고 있습니다. 공개 강좌 목록을 등록하면 LinkRadar가 링크를 따라가며 강의 영상과 교재, 예제 코드를 찾습니다. 여러 강의에서 같은 공유 폴더를 연결해도 한 번만 등록합니다. 다음 방문 때는 새로 올라온 자료도 찾아냅니다.

<table>
  <tr>
    <th width="33%">🕷️ 크롤링</th>
    <th width="33%">🧠 정리</th>
    <th width="33%">🔍 검색</th>
  </tr>
  <tr valign="top">
    <td>37570개 시드 URL에서 출발해 24시간 웹을 크롤링하고, 새 사이트를 스스로 발견하며, sitemap과 피드를 읽고, JavaScript 페이지를 렌더링하고, GitHub도 수집합니다.</td>
    <td>35개 이상 클라우드 드라이브, 마그넷, ed2k, 직접 다운로드 링크를 추출해 공유 ID로 중복 제거하고, 40개 이상 카테고리(코드는 214개)로 분류하며, 링크가 살아 있는지 확인합니다.</td>
    <td>로컬 색인 조회는 밀리초 단위로 처리됩니다. 온라인 검색 결과는 각 사이트가 응답하는 대로 나눠서 표시합니다. 네트워크 연결이 끊긴 것으로 확인되면 로컬 색인으로 전환합니다. 12개 언어의 웹 UI, MCP 서버, JSON API를 제공합니다.</td>
  </tr>
</table>

<div align="center">

시드 URL **37570** · 링크 제공자 **35+** · 카테고리 **40+** · 코드 카테고리 **214** · 언어 **12** · 설치 명령 **1**줄

</div>

**[검색 범위](docs/international-search/sources.md)** · 인터페이스는 12개 언어를 지원합니다. 영어, 일본어, 중국어는 로컬 모의 검색으로 테스트했습니다. 관리자의 수집 설정에서 검색 소스를 추가할 수 있습니다. 백그라운드 수집과 링크 인식은 따로 집계합니다. 인식된 링크도 아직 검증되지 않았을 수 있습니다.

## ✨ 주요 기능

### 🕷️ 잠들지 않는 크롤러

- [**DHT**](docs/DISCOVERY.md) · `LR_NATIVE_DHT=true` · 선택적으로 기본 DHT 수집을 켤 수 있습니다. 공개 노드에 접속 IP가 보입니다. 해시를 검증하고 파일 이름과 크기만 색인하며 파일 본문은 전송하지 않습니다.
- **쉬지 않는 웹 크롤러**: 특정 사이트에 묶이지 않습니다. 내장된 37570개 시드에서 출발해 새 사이트를 스스로 찾아내고, robots.txt와 사이트별 접근 간격을 지키며, sitemap과 RSS/Atom 피드를 읽고, 리소스가 많은 사이트일수록 더 깊고 자주 수집합니다.
- **모든 링크 유형**: 35개 이상의 클라우드 드라이브(Baidu, Quark, Aliyun, 115, 123, PikPak, OneDrive, Google Drive, MEGA, Dropbox 등), 마그넷(BTIH v1 / BTMH v2), ed2k, 일반 직접 다운로드(압축 파일, 설치 파일, ISO, APK, 전자책, 오디오·비디오, `thunder://`).
- **오픈소스 코드 레이더**: GitHub 공개 저장소를 지속적으로 수집(스타·날짜 구간을 나눠 1,000건 한도를 우회)하여 214개 카테고리·3단계 분류로 정리하고, 매일 스타를 기록해 이번 주 급상승 프로젝트를 보여 줍니다.
- **실시간 운영 화면**: 실시간 크롤링 콘솔, 48시간 추이, 소스별 상태, CPU·메모리·디스크·네트워크·데이터베이스 사용량. 공개 상태 페이지는 언제든 끌 수 있습니다.

### 🔍 언제나 최신인 검색 엔진

- **실시간 검색**. 키워드를 제출할 때마다 온라인 검색을 새로 시작하고 이번에 찾은 링크만 표시합니다. 새로 고침이나 페이지 이동은 재검색을 유발하지 않습니다. 공유 링크와 해시값은 로컬에서만 조회합니다. 오프라인 상태가 확인될 때만 키워드 검색을 로컬로 전환합니다.
- **정확한 중복 제거**: 플랫폼과 공유 ID로 링크를 식별하고, 마그넷은 16진수/Base32를 정규화하며, 여러 사이트의 같은 작품은 자동으로 병합합니다.
- **스마트 분류**: 데이터베이스 규칙, 제목 구조 특징(연도, 릴리스 사양, 시즌, 버전, 학년, 형식 등), 출처 사이트 단서를 결합해 10개 섹션·40개 이상 하위 분류로 정리하고, 장르·지역·연도 필터를 제공합니다. 규칙이 바뀌면 자동으로 재분류합니다.
- **웹사이트 디렉터리**: 크롤러가 방문한 모든 사이트의 소개를 읽어 20개 이상 카테고리로 자동 분류하므로, 큐레이션된 사이트 목록이 덤으로 생깁니다.
- **링크 상태 점검**: 주요 클라우드 드라이브의 유효성 검사를 내장하고, 직접 다운로드는 1바이트 Range 요청으로 확인합니다. 검사 실패만으로 링크를 삭제하지 않습니다.

### 🧩 수년간 운영할 수 있는 플랫폼

- **AI 네이티브**: Claude, Cursor 등 에이전트를 위한 MCP 서버와 읽기 전용 JSON API를 제공합니다.
- **프로덕션을 위한 설계**: Go 단일 바이너리, 저장소는 PostgreSQL 하나. SWR 페이지 캐시, gzip, 해시된 정적 자산, HTTP/SOCKS5 송신 프록시, 원클릭·정기 백업, 다중 인스턴스 데이터 공유.
- **12개 언어**: 브라우저 언어 자동 감지, 다크/라이트 테마, 휴대폰부터 대형 화면까지 반응형 레이아웃.

## 📸 스크린샷

<table>
  <tr>
    <td width="50%"><img src="docs/images/code-en.png" alt="오픈소스 코드 레이더"></td>
    <td width="50%"><img src="docs/images/status-en.png" alt="실시간 상태"></td>
  </tr>
  <tr>
    <td align="center"><b>오픈소스 코드 레이더</b>: 214개 카테고리, 이번 주 스타 증가</td>
    <td align="center"><b>실시간 상태</b>: 크롤러가 지금 하는 일</td>
  </tr>
</table>

## 🚀 빠른 시작

**요구 사항**: Linux 또는 macOS, Docker 24+ 및 Docker Compose v2. 2코어 CPU와 4 GB 메모리를 권장합니다.

### 한 줄 설치 (권장)

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
```

설치 스크립트는 LinkRadar를 `~/linkradar`에 내려받고, 무작위 비밀 값을 생성하고, 미리 빌드된 멀티 아키텍처 이미지(amd64 / arm64)를 받아 모든 서비스를 시작합니다. 이미지를 받을 수 없으면 소스에서 빌드합니다. 다시 실행하면 업그레이드되며 `.env`와 데이터는 유지됩니다.

| 옵션 | 기본값 | 설명 |
| --- | --- | --- |
| `LINKRADAR_DIR` | `~/linkradar` | 설치 디렉터리 |
| `LR_HTTP_PORT` | `7373` | 웹 포트 |
| `LINKRADAR_REF` | `main` | 설치할 브랜치 또는 태그 |
| `LINKRADAR_BUILD` | `0` | `1` = 소스에서 빌드 |

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | LR_HTTP_PORT=80 bash
```

### Docker Compose (수동)

```bash
git clone https://github.com/devin740/LinkRadar.git && cd LinkRadar
./scripts/init.sh        # 무작위 비밀 값이 담긴 .env 생성
docker compose up -d     # --build를 붙이면 소스에서 빌드
```

신뢰할 수 있는 네트워크에서 `http://<server>:7373`을 엽니다. 서버의 `.env` 파일에서 `LR_SETUP_TOKEN` 값을 입력하고 언어를 선택한 뒤 첫 관리자 계정을 만드세요. 기본 계정은 없습니다. 이후에는 `/admin`에서 로그인하세요. 기존 계정은 유지됩니다.

<details>
<summary><b>업그레이드, 백업, 제거</b></summary>

```bash
cd ~/linkradar
docker compose pull && docker compose up -d                      # 업그레이드
scripts/backup.sh                                                # backups/*.dump로 백업
scripts/restore.sh backups/linkradar-<time>.dump                 # 어느 머신에서나 복원
docker compose down                                              # 중지 (데이터 볼륨 유지)
docker compose down -v                                           # 데이터 포함 모두 삭제
```

**관리자 → 데이터 백업**에서도 백업 생성, 다운로드, 정기 백업을 설정할 수 있습니다.
</details>

## 🧭 동작 원리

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

**web**과 **worker** 두 프로세스가 하나의 이미지와 하나의 PostgreSQL 데이터베이스를 공유합니다. 수집은 worker가 자체 일정에 따라 실행하며, 사이트 방문 여부와 무관합니다. 자세한 내용은 [아키텍처](docs/ARCHITECTURE.md)와 [운영](docs/OPERATIONS.md)을 참고하세요.

## 🤖 AI 연동: MCP와 API

Streamable HTTP로 모든 MCP 클라이언트(Claude Desktop, Claude Code, Cursor 등)에 연결할 수 있습니다:

```json
{
  "mcpServers": {
    "linkradar": { "url": "http://<server>:7373/mcp" }
  }
}
```

도구: `search_resources`, `get_resource`, `list_categories`, `search_sites`. 같은 데이터를 JSON으로도 받을 수 있습니다:

```bash
curl "http://<server>:7373/api/v1/search?q=ubuntu&limit=10"
curl "http://<server>:7373/api/v1/resources/123"
curl "http://<server>:7373/api/v1/categories"
```

접근은 읽기 전용이며 클라이언트별로 속도가 제한되고, 관리자 페이지에서 액세스 토큰을 요구하도록 설정할 수 있습니다. 전체 설명은 인스턴스의 `/ai` 페이지를 참고하세요.

## ⚙️ 설정

대부분의 설정은 **관리자 → 시스템 설정**과 **관리자 → 수집 설정**에 있으며, 재시작 없이 10초 안에 반영됩니다: 크롤링 속도와 깊이, 시드와 제외, 실시간 검색, 링크 점검, 프록시, 성인 콘텐츠 표시, 사이트 이름, 로고, 테마 등. 배포 관련 옵션은 `.env`에 있습니다:

| 변수 | 용도 |
| --- | --- |
| `LR_HTTP_PORT` / `LR_HTTP_BIND` | 공개 웹 포트와 바인드 주소 |
| `LR_PUBLIC_URL` | 공개 기본 URL (`https://`이면 Secure 쿠키 활성화) |
| `LR_TRUST_PROXY` | 직접 운영하는 리버스 프록시 뒤에서 `X-Forwarded-For`를 신뢰 |
| `LR_FETCH_PROXY` | 서버가 소스에 직접 접속할 수 없을 때 크롤러용 송신 프록시 |
| `LR_BROWSER_URL` | JavaScript로 렌더링되는 페이지용 헤드리스 Chrome (비우면 끔) |
| `LR_IMAGE` | 실행할 이미지 (기본 `ghcr.io/devin740/linkradar:latest`) |
| `DATABASE_URL` | 내장 DB 대신 외부 PostgreSQL 16 사용 |

## 🛠️ 개발

```bash
go test ./...                                              # 단위 테스트
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/postgres?sslmode=disable go test ./...
                                                           # PostgreSQL 통합 및 E2E 테스트 포함
DATABASE_URL=... go run ./cmd/linkradar migrate            # 이어서: web | worker
```

하나의 바이너리, 여러 역할: `linkradar web | worker | migrate | admin | check | observe | version`.

## 🤝 기여하기

Issue와 Pull Request를 환영합니다. 특히 새로운 링크 제공자, 시드, 분류 규칙, 번역, UI 개선을 기다립니다. Pull Request 전에 `go vet ./...`와 `go test ./...`를 실행해 주세요.

LinkRadar가 유용했다면 ⭐ 하나로 더 많은 사람에게 알려 주세요.

<a href="https://star-history.com/#devin740/LinkRadar&Date"><img src="https://api.star-history.com/svg?repos=devin740/LinkRadar&type=Date" alt="Star history" width="600"></a>

## ⚖️ 면책 조항

LinkRadar는 색인 도구입니다. 공개 페이지에 게시된 링크만 기록하며 **어떤 파일도 호스팅·저장·배포하지 않습니다**. 링크의 작동 여부는 해당 링크를 보관하는 제3자 서비스에 달려 있습니다. 운영자는 관할 지역의 법률과 크롤링 대상 사이트의 약관을 준수하고 삭제 요청을 처리할 책임이 있습니다. 크롤러는 기본적으로 robots.txt를 따릅니다.

## 📄 라이선스

[GNU Affero General Public License v3.0](LICENSE). 수정한 LinkRadar를 네트워크 서비스로 운영하는 경우 사용자에게 소스 코드를 제공해야 합니다. 서드파티 구성 요소는 [NOTICE.md](NOTICE.md)를 참고하세요.
