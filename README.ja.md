<div align="center">

<a href="https://linkradar.net"><img src="docs/images/banner.webp" alt="LinkRadar" width="100%"></a>

<h3>ウェブ上のリソースを探すセルフホスト型クローラー＆検索エンジン</h3>

<p>LinkRadar はウェブを 24 時間 365 日巡回し、クラウドの共有リンク、マグネットリンク、ed2k、直接ダウンロード用のリンク、オープンソースプロジェクト、ウェブサイトを収集します。<br>重複の除去、分類、リンクの有効性チェックはすべて自動。オンライン時は今回の検索で見つかったリンクだけを表示します。インスタンスのオフライン状態を確認したときだけ、保存済みの索引を検索します。</p>

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · **日本語** · [한국어](README.ko.md) · [Deutsch](README.de.md) · [Français](README.fr.md) · [Español](README.es.md) · [Русский](README.ru.md) · [Português](README.pt-BR.md)

<a href="https://github.com/devin740/LinkRadar/stargazers"><img src="https://img.shields.io/github/stars/devin740/LinkRadar?style=flat-square&logo=github&label=stars&color=ce2236" alt="stars"></a>
<a href="https://github.com/devin740/LinkRadar/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/devin740/LinkRadar/ci.yml?branch=main&style=flat-square&label=CI" alt="CI"></a>
<img src="https://img.shields.io/badge/version-v1.1.0-ce2236?style=flat-square" alt="version">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-242427?style=flat-square" alt="license"></a>
<img src="https://img.shields.io/badge/Go-1.25-242427?style=flat-square&logo=go&logoColor=white" alt="Go">
<img src="https://img.shields.io/badge/PostgreSQL-16-242427?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
<a href="https://github.com/devin740/LinkRadar/pkgs/container/linkradar"><img src="https://img.shields.io/badge/docker-amd64%20%7C%20arm64-242427?style=flat-square&logo=docker&logoColor=white" alt="Docker"></a>
<img src="https://img.shields.io/badge/MCP-ready-242427?style=flat-square" alt="MCP">

