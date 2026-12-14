// Package migrations embeds the SQL migrations. They are applied only by `linkradar migrate`.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
