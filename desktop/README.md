# LinkRadar Desktop

[Download 0.18.0](https://linkradar.net/app/) for Windows x64, macOS 14+ on Apple Silicon or Intel, or Ubuntu x64. Keep a backup before upgrading. A signed version manifest covers all four downloads. Windows and Mac packages do not have commercial distribution signatures or Apple notarization. Verify the checksums before installation. See [updating and publishing](../docs/desktop/UPDATES.md).

Choose a language on first launch. In local mode this sets initial UI and resource preferences, which can be changed separately in Settings. New local libraries default to automatic collection. Closing a connected window keeps the agent active. Use the tray menu to quit.

Use ⌘K, Ctrl+K or / to focus search. New global queries start without the previous directory filters. The result tabs retain the keyword across indexed resources, open-source apps, websites and code. On supported platforms the store prioritizes packages for the computer running the client. Check the platform, architecture and publisher before downloading.

Bookmarks and saved search filters are kept on this device for the selected instance. Reopening a saved search checks the indexed library without sending notifications. Recent searches and visits last for the current session. Bookmarked resources are checked against the instance before their titles are shown.

The Wails host embeds React and talks to one instance. Local mode starts a separate agent with a private PostgreSQL 16 cluster. Remote mode uses a paired HTTPS endpoint. Credentials stay outside React. For development, install Go, Node and Wails as pinned in [versions.json](build/versions.json).

From this directory, run `wails3 generate bindings -ts -i`, `go test ./...`, `go vet ./...` and `node build/protocol.mjs --check`. Run `npm ci`, `npm test` and `npm run build` inside frontend. Windows requires PowerShell 7, NSIS 3 and WebView2. Run `./build/windows.ps1` or `bash build/unix.sh` on the target OS. Artifacts are written to build/out. Never distribute builds with the radartest build tag.

Desktop 0.18.0 is based on upstream d004cee and applies database migrations through 0074. Recursive discovery is opt-in. Use Sources to view per-site crawl progress and resource totals. In system or collection settings, Ctrl+F or ⌘F finds groups on either page. Saving one group preserves edits to other named groups. Unsaved secrets require confirmation before leaving. Native macOS builds support Apple Silicon and Intel on macOS 14 or newer. Publish both DMGs and sign all four installers. The signed darwin-amd64 field is separate so older clients can still verify the original three entries. Back up your library before starting it. The agent applies the same database migrations as the Web service. Do not use an older agent on a migrated database.

Website discovery, resource collection and GitHub indexing now have independent settings under Sources. New libraries start with all three enabled unless collection is paused. An upgrade preserves the library, pauses legacy custom seeds and requires a new opt-in for some sources. Review previous public URLs under Sources → Seed settings, select entries and save.

The default search reads the selected instance's index. To enable keyword forwarding, open Sources → Online search, add a trusted search template containing `{q}`, enable online search and save. Search scope and background keyword harvesting are separate controls. Upgrade a paired server as well to use the new switches.

To check migration without initiating network collection, point `LR_UPGRADE_FROM` at a 0.15.2 agent bundle and `LR_TEST_BUNDLE` at the current bundle. Run `go test -count=1 -run '^TestPausedUpgrade
 ./internal/client` from this directory. The test creates a disposable profile and launches both agents sequentially.
