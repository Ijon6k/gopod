package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var rawFS embed.FS

// DistFS returns the embedded static web UI filesystem rooted at dist.
func DistFS() (fs.FS, error) {
	return fs.Sub(rawFS, "dist")
}
