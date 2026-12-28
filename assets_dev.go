//go:build !production

package main

import (
	"io/fs"
	"os"
)

func frontendAssets() fs.FS {
	return os.DirFS("frontend/dist")
}
