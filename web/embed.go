// Package webassets embeds templates and static files.
package webassets

import "embed"

//go:embed all:templates static
var FS embed.FS
