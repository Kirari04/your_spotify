package webui

import (
	"embed"
	"io/fs"
)

// dist is populated by the Vite build in the production image.
//
//go:embed all:dist
var dist embed.FS

func Assets() (fs.FS, error) {
	return fs.Sub(dist, "dist")
}
