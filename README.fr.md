<div align="center">

<a href="https://linkradar.net"><img src="docs/images/banner.webp" alt="LinkRadar" width="100%"></a>

<h3>Un robot d’exploration et un moteur de recherche auto-hébergés pour les ressources du Web</h3>

<p>LinkRadar parcourt le Web 24 h/24 à la recherche de partages cloud, de liens magnet et ed2k, de téléchargements directs, de projets open source et de sites web.<br>Il élimine les doublons, classe les ressources et vérifie les liens automatiquement. En ligne, seuls les liens trouvés lors de la recherche en cours sont affichés. L’index local prend le relais une fois la déconnexion de l’instance confirmée.</p>

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja.md) · [한국어](README.ko.md) · [Deutsch](README.de.md) · **Français** · [Español](README.es.md) · [Русский](README.ru.md) · [Português](README.pt-BR.md)

<a href="https://github.com/devin740/LinkRadar/stargazers"><img src="https://img.shields.io/github/stars/devin740/LinkRadar?style=flat-square&logo=github&label=stars&color=ce2236" alt="stars"></a>
<a href="https://github.com/devin740/LinkRadar/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/devin740/LinkRadar/ci.yml?branch=main&style=flat-square&label=CI" alt="CI"></a>
<img src="https://img.shields.io/badge/version-v1.1.0-ce2236?style=flat-square" alt="version">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-242427?style=flat-square" alt="license"></a>
<img src="https://img.shields.io/badge/Go-1.25-242427?style=flat-square&logo=go&logoColor=white" alt="Go">
<img src="https://img.shields.io/badge/PostgreSQL-16-242427?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
<a href="https://github.com/devin740/LinkRadar/pkgs/container/linkradar"><img src="https://img.shields.io/badge/docker-amd64%20%7C%20arm64-242427?style=flat-square&logo=docker&logoColor=white" alt="Docker"></a>
<img src="https://img.shields.io/badge/MCP-ready-242427?style=flat-square" alt="MCP">

