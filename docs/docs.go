// Package docs holds the documents Mio itself hands out.
package docs

import _ "embed"

// Config describes the format of profiles.
//
//go:embed config.md
var Config string
