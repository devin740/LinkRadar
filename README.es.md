<div align="center">

<a href="https://linkradar.net"><img src="docs/images/banner.webp" alt="LinkRadar" width="100%"></a>

<h3>Un rastreador web y un buscador de recursos alojados en tu propio servidor</h3>

<p>LinkRadar recorre la web las 24 horas en busca de archivos compartidos en la nube, enlaces magnet y ed2k, descargas directas, proyectos de código abierto y sitios web.<br>Elimina duplicados, clasifica los recursos y comprueba los enlaces automáticamente. En línea solo se muestran enlaces encontrados en la búsqueda actual. El índice local se consulta cuando se confirma que la instancia está sin conexión.</p>

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Deutsch](README.de.md) · [Français](README.fr.md) · **Español** · [Русский](README.ru.md) · [Português](README.pt-BR.md)

<a href="https://github.com/devin740/LinkRadar/stargazers"><img src="https://img.shields.io/github/stars/devin740/LinkRadar?style=flat-square&logo=github&label=stars&color=ce2236" alt="stars"></a>
<a href="https://github.com/devin740/LinkRadar/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/devin740/LinkRadar/ci.yml?branch=main&style=flat-square&label=CI" alt="CI"></a>
<img src="https://img.shields.io/badge/version-v1.1.0-ce2236?style=flat-square" alt="version">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-242427?style=flat-square" alt="license"></a>
<img src="https://img.shields.io/badge/Go-1.25-242427?style=flat-square&logo=go&logoColor=white" alt="Go">
<img src="https://img.shields.io/badge/PostgreSQL-16-242427?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
<a href="https://github.com/devin740/LinkRadar/pkgs/container/linkradar"><img src="https://img.shields.io/badge/docker-amd64%20%7C%20arm64-242427?style=flat-square&logo=docker&logoColor=white" alt="Docker"></a>
<img src="https://img.shields.io/badge/MCP-ready-242427?style=flat-square" alt="MCP">

