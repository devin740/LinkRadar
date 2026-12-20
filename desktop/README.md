# LinkRadar Desktop

[Download 0.15.0](https://linkradar.net/app/) for Windows x64, macOS 14+ on Apple Silicon or Ubuntu x64. Keep a backup before upgrading. A signed version manifest covers the three downloads. Windows and Mac packages do not have commercial distribution signatures or Apple notarization. Verify the checksums before installation. See [updating and publishing](../docs/desktop/UPDATES.md).

Choose a language on first launch. In local mode this sets initial UI and resource preferences, which can be changed separately in Settings. New local libraries default to automatic collection. Closing a connected window keeps the agent active. Use the tray menu to quit.

The Wails host embeds React and talks to one instance. Local mode starts a separate agent with a private PostgreSQL 16 cluster. Remote mode uses a paired HTTPS endpoint. Credentials stay outside React. For development, install Go, Node and Wails as pinned in [versions.json](build/versions.json).

From this directory, run `wails3 generate bindings -ts -i`, `go test ./...`, `go vet ./...` and `node build/protocol.mjs --check`. Run `npm ci`, `npm test` and `npm run build` inside frontend. Windows requires PowerShell 7, NSIS 3 and WebView2. Run `./build/windows.ps1` or `bash build/unix.sh` on the target OS. Artifacts are written to build/out. Never distribute builds with the radartest build tag.

The desktop builds on upstream 26c0596. The agent applies the shared database migrations. Keep old binaries away from upgraded databases. Hybrid search shares the web search implementation, separates indexed references from usable links and lets you inspect just the live round. Online search checks indexed publisher pages. External keyword forwarding requires explicit permission under Sources and a separate choice of enabled engines. Library and DHT index searches stay on the selected instance. Upgrade the agent and paired server together for the new search request fields.
