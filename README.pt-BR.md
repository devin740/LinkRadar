<div align="center">

<a href="https://linkradar.net"><img src="docs/images/banner.webp" alt="LinkRadar" width="100%"></a>

<h3>Rastreador web e mecanismo de busca de recursos no seu próprio servidor</h3>

<p>O LinkRadar percorre a web 24 horas por dia em busca de arquivos compartilhados na nuvem, links magnet e ed2k, downloads diretos, projetos de código aberto e sites.<br>Ele remove duplicatas, classifica os recursos e verifica os links automaticamente. Quando há conexão, o LinkRadar mostra apenas os links encontrados na busca atual. Ele usa o índice salvo quando confirma que a instância está offline.</p>

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Deutsch](README.de.md) · [Français](README.fr.md) · [Español](README.es.md) · [Русский](README.ru.md) · **Português**

<a href="https://github.com/devin740/LinkRadar/stargazers"><img src="https://img.shields.io/github/stars/devin740/LinkRadar?style=flat-square&logo=github&label=stars&color=ce2236" alt="stars"></a>
<a href="https://github.com/devin740/LinkRadar/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/devin740/LinkRadar/ci.yml?branch=main&style=flat-square&label=CI" alt="CI"></a>
<img src="https://img.shields.io/badge/version-v1.1.0-ce2236?style=flat-square" alt="version">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-242427?style=flat-square" alt="license"></a>
<img src="https://img.shields.io/badge/Go-1.25-242427?style=flat-square&logo=go&logoColor=white" alt="Go">
<img src="https://img.shields.io/badge/PostgreSQL-16-242427?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
<a href="https://github.com/devin740/LinkRadar/pkgs/container/linkradar"><img src="https://img.shields.io/badge/docker-amd64%20%7C%20arm64-242427?style=flat-square&logo=docker&logoColor=white" alt="Docker"></a>
<img src="https://img.shields.io/badge/MCP-ready-242427?style=flat-square" alt="MCP">

