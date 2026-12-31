// Package widget embeds the built website widget scripts. Run `npm run build`
// in web/ (which invokes widget/build.mjs) to fill dist/; without it the server
// starts and serves 503 for widget scripts until built.
package widget

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist returns the built widget files (loader.js and widget.js).
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // dist is a literal directory of the embed
	}
	return sub
}
