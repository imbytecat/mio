//go:build !release

package web

import (
	"io/fs"
	"os"
)

func FS() fs.FS { return os.DirFS("web/dist") }
