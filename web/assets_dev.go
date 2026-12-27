//go:build !release

// Package web has the built panel. Without the release tag it is read from
// web/dist, so that a new build of it shows at once.
package web

import (
	"io/fs"
	"os"
)

func FS() fs.FS { return os.DirFS("web/dist") }