[**Sitio web**](https://linkradar.net) · [**Inicio rápido**](#-inicio-rápido) · [**De un vistazo**](#-de-un-vistazo) · [**Funciones**](#-funciones) · [**IA y API**](#-ia-mcp-y-api) · [**Docs**](docs/ARCHITECTURE.md)

<p><strong>Rastreo web continuo + buscador de recursos + análisis y clasificación automáticos</strong></p>

<img src="docs/images/home-en.png" alt="LinkRadar" width="100%">

</div>

> [!TIP]
> Pon en marcha el rastreador con un solo comando y crea tu propia biblioteca.
> ```bash
> curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
> ```

## ⚡ De un vistazo

**De un solo enlace a tu propia biblioteca.** Antes de que empieces a buscar, LinkRadar ya está trabajando. Dale la dirección de un catálogo público de cursos y seguirá los enlaces hasta encontrar vídeos, apuntes y ejemplos de código. Si varias lecciones enlazan a la misma carpeta compartida, solo aparecerá una vez. En la siguiente visita, el rastreador detectará los materiales nuevos.

<table>
  <tr>
    <th width="33%">🕷️ Rastrear</th>
    <th width="33%">🧠 Organizar</th>
    <th width="33%">🔍 Buscar</th>
  </tr>
  <tr valign="top">
    <td>Rastrea la web abierta sin pausa desde 37570 URL semilla, descubre sitios nuevos por sí mismo, lee sitemaps y feeds, renderiza páginas JavaScript y recopila GitHub.</td>
    <td>Extrae enlaces de más de 35 nubes, magnet, ed2k y descargas directas, los deduplica por ID de compartición, los ordena en más de 40 categorías (214 para código) y comprueba que sigan funcionando.</td>
    <td>El índice local puede responder en milisegundos. Los resultados en línea aparecen a medida que responde cada fuente. Si se confirma que no hay conexión, LinkRadar pasa al índice local. Incluye una interfaz web en 12 idiomas, un servidor MCP y una API JSON.</td>
  </tr>
</table>

<div align="center">

**37570** URL semilla · **35+** proveedores de enlaces · **40+** categorías · **214** categorías de código · **12** idiomas · **1** comando para instalar

</div>

**[Cobertura de búsqueda](docs/international-search/sources.md)** · Hay 12 idiomas de interfaz. Las pruebas locales con ejemplos simulados cubren inglés, japonés y chino. Puedes activar fuentes adicionales en la configuración de recopilación. El rastreo en segundo plano y la detección de enlaces se miden por separado. Un enlace detectado puede estar sin verificar.

## ✨ Funciones

### 🕷️ Un rastreador que nunca duerme

- [**DHT**](docs/DISCOVERY.md) · `LR_NATIVE_DHT=true` · La búsqueda DHT opcional verifica el hash e indexa los nombres y tamaños de los archivos sin transferir su contenido. Los pares ven la IP pública del servidor.
- **Un rastreador web incansable** que no depende de ningún sitio concreto. Partiendo de 37570 semillas integradas, descubre sitios nuevos por sí mismo, respeta robots.txt y el intervalo de acceso de cada sitio, lee sitemaps y feeds RSS/Atom, y rastrea con más profundidad y frecuencia los sitios productivos.
- **Todos los tipos de enlace**: más de 35 nubes (Baidu, Quark, Aliyun, 115, 123, PikPak, OneDrive, Google Drive, MEGA, Dropbox y más), magnet (BTIH v1 y v2), ed2k y descargas directas comunes (archivos comprimidos, instaladores, ISO, APK, libros electrónicos, audio y vídeo, `thunder://`).
- **Radar de código abierto**: recopila de forma continua repositorios públicos de GitHub (en ventanas de estrellas y fechas para superar el límite de 1.000 resultados), los organiza en una taxonomía de 3 niveles con 214 categorías y registra las estrellas a diario para mostrar las tendencias de la semana.
- **Operación en tiempo real**: consola de rastreo en vivo, actividad de 48 horas, estado de cada fuente y uso de CPU, memoria, disco, red y base de datos, en una página de estado pública que se puede desactivar.

### 🔍 Un buscador siempre al día

- **Búsqueda en vivo.** Cada consulta por palabras clave inicia una nueva búsqueda en línea y solo muestra los enlaces encontrados en esa búsqueda. Actualizar la página o cambiar de página no repite la consulta. Los enlaces compartidos y los hashes se consultan solo en local. La búsqueda por palabras clave usa el índice local únicamente si se confirma la pérdida de conexión.
- **Deduplicación precisa**: los enlaces se identifican por plataforma e ID de compartición, los hashes magnet (hex y Base32) se normalizan y la misma obra de distintos sitios se fusiona.
- **Clasificación inteligente**: reglas en base de datos, rasgos estructurales del título (año, especificaciones del release, temporadas, versiones, cursos escolares, formatos) y pistas del sitio de origen lo ordenan todo en 10 secciones y más de 40 subcategorías, con filtros por género, región y año. Los cambios de reglas reclasifican automáticamente.
- **Directorio de sitios**: cada sitio que alcanza el rastreador se describe y clasifica (más de 20 categorías); un directorio web curado, sin esfuerzo.
- **Salud de los enlaces**: comprobaciones integradas para las principales nubes y solicitudes Range de un byte para descargas directas. Nunca se borra un enlace solo porque falló una comprobación.

### 🧩 Una plataforma hecha para durar

- **Nativo para IA**: un servidor MCP para Claude, Cursor y otros agentes, además de una API JSON de solo lectura.
- **Listo para producción**: un único binario Go, PostgreSQL como único almacenamiento, caché de páginas SWR, gzip, recursos estáticos con hash, proxy de salida HTTP/SOCKS5, copias de seguridad con un clic y programadas, federación entre instancias.
- **12 idiomas** con detección automática del idioma del navegador, temas oscuro y claro y diseño adaptable a cualquier pantalla.

## 📸 Capturas

<table>
  <tr>
    <td width="50%"><img src="docs/images/code-en.png" alt="Radar de código abierto"></td>
    <td width="50%"><img src="docs/images/status-en.png" alt="Estado en vivo"></td>
  </tr>
  <tr>
    <td align="center"><b>Radar de código abierto</b>: 214 categorías, estrellas de la semana</td>
    <td align="center"><b>Estado en vivo</b>: qué está haciendo el rastreador ahora mismo</td>
  </tr>
</table>

## 🚀 Inicio rápido

**Requisitos:** Linux o macOS con Docker 24+ y Docker Compose v2. Se recomiendan 2 núcleos de CPU y 4 GB de RAM.

### Instalación en una línea (recomendada)

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
```

El instalador descarga LinkRadar en `~/linkradar`, genera secretos aleatorios, obtiene la imagen multiarquitectura precompilada (amd64 y arm64) y lo arranca todo. Si la imagen no está disponible, compila desde el código fuente. Vuelve a ejecutarlo cuando quieras para actualizar; tu `.env` y tus datos se conservan.

| Opción | Predeterminado | Significado |
| --- | --- | --- |
| `LINKRADAR_DIR` | `~/linkradar` | Directorio de instalación |
| `LR_HTTP_PORT` | `7373` | Puerto web |
| `LINKRADAR_REF` | `main` | Rama o tag a instalar |
| `LINKRADAR_BUILD` | `0` | `1` = compilar desde el código fuente |

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | LR_HTTP_PORT=80 bash
```

### Docker Compose (manual)

```bash
git clone https://github.com/devin740/LinkRadar.git && cd LinkRadar
./scripts/init.sh        # crea .env con secretos aleatorios
docker compose up -d     # añade --build para compilar desde el código fuente
```

Abre `http://<server>:7373` en una red de confianza. Introduce `LR_SETUP_TOKEN` del archivo `.env` del servidor, elige el idioma y crea la primera cuenta de administración. No hay credenciales predeterminadas. Accede desde `/admin`. Las cuentas existentes se conservan.

<details>
<summary><b>Actualizar, respaldar, desinstalar</b></summary>

```bash
cd ~/linkradar
docker compose pull && docker compose up -d                      # actualizar
scripts/backup.sh                                                # copia de seguridad en backups/*.dump
scripts/restore.sh backups/linkradar-<time>.dump                 # restaurar en cualquier máquina
docker compose down                                              # detener (se conservan los volúmenes de datos)
docker compose down -v                                           # eliminarlo todo, datos incluidos
```

También puedes crear, descargar y programar copias de seguridad desde **Admin → Copias de seguridad**.
</details>

## 🧭 Cómo funciona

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

Los procesos **web** y **worker** comparten una imagen y una base de datos PostgreSQL. La recopilación se ejecuta en el worker con su propio calendario, haya o no visitas al sitio. Consulta [Arquitectura](docs/ARCHITECTURE.md) y [Operación](docs/OPERATIONS.md).

## 🤖 IA: MCP y API

Conecta LinkRadar a cualquier cliente MCP (Claude Desktop, Claude Code, Cursor y otros) mediante Streamable HTTP:

```json
{
  "mcpServers": {
    "linkradar": { "url": "http://<server>:7373/mcp" }
  }
}
```

Herramientas: `search_resources`, `get_resource`, `list_categories`, `search_sites`. Los mismos datos están disponibles en JSON:

```bash
curl "http://<server>:7373/api/v1/search?q=ubuntu&limit=10"
curl "http://<server>:7373/api/v1/resources/123"
curl "http://<server>:7373/api/v1/categories"
```

El acceso es de solo lectura y con límite por cliente; desde el panel puede exigirse un token de acceso. Referencia completa: `/ai` en tu instancia.

## ⚙️ Configuración

La mayoría de los ajustes están en **Admin → Ajustes** y **Admin → Recopilación** y se aplican en menos de 10 segundos, sin reiniciar: velocidad y profundidad de rastreo, semillas y exclusiones, búsqueda en vivo, comprobación de enlaces, proxy, visibilidad del contenido para adultos, nombre del sitio, logotipo, tema y más. Las opciones de despliegue están en `.env`:

| Variable | Propósito |
| --- | --- |
| `LR_HTTP_PORT` / `LR_HTTP_BIND` | Puerto web publicado y dirección de escucha |
| `LR_PUBLIC_URL` | URL base pública (`https://` activa cookies seguras) |
| `LR_TRUST_PROXY` | Confiar en `X-Forwarded-For` detrás de tu propio proxy inverso |
| `LR_FETCH_PROXY` | Proxy de salida del rastreador cuando el servidor no llega directamente a las fuentes |
| `LR_BROWSER_URL` | Chrome headless para páginas renderizadas con JavaScript (vacío = desactivado) |
| `LR_IMAGE` | Imagen a ejecutar (por defecto `ghcr.io/devin740/linkradar:latest`) |
| `DATABASE_URL` | Usar un PostgreSQL 16 externo en lugar del incluido |

## 🛠️ Desarrollo

```bash
go test ./...                                              # pruebas unitarias
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/postgres?sslmode=disable go test ./...
                                                           # más pruebas de integración con PostgreSQL y de extremo a extremo
DATABASE_URL=... go run ./cmd/linkradar migrate            # después: web | worker
```

Un binario, varios roles: `linkradar web | worker | migrate | admin | check | observe | version`.

## 🤝 Contribuir

Se agradecen issues y pull requests, sobre todo nuevos proveedores de enlaces, semillas, reglas de clasificación, traducciones y mejoras de la interfaz. Ejecuta `go vet ./...` y `go test ./...` antes de abrir una pull request.

Si LinkRadar te resulta útil, una ⭐ ayuda a que más gente lo encuentre.

<a href="https://star-history.com/#devin740/LinkRadar&Date"><img src="https://api.star-history.com/svg?repos=devin740/LinkRadar&type=Date" alt="Star history" width="600"></a>

## ⚖️ Aviso legal

LinkRadar es una herramienta de indexación. Solo registra enlaces que aparecen en páginas públicas y **no aloja, almacena ni distribuye ningún archivo**. Que un enlace funcione depende del servicio de terceros que lo aloja. Los operadores son responsables de cumplir las leyes de su jurisdicción y las condiciones de los sitios rastreados, y de atender las solicitudes de retirada. El rastreador respeta robots.txt por defecto.

## 📄 Licencia

[GNU Affero General Public License v3.0](LICENSE). Si ofreces una versión modificada de LinkRadar como servicio de red, debes poner su código fuente a disposición de sus usuarios. Los componentes de terceros figuran en [NOTICE.md](NOTICE.md).
