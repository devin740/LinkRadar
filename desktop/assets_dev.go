//go:build !production

package main

import (
	"io/fs"
	"os"
)

// Bindings can be generated before the first Vite build.
func assets() fs.FS { return os.DirFS("frontend/dist") }
