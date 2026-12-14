//go:build release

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
