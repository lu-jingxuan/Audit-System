//go:build production

package main

import (
	"embed"
	"io/fs"
)

//go:embed all:frontend/dist
var bundledFrontend embed.FS

func frontendAssets() fs.FS {
	assets, err := fs.Sub(bundledFrontend, "frontend/dist")
	if err != nil {
		panic(err)
	}
	return assets
}
