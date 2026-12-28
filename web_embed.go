package main

import (
	"embed"
	"io/fs"
)

//go:embed all:web/dist
var embeddedWebFiles embed.FS

func embeddedWebAssets() fs.FS {
	assets, err := fs.Sub(embeddedWebFiles, "web/dist")
	if err != nil {
		return nil
	}
	if _, err := fs.Stat(assets, "index.html"); err != nil {
		return nil
	}
	return assets
}