[**公式サイト**](https://linkradar.net) · [**クイックスタート**](#-クイックスタート) · [**ひと目でわかる**](#-ひと目でわかる) · [**機能**](#-主な機能) · [**AI と API**](#-ai-連携mcp-と-api) · [**ドキュメント**](docs/ARCHITECTURE.md)

<p><strong>強力なウェブクローラー ＋ リソース検索エンジン ＋ 自動分析・整理</strong></p>

<img src="docs/images/home-en.png" alt="LinkRadar" width="100%">

</div>

> [!TIP]
> コマンド 1 行でクローラーを起動し、自分だけのライブラリを作りましょう。
> ```bash
> curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
> ```

## ⚡ ひと目でわかる

**リンクひとつから、自分だけのライブラリへ。** 検索を始める前から、クローラーはもう動いています。公開講座の一覧を起点にすると、LinkRadar がリンクをたどって講義動画や資料、サンプルコードを見つけます。複数の講義で同じ共有フォルダが紹介されていても、登録は 1 回だけ。次の巡回時には新しい教材も見つけます。

<table>
  <tr>
    <th width="33%">🕷️ クロール</th>
    <th width="33%">🧠 整理</th>
    <th width="33%">🔍 検索</th>
  </tr>
  <tr valign="top">
    <td>37570 のシード URLから 24 時間 Web をクロールし、新しいサイトを自ら発見。sitemap とフィードを読み、JavaScript ページを描画し、GitHub も収集します。</td>
    <td>35 以上のクラウドドライブ、マグネット、ed2k、直接ダウンロードのリンクを抽出し、共有 ID で重複排除。40 以上のカテゴリ（コードは 214）に分類し、リンクが生きているかを確認します。</td>
    <td>ローカルインデックスの検索はミリ秒単位。オンライン検索では各サイトから応答が届き次第、結果を順に表示します。オフラインと確認できた場合はローカル検索に切り替えます。12 言語対応のウェブ UI、MCP サーバー、JSON API を提供します。</td>
  </tr>
</table>

<div align="center">

シード URL **37570** · リンク提供元 **35+** · カテゴリ **40+** · コードカテゴリ **214** · 対応言語 **12** · インストールは **1** コマンド

</div>

**[検索の対応範囲](docs/international-search/sources.md)** · 表示言語は 12 種類。日本語、英語、中国語の検索はローカルで再現テストを実施しました。追加の検索先は管理画面の収集設定で有効にします。バックグラウンド収集とリンク認識は別に集計します。認識済みのリンクでも利用可否は未確認の場合があります。

## ✨ 主な機能

### 🕷️ 眠らないクローラー

- [**DHT**](docs/DISCOVERY.md) · `LR_NATIVE_DHT=true` · 任意でネイティブ DHT を有効にできます。公開ノードには接続元 IP が見えます。ハッシュを検証してファイル名とサイズを索引に登録し、ファイル本体は転送しません。
- **24 時間止まらない Web クローラー**：特定のサイトに依存しません。37570 の内蔵シードから新しいサイトを自ら発見し、robots.txt とサイトごとのアクセス間隔を守り、sitemap と RSS/Atom フィードを読み、リソースの多いサイトほど深く頻繁に巡回します。
- **あらゆるリンク形式**：35 以上のクラウドドライブ（Baidu、Quark、Aliyun、115、123、PikPak、OneDrive、Google Drive、MEGA、Dropbox など）、マグネット（BTIH v1 / BTMH v2）、ed2k、そして通常の直接ダウンロード（アーカイブ、インストーラー、ISO、APK、電子書籍、音声・動画、`thunder://`）。
- **オープンソースコードレーダー**：GitHub の公開リポジトリを継続的に収集（スター数と日付の範囲を分割して 1,000 件の上限を突破）し、214 カテゴリ・3 階層に整理。毎日スターを記録し、今週伸びているプロジェクトを可視化します。
- **リアルタイム運用ビュー**：クロールのライブコンソール、48 時間の推移、ソースごとの健全性、CPU・メモリ・ディスク・ネットワーク・データベース使用量。公開ステータスページはいつでも無効化できます。

### 🔍 いつも新鮮な検索エンジン

- **リアルタイム検索**。キーワードを送信するたびにオンラインで検索し、その回に見つかったリンクだけを表示します。更新やページ移動では再検索しません。共有リンクとハッシュ値の照合はローカルのみで行います。オフラインが確認された場合に限り、キーワード検索もローカルに切り替わります。
- **正確な重複排除**：リンクはプラットフォームと共有 ID で識別し、マグネットは 16 進数/Base32 を正規化。別サイトの同じ作品は自動で統合されます。
- **スマートな分類**：データベースのルール、タイトル構造の特徴（年、リリース仕様、シーズン、バージョン、学年、形式など）、取得元サイトの手がかりを組み合わせ、10 セクション・40 以上のサブカテゴリに分類。ジャンル・地域・年での絞り込みにも対応し、ルール変更時は自動で再分類します。
- **Web サイトディレクトリ**：クローラーが訪れた全サイトの概要を読み取り 20 以上のカテゴリに自動分類。厳選リンク集が自然に出来上がります。
- **リンクの健全性チェック**：主要クラウドドライブの有効性チェックを内蔵し、直接ダウンロードは 1 バイトの Range リクエストで確認。チェック失敗を理由にリンクを削除することはありません。

### 🧩 何年も動かし続けられる基盤

- **AI ネイティブ**：Claude や Cursor などのエージェント向け MCP サーバーと、読み取り専用の JSON API を搭載。
- **本番運用を前提に設計**：Go のシングルバイナリ、ストレージは PostgreSQL のみ。SWR ページキャッシュ、gzip、ハッシュ付き静的アセット、HTTP/SOCKS5 送信プロキシ、ワンクリック＆定期バックアップ、複数インスタンス間のデータ共有。
- **12 言語対応**：ブラウザの言語を自動判別。ダーク/ライトテーマ、スマートフォンから大画面までのレスポンシブ表示。

## 📸 スクリーンショット

<table>
  <tr>
    <td width="50%"><img src="docs/images/code-en.png" alt="オープンソースコードレーダー"></td>
    <td width="50%"><img src="docs/images/status-en.png" alt="ライブステータス"></td>
  </tr>
  <tr>
    <td align="center"><b>オープンソースコードレーダー</b>：214 カテゴリ、今週のスター増加</td>
    <td align="center"><b>ライブステータス</b>：クローラーが今何をしているか</td>
  </tr>
</table>

## 🚀 クイックスタート

**動作要件**：Linux または macOS、Docker 24 以上と Docker Compose v2。推奨は 2 コア CPU・4 GB メモリ。

### ワンライナーでインストール（推奨）

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
```

インストーラーは LinkRadar を `~/linkradar` にダウンロードし、ランダムなシークレットを生成、ビルド済みのマルチアーキテクチャイメージ（amd64 / arm64）を取得してすべてを起動します。イメージを取得できない場合はソースからビルドします。再実行すればアップグレードでき、`.env` とデータは保持されます。

| オプション | 既定値 | 説明 |
| --- | --- | --- |
| `LINKRADAR_DIR` | `~/linkradar` | インストール先 |
| `LR_HTTP_PORT` | `7373` | Web ポート |
| `LINKRADAR_REF` | `main` | インストールするブランチまたはタグ |
| `LINKRADAR_BUILD` | `0` | `1` = ソースからビルド |

```bash
curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | LR_HTTP_PORT=80 bash
```

### Docker Compose（手動）

```bash
git clone https://github.com/devin740/LinkRadar.git && cd LinkRadar
./scripts/init.sh        # ランダムなシークレット入りの .env を作成
docker compose up -d     # --build を付けるとソースからビルド
```

信頼できるネットワークで `http://<server>:7373` を開き、サーバーの `.env` にある `LR_SETUP_TOKEN` を入力します。言語を選び、初回の管理者アカウントとパスワードを設定してください。既定のアカウントはありません。以後は `/admin` からログインできます。既存のアカウントは維持されます。

<details>
<summary><b>アップグレード・バックアップ・アンインストール</b></summary>

```bash
cd ~/linkradar
docker compose pull && docker compose up -d                      # アップグレード
scripts/backup.sh                                                # backups/*.dump にバックアップ
scripts/restore.sh backups/linkradar-<time>.dump                 # 任意のマシンで復元
docker compose down                                              # 停止（データボリュームは保持）
docker compose down -v                                           # データを含めすべて削除
```

バックアップの作成、ダウンロード、定期実行は **管理画面 → データバックアップ** からも行えます。
</details>

## 🧭 仕組み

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

**web** と **worker** の 2 つのプロセスが 1 つのイメージと 1 つの PostgreSQL データベースを共有します。収集は worker が独自のスケジュールで実行し、サイトへのアクセスの有無には左右されません。詳しくは [アーキテクチャ](docs/ARCHITECTURE.md) と [運用](docs/OPERATIONS.md) を参照してください。

## 🤖 AI 連携：MCP と API

Streamable HTTP で任意の MCP クライアント（Claude Desktop、Claude Code、Cursor など）に接続できます：

```json
{
  "mcpServers": {
    "linkradar": { "url": "http://<server>:7373/mcp" }
  }
}
```

ツール：`search_resources`、`get_resource`、`list_categories`、`search_sites`。同じデータを JSON でも取得できます：

```bash
curl "http://<server>:7373/api/v1/search?q=ubuntu&limit=10"
curl "http://<server>:7373/api/v1/resources/123"
curl "http://<server>:7373/api/v1/categories"
```

アクセスは読み取り専用でクライアントごとにレート制限され、管理画面からアクセストークンを必須にできます。詳細はインスタンスの `/ai` ページを参照してください。

## ⚙️ 設定

ほとんどの設定は **管理画面 → システム設定** と **管理画面 → 収集設定** にあり、再起動なしで 10 秒以内に反映されます：クロール速度と深さ、シードと除外、ライブ検索、リンクチェック、プロキシ、成人向けコンテンツの表示、サイト名、ロゴ、テーマなど。デプロイに関する設定は `.env` にあります：

| 変数 | 用途 |
| --- | --- |
| `LR_HTTP_PORT` / `LR_HTTP_BIND` | 公開する Web ポートとバインドアドレス |
| `LR_PUBLIC_URL` | 公開ベース URL（`https://` の場合は Secure Cookie を有効化） |
| `LR_TRUST_PROXY` | 独自のリバースプロキシの背後で動かす場合に `X-Forwarded-For` を信頼 |
| `LR_FETCH_PROXY` | サーバーがソースに直接接続できない場合のクローラー用送信プロキシ |
| `LR_BROWSER_URL` | JavaScript で描画されるページ用のヘッドレス Chrome（空 = 無効） |
| `LR_IMAGE` | 実行するイメージ（既定 `ghcr.io/devin740/linkradar:latest`） |
| `DATABASE_URL` | 同梱の代わりに外部の PostgreSQL 16 を使用 |

## 🛠️ 開発

```bash
go test ./...                                              # ユニットテスト
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/postgres?sslmode=disable go test ./...
                                                           # PostgreSQL 統合テストと E2E テストを含む
DATABASE_URL=... go run ./cmd/linkradar migrate            # 続けて: web | worker
```

1 つのバイナリで複数の役割：`linkradar web | worker | migrate | admin | check | observe | version`。

## 🤝 コントリビュート

Issue と Pull Request を歓迎します。特に新しいリンクプロバイダー、シード、分類ルール、翻訳、UI の改善は大歓迎です。Pull Request の前に `go vet ./...` と `go test ./...` を実行してください。

LinkRadar が役に立ったら、⭐ を付けてより多くの人に届けてください。

<a href="https://star-history.com/#devin740/LinkRadar&Date"><img src="https://api.star-history.com/svg?repos=devin740/LinkRadar&type=Date" alt="Star history" width="600"></a>

## ⚖️ 免責事項

LinkRadar はインデックス作成ツールです。公開ページに掲載されたリンクを記録するだけで、**ファイルのホスト、保存、配布は一切行いません**。リンクが使えるかどうかは、それを保持する第三者サービス次第です。運営者は、所在地の法律およびクロール対象サイトの規約を遵守し、削除依頼に対応する責任を負います。クローラーは既定で robots.txt に従います。

## 📄 ライセンス

[GNU Affero General Public License v3.0](LICENSE)。改変した LinkRadar をネットワークサービスとして提供する場合、その利用者にソースコードを公開する必要があります。サードパーティ製コンポーネントは [NOTICE.md](NOTICE.md) を参照してください。