[**Site officiel**](https://linkradar.net) · [**Démarrage rapide**](#-démarrage-rapide) · [**En bref**](#-en-bref) · [**Fonctionnalités**](#-fonctionnalités) · [**IA & API**](#-ia--mcp--api) · [**Docs**](docs/ARCHITECTURE.md)

<p><strong>Exploration web en continu + moteur de recherche + analyse et classement automatiques</strong></p>

<img src="docs/images/home-en.png" alt="LinkRadar" width="100%">

</div>

> [!TIP]
> Une commande suffit pour lancer le robot et créer votre propre bibliothèque.
> ```bash
> curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
> ```

## ⚡ En bref

**D’un simple lien à toute une bibliothèque.** Avant même votre première recherche, LinkRadar est déjà à l’œuvre. Donnez-lui l’adresse d’un catalogue de cours public. Il suit les liens vers les vidéos, les supports de cours et les exemples de code. Un dossier partagé cité dans plusieurs leçons n’apparaît qu’une fois. À chaque nouvelle visite, le robot repère les ajouts.

<table>
  <tr>
    <th width="33%">🕷️ Explorer</th>
    <th width="33%">🧠 Organiser</th>
    <th width="33%">🔍 Rechercher</th>
  </tr>
  <tr valign="top">
    <td>Explore le web ouvert en continu à partir de 37570 URL de départ, découvre seul de nouveaux sites, lit sitemaps et flux, rend les pages JavaScript et récolte GitHub.</td>
    <td>Extrait les liens de plus de 35 stockages cloud, magnet, ed2k et téléchargements directs, les dédoublonne par identifiant de partage, les classe en plus de 40 catégories (214 pour le code) et vérifie qu’ils fonctionnent encore.</td>
    <td>L’index local peut répondre en quelques millisecondes. En ligne, les résultats s’affichent au fil des réponses des sources. En cas de coupure confirmée, LinkRadar passe à l’index local. Interface en 12 langues, serveur MCP et API JSON.</td>
  </tr>
</table>

<div align="center">

**37570** URL de départ · **35+** fournisseurs de liens · **40+** catégories · **214** catégories de code · **12** langues · **1** commande pour installer

</div>

**[Couverture des recherches](docs/international-search/sources.md)** · L’interface existe en 12 langues. Les tests locaux sur données simulées couvrent l’anglais, le japonais et le chinois. Activez les sources facultatives dans les paramètres de collecte. La collecte en arrière-plan et la détection des liens sont comptées séparément. Un lien détecté peut rester à vérifier.

## ✨ Fonctionnalités

### 🕷️ Un crawler qui ne dort jamais

- [**DHT**](docs/DISCOVERY.md) · `LR_NATIVE_DHT=true` · La collecte DHT facultative vérifie le hachage et indexe les noms et tailles des fichiers sans transférer leur contenu. Les pairs voient votre adresse IP publique.
- **Un crawler infatigable**, lié à aucun site en particulier. À partir de 37570 graines intégrées, il découvre seul de nouveaux sites, respecte robots.txt et l’intervalle d’accès de chaque site, lit les sitemaps et les flux RSS/Atom, et explore plus souvent et plus profondément les sites productifs.
- **Tous les types de liens** : plus de 35 stockages cloud (Baidu, Quark, Aliyun, 115, 123, PikPak, OneDrive, Google Drive, MEGA, Dropbox, etc.), magnet (BTIH v1 et v2), ed2k et téléchargements directs ordinaires (archives, installateurs, ISO, APK, livres numériques, audio et vidéo, `thunder://`).
- **Radar du code open source** : collecte en continu les dépôts publics GitHub (par tranches d’étoiles et de dates pour dépasser la limite de 1 000 résultats), les range dans une taxonomie à 3 niveaux et 214 catégories, et suit les étoiles chaque jour pour révéler les tendances de la semaine.
- **Supervision en temps réel** : console d’exploration en direct, activité sur 48 heures, état de chaque source, utilisation CPU, mémoire, disque, réseau et base de données, sur une page d’état publique désactivable.

### 🔍 Un moteur de recherche toujours à jour

- **Recherche en temps réel.** Chaque recherche par mots-clés interroge à nouveau les sources en ligne et n’affiche que les liens trouvés cette fois-ci. Actualiser la page ou changer de page ne relance pas la recherche. Les liens de partage et les empreintes sont recherchés uniquement en local. La recherche par mots-clés bascule sur l’index local uniquement si la coupure est confirmée.
- **Dédoublonnage précis** : les liens sont identifiés par plateforme et identifiant de partage, les hachages magnet (hex et Base32) normalisés, et une même œuvre trouvée sur plusieurs sites est fusionnée.
- **Classification intelligente** : règles en base, caractéristiques structurelles des titres (année, spécifications de release, saisons, versions, niveaux scolaires, formats) et indices du site source répartissent tout en 10 sections et plus de 40 sous-catégories, avec filtres par genre, région et année. Toute modification des règles déclenche une reclassification automatique.
- **Annuaire de sites** : chaque site atteint par le crawler est décrit et classé (plus de 20 catégories) ; un annuaire web soigné, offert.
- **Santé des liens** : vérifications intégrées pour les principaux stockages cloud et requêtes Range d’un octet pour les téléchargements directs. Un lien n’est jamais supprimé à cause d’un simple échec de vérification.

### 🧩 Une plateforme taillée pour durer

- **Pensé pour l’IA** : un serveur MCP pour Claude, Cursor et d’autres agents, plus une API JSON en lecture seule.
- **Prêt pour la production** : un seul binaire Go, PostgreSQL comme unique stockage, cache de pages SWR, gzip, ressources statiques hachées, proxy sortant HTTP/SOCKS5, sauvegardes en un clic et planifiées, fédération multi-instances.
- **12 langues** avec détection automatique de la langue du navigateur, thèmes sombre et clair, et mise en page adaptée à tous les écrans.

## 📸 Captures d’écran

<table>
  <tr>
    <td width="50%"><img src="docs/images/code-en.png" alt="Radar du code open source"></td>
    <td width="50%"><img src="docs/images/status-en.png" alt="État en direct"></td>
  </tr>
  <tr>
    <td align="center"><b>Radar du code open source</b> : 214 catégories, étoiles de la semaine</td>
    <td align="center"><b>État en direct</b> : ce que fait le crawler en ce moment</td>
  </tr>
</table>

## 🚀 Démarrage rapide

**Prérequis :** Linux ou macOS avec Docker 24+ et Docker Compose v2. 2 cœurs CPU et 4 Go de RAM recommandés.

### Installation en une ligne (recommandée)

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
```

Le script télécharge LinkRadar dans `~/linkradar`, génère des secrets aléatoires, récupère l’image multi-architecture précompilée (amd64 et arm64) et démarre l’ensemble. Si l’image est indisponible, il compile depuis les sources. Relancez-le à tout moment pour mettre à jour ; votre `.env` et vos données sont conservés.

| Option | Défaut | Signification |
| --- | --- | --- |
| `LINKRADAR_DIR` | `~/linkradar` | Répertoire d’installation |
| `LR_HTTP_PORT` | `7373` | Port web |
| `LINKRADAR_REF` | `main` | Branche ou tag à installer |
| `LINKRADAR_BUILD` | `0` | `1` = compiler depuis les sources |

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | LR_HTTP_PORT=80 bash
```

### Docker Compose (manuel)

```bash
git clone https://github.com/devin740/LinkRadar.git && cd LinkRadar
./scripts/init.sh        # crée .env avec des secrets aléatoires
docker compose up -d     # ajoutez --build pour compiler depuis les sources
```

Ouvrez `http://<server>:7373` sur un réseau de confiance. Saisissez `LR_SETUP_TOKEN` du fichier `.env` du serveur, choisissez la langue et créez le premier compte administrateur. Aucun identifiant par défaut. Connectez-vous via `/admin`. Les comptes existants sont conservés.

<details>
<summary><b>Mettre à jour, sauvegarder, désinstaller</b></summary>

```bash
cd ~/linkradar
docker compose pull && docker compose up -d                      # mettre à jour
scripts/backup.sh                                                # sauvegarder dans backups/*.dump
scripts/restore.sh backups/linkradar-<time>.dump                 # restaurer sur n’importe quelle machine
docker compose down                                              # arrêter (les volumes de données sont conservés)
docker compose down -v                                           # tout supprimer, données comprises
```

Les sauvegardes peuvent aussi être créées, téléchargées et planifiées depuis **Admin → Sauvegardes**.
</details>

## 🧭 Fonctionnement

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

Les processus **web** et **worker** partagent une image et une base PostgreSQL. La collecte tourne dans le worker selon son propre calendrier, que le site soit visité ou non. Voir [Architecture](docs/ARCHITECTURE.md) et [Exploitation](docs/OPERATIONS.md).

## 🤖 IA : MCP & API

Connectez LinkRadar à n’importe quel client MCP (Claude Desktop, Claude Code, Cursor, etc.) via Streamable HTTP :

```json
{
  "mcpServers": {
    "linkradar": { "url": "http://<server>:7373/mcp" }
  }
}
```

Outils : `search_resources`, `get_resource`, `list_categories`, `search_sites`. Les mêmes données sont disponibles en JSON :

```bash
curl "http://<server>:7373/api/v1/search?q=ubuntu&limit=10"
curl "http://<server>:7373/api/v1/resources/123"
curl "http://<server>:7373/api/v1/categories"
```

L’accès est en lecture seule et limité par client ; un jeton d’accès peut être exigé depuis l’administration. Référence complète : `/ai` sur votre instance.

## ⚙️ Configuration

La plupart des réglages se trouvent dans **Admin → Paramètres** et **Admin → Collecte** et s’appliquent en moins de 10 secondes, sans redémarrage : vitesse et profondeur d’exploration, graines et exclusions, recherche en direct, vérification des liens, proxy, affichage des contenus pour adultes, nom du site, logo, thème, etc. Les options de déploiement sont dans `.env` :

| Variable | Rôle |
| --- | --- |
| `LR_HTTP_PORT` / `LR_HTTP_BIND` | Port web publié et adresse d’écoute |
| `LR_PUBLIC_URL` | URL publique de base (`https://` active les cookies sécurisés) |
| `LR_TRUST_PROXY` | Faire confiance à `X-Forwarded-For` derrière votre propre reverse proxy |
| `LR_FETCH_PROXY` | Proxy sortant du crawler quand le serveur n’atteint pas directement les sources |
| `LR_BROWSER_URL` | Chrome headless pour les pages rendues en JavaScript (vide = désactivé) |
| `LR_IMAGE` | Image à exécuter (par défaut `ghcr.io/devin740/linkradar:latest`) |
| `DATABASE_URL` | Utiliser un PostgreSQL 16 externe au lieu de celui fourni |

## 🛠️ Développement

```bash
go test ./...                                              # tests unitaires
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/postgres?sslmode=disable go test ./...
                                                           # plus les tests d’intégration PostgreSQL et de bout en bout
DATABASE_URL=... go run ./cmd/linkradar migrate            # puis: web | worker
```

Un binaire, plusieurs rôles : `linkradar web | worker | migrate | admin | check | observe | version`.

## 🤝 Contribuer

Issues et pull requests bienvenues, en particulier pour de nouveaux fournisseurs de liens, des graines, des règles de classification, des traductions et des améliorations de l’interface. Lancez `go vet ./...` et `go test ./...` avant d’ouvrir une pull request.

Si LinkRadar vous est utile, une ⭐ aide d’autres personnes à le découvrir.

<a href="https://star-history.com/#devin740/LinkRadar&Date"><img src="https://api.star-history.com/svg?repos=devin740/LinkRadar&type=Date" alt="Star history" width="600"></a>

## ⚖️ Avertissement

LinkRadar est un outil d’indexation. Il enregistre uniquement les liens présents sur des pages publiques et **n’héberge, ne stocke ni ne distribue aucun fichier**. Le fonctionnement d’un lien dépend du service tiers qui l’héberge. Les exploitants doivent respecter les lois de leur juridiction et les conditions des sites explorés, et traiter les demandes de retrait. Le crawler respecte robots.txt par défaut.

## 📄 Licence

[GNU Affero General Public License v3.0](LICENSE). Si vous exploitez une version modifiée de LinkRadar comme service réseau, vous devez en fournir le code source à ses utilisateurs. Les composants tiers sont listés dans [NOTICE.md](NOTICE.md).
