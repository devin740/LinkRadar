//go:build production

package main

import (
	"embed"
	"io/fs"
)

//go:embed all:frontend/dist
var files embed.FS

func assets() fs.FS {
	f, e := fs.Sub(files, "frontend/dist")
	if e != nil {
		panic(e)
	}
	return f
}
