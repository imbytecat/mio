//go:build release

// Package web has the built panel. With the release tag it is part of the program.
package web

import (
	"embed"
	"io/fs"
)

//go:embed dist
var files embed.FS

func FS() fs.FS {
	web, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	return web
}