[**Site oficial**](https://linkradar.net) · [**Início rápido**](#-início-rápido) · [**Em resumo**](#-em-resumo) · [**Recursos**](#-recursos) · [**IA e API**](#-ia-mcp-e-api) · [**Docs**](docs/ARCHITECTURE.md)

<p><strong>Rastreamento contínuo da web + busca de recursos + análise e organização automáticas</strong></p>

<img src="docs/images/home-en.png" alt="LinkRadar" width="100%">

</div>

> [!TIP]
> Inicie o rastreador com um único comando e monte sua própria biblioteca.
> ```bash
> curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
> ```

## ⚡ Em resumo

**De um único link à sua própria biblioteca.** Antes mesmo de você pesquisar, o LinkRadar já está procurando. Indique um catálogo público de cursos e ele seguirá os links até encontrar videoaulas, apostilas e exemplos de código. Se várias aulas indicarem a mesma pasta compartilhada, ela aparecerá uma única vez. Na próxima visita, o rastreador encontrará os materiais novos.

<table>
  <tr>
    <th width="33%">🕷️ Rastrear</th>
    <th width="33%">🧠 Organizar</th>
    <th width="33%">🔍 Buscar</th>
  </tr>
  <tr valign="top">
    <td>Rastreia a web aberta sem parar a partir de 37570 URLs semente, descobre novos sites sozinho, lê sitemaps e feeds, renderiza páginas JavaScript e coleta o GitHub.</td>
    <td>Extrai links de mais de 35 nuvens, magnet, ed2k e downloads diretos, deduplica por ID de compartilhamento, organiza em mais de 40 categorias (214 para código) e verifica se ainda funcionam.</td>
    <td>O índice local pode responder em milissegundos. Na busca online, os resultados aparecem à medida que as fontes respondem. Se a falta de conexão for confirmada, o LinkRadar passa a usar o índice local. Inclui interface web em 12 idiomas, servidor MCP e API JSON.</td>
  </tr>
</table>

<div align="center">

**37570** URLs semente · **35+** provedores de links · **40+** categorias · **214** categorias de código · **12** idiomas · **1** comando para instalar

</div>

**[Cobertura da busca](docs/international-search/sources.md)** · A interface está disponível em 12 idiomas. Os testes locais com dados simulados abrangem inglês, japonês e chinês. Ative fontes opcionais nas configurações de coleta. A coleta em segundo plano e a identificação de links são medidas separadamente. Um link identificado pode ainda não ter sido verificado.

## ✨ Recursos

### 🕷️ Um rastreador que nunca dorme

- [**DHT**](docs/DISCOVERY.md) · `LR_NATIVE_DHT=true` · A coleta DHT opcional verifica o hash e indexa nomes e tamanhos dos arquivos sem transferir seu conteúdo. Os pares veem o IP público do servidor.
- **Um rastreador web incansável**, sem depender de nenhum site específico. A partir de 37570 sementes embutidas, descobre novos sites sozinho, respeita o robots.txt e o intervalo de acesso de cada site, lê sitemaps e feeds RSS/Atom, e rastreia com mais profundidade e frequência os sites produtivos.
- **Todos os tipos de link**: mais de 35 nuvens (Baidu, Quark, Aliyun, 115, 123, PikPak, OneDrive, Google Drive, MEGA, Dropbox e outras), magnet (BTIH v1 e v2), ed2k e downloads diretos comuns (arquivos compactados, instaladores, ISOs, APKs, e-books, áudio e vídeo, `thunder://`).
- **Radar de código aberto**: coleta continuamente repositórios públicos do GitHub (em janelas de estrelas e datas para superar o limite de 1.000 resultados), organiza-os em uma taxonomia de 3 níveis com 214 categorias e acompanha as estrelas diariamente para mostrar as tendências da semana.
- **Operação em tempo real**: console de rastreamento ao vivo, atividade de 48 horas, saúde de cada fonte e uso de CPU, memória, disco, rede e banco de dados, em uma página de status pública que pode ser desativada.

### 🔍 Um buscador sempre atualizado

- **Busca em tempo real.** Cada envio de palavras-chave inicia uma nova busca online e exibe apenas os links encontrados nessa consulta. Atualizar a página ou navegar entre páginas não repete a busca. Links de compartilhamento e hashes são consultados apenas localmente. A busca por palavras-chave só usa o índice local quando a falta de conexão é confirmada.
- **Deduplicação precisa**: links identificados por plataforma e ID de compartilhamento, hashes magnet (hex e Base32) normalizados, e a mesma obra vinda de sites diferentes é mesclada.
- **Classificação inteligente**: regras no banco de dados, características estruturais dos títulos (ano, especificações do release, temporadas, versões, séries escolares, formatos) e indícios do site de origem organizam tudo em 10 seções e mais de 40 subcategorias, com filtros por gênero, região e ano. Mudanças nas regras reclassificam automaticamente.
- **Diretório de sites**: cada site alcançado pelo rastreador é descrito e classificado (mais de 20 categorias); um diretório web curado, de brinde.
- **Saúde dos links**: verificações embutidas para as principais nuvens e requisições Range de um byte para downloads diretos. Nenhum link é apagado só porque uma verificação falhou.

### 🧩 Uma plataforma feita para durar

- **Nativo para IA**: um servidor MCP para Claude, Cursor e outros agentes, além de uma API JSON somente leitura.
- **Pronto para produção**: um único binário Go, PostgreSQL como único armazenamento, cache de páginas SWR, gzip, arquivos estáticos com hash, proxy de saída HTTP/SOCKS5, backups com um clique e agendados, federação entre instâncias.
- **12 idiomas** com detecção automática do idioma do navegador, temas escuro e claro e layout responsivo para qualquer tela.

## 📸 Capturas de tela

<table>
  <tr>
    <td width="50%"><img src="docs/images/code-en.png" alt="Radar de código aberto"></td>
    <td width="50%"><img src="docs/images/status-en.png" alt="Status ao vivo"></td>
  </tr>
  <tr>
    <td align="center"><b>Radar de código aberto</b>: 214 categorias, estrelas da semana</td>
    <td align="center"><b>Status ao vivo</b>: o que o rastreador está fazendo agora</td>
  </tr>
</table>

## 🚀 Início rápido

**Requisitos:** Linux ou macOS com Docker 24+ e Docker Compose v2. Recomendam-se 2 núcleos de CPU e 4 GB de RAM.

### Instalação em uma linha (recomendada)

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
```

O instalador baixa o LinkRadar em `~/linkradar`, gera segredos aleatórios, obtém a imagem multiarquitetura pré-compilada (amd64 e arm64) e inicia tudo. Se a imagem não estiver disponível, compila a partir do código-fonte. Execute-o novamente a qualquer momento para atualizar; seu `.env` e seus dados são mantidos.

| Opção | Padrão | Significado |
| --- | --- | --- |
| `LINKRADAR_DIR` | `~/linkradar` | Diretório de instalação |
| `LR_HTTP_PORT` | `7373` | Porta web |
| `LINKRADAR_REF` | `main` | Branch ou tag a instalar |
| `LINKRADAR_BUILD` | `0` | `1` = compilar a partir do código-fonte |

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | LR_HTTP_PORT=80 bash
```

### Docker Compose (manual)

```bash
git clone https://github.com/devin740/LinkRadar.git && cd LinkRadar
./scripts/init.sh        # cria o .env com segredos aleatórios
docker compose up -d     # adicione --build para compilar a partir do código-fonte
```

Abra `http://<server>:7373` em uma rede confiável. Insira o `LR_SETUP_TOKEN` do arquivo `.env` do servidor, escolha o idioma e crie a primeira conta de administrador. Não há credenciais padrão. Entre em `/admin`. As contas existentes são preservadas.

<details>
<summary><b>Atualizar, fazer backup, desinstalar</b></summary>

```bash
cd ~/linkradar
docker compose pull && docker compose up -d                      # atualizar
scripts/backup.sh                                                # backup em backups/*.dump
scripts/restore.sh backups/linkradar-<time>.dump                 # restaurar em qualquer máquina
docker compose down                                              # parar (os volumes de dados são mantidos)
docker compose down -v                                           # remover tudo, inclusive os dados
```

Backups também podem ser criados, baixados e agendados em **Admin → Backups**.
</details>

## 🧭 Como funciona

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

Os processos **web** e **worker** compartilham uma imagem e um banco PostgreSQL. A coleta roda no worker com agenda própria, haja ou não visitas ao site. Veja [Arquitetura](docs/ARCHITECTURE.md) e [Operação](docs/OPERATIONS.md).

## 🤖 IA: MCP e API

Conecte o LinkRadar a qualquer cliente MCP (Claude Desktop, Claude Code, Cursor e outros) via Streamable HTTP:

```json
{
  "mcpServers": {
    "linkradar": { "url": "http://<server>:7373/mcp" }
  }
}
```

Ferramentas: `search_resources`, `get_resource`, `list_categories`, `search_sites`. Os mesmos dados estão disponíveis em JSON:

```bash
curl "http://<server>:7373/api/v1/search?q=ubuntu&limit=10"
curl "http://<server>:7373/api/v1/resources/123"
curl "http://<server>:7373/api/v1/categories"
```

O acesso é somente leitura e limitado por cliente; um token de acesso pode ser exigido no painel. Referência completa: `/ai` na sua instância.

## ⚙️ Configuração

A maioria das configurações fica em **Admin → Configurações** e **Admin → Coleta** e vale em até 10 segundos, sem reiniciar: velocidade e profundidade do rastreamento, sementes e exclusões, busca ao vivo, verificação de links, proxy, exibição de conteúdo adulto, nome do site, logotipo, tema e mais. As opções de implantação ficam no `.env`:

| Variável | Finalidade |
| --- | --- |
| `LR_HTTP_PORT` / `LR_HTTP_BIND` | Porta web publicada e endereço de escuta |
| `LR_PUBLIC_URL` | URL base pública (`https://` ativa cookies seguros) |
| `LR_TRUST_PROXY` | Confiar em `X-Forwarded-For` atrás do seu próprio proxy reverso |
| `LR_FETCH_PROXY` | Proxy de saída do rastreador quando o servidor não alcança as fontes diretamente |
| `LR_BROWSER_URL` | Chrome headless para páginas renderizadas por JavaScript (vazio = desligado) |
| `LR_IMAGE` | Imagem a executar (padrão `ghcr.io/devin740/linkradar:latest`) |
| `DATABASE_URL` | Usar um PostgreSQL 16 externo no lugar do incluído |

## 🛠️ Desenvolvimento

```bash
go test ./...                                              # testes unitários
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/postgres?sslmode=disable go test ./...
                                                           # mais testes de integração com PostgreSQL e de ponta a ponta
DATABASE_URL=... go run ./cmd/linkradar migrate            # depois: web | worker
```

Um binário, vários papéis: `linkradar web | worker | migrate | admin | check | observe | version`.

## 🤝 Contribuindo

Issues e pull requests são bem-vindos, especialmente novos provedores de links, sementes, regras de classificação, traduções e melhorias de interface. Rode `go vet ./...` e `go test ./...` antes de abrir um pull request.

Se o LinkRadar for útil para você, uma ⭐ ajuda mais pessoas a encontrá-lo.

<a href="https://star-history.com/#devin740/LinkRadar&Date"><img src="https://api.star-history.com/svg?repos=devin740/LinkRadar&type=Date" alt="Star history" width="600"></a>

## ⚖️ Aviso legal

O LinkRadar é uma ferramenta de indexação. Ele registra apenas links que aparecem em páginas públicas e **não hospeda, armazena nem distribui nenhum arquivo**. Se um link funciona depende do serviço de terceiros que o hospeda. Os operadores são responsáveis por cumprir as leis de sua jurisdição e os termos dos sites rastreados, e por atender pedidos de remoção. O rastreador respeita o robots.txt por padrão.

## 📄 Licença

[GNU Affero General Public License v3.0](LICENSE). Se você oferecer uma versão modificada do LinkRadar como serviço de rede, deve disponibilizar o código-fonte aos usuários. Componentes de terceiros estão listados em [NOTICE.md](NOTICE.md).
