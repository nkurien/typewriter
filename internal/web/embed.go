package web

import (
	"embed"
	"io/fs"
)

//go:embed static/*
var embeddedFiles embed.FS

// StaticFS returns the embedded frontend assets rooted at the static directory.
func StaticFS() (fs.FS, error) {
	return fs.Sub(embeddedFiles, "static")
}
