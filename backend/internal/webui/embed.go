// SPDX-License-Identifier: MIT

// Package webui enthält die Oberfläche (HTML, CSS, JavaScript ohne Build-Schritt).
package webui

import (
	"embed"
	"io/fs"
)

//go:embed static
var files embed.FS

// FS liefert den Inhalt von static/.
func FS() fs.FS {
	sub, err := fs.Sub(files, "static")
	if err != nil {
		panic(err)
	}
	return sub
}
