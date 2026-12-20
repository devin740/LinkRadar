# Third-party notices

LinkRadar is built with the following third-party Go libraries. See docs/REUSE_AUDIT.md.

| Component | License | License text | Use |
| --- | --- | --- | --- |
| pgx (jackc/pgx) v5 | MIT | Go module cache | PostgreSQL driver |
| goquery (PuerkitoBio/goquery) | BSD-3-Clause | Go module cache | HTML parsing |
| golang.org/x/net, x/text, x/crypto | BSD-3-Clause | Go module cache | charset decoding, width/NFKC normalisation, bcrypt |
| google/uuid | BSD-3-Clause | Go module cache | task ids |
| anthropic-sdk-go | MIT | Go module cache | optional model-assisted classification (disabled by default) |

Their license texts ship with the Go modules (`go mod download`); copyright notices are retained there.

## LinkRadar Desktop

The desktop shell uses Wails and the Wails runtime (MIT), React and React DOM (MIT), TanStack Query (MIT), Lucide (ISC), simple-icons (CC0), purego (Apache-2.0), go-keyring (MIT) and additional dependencies recorded in desktop/go.mod and desktop/frontend/package-lock.json.
PostgreSQL ships with its own copyright and license in the pgsql directory.
Application icons and product names belong to their respective owners. Their inclusion identifies the software and does not imply endorsement.
