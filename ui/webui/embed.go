package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distFS embed.FS

func staticFS() (fs.FS, error) {
	return fs.Sub(distFS, "dist")
}
