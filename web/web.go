// Package web holds the netmap web interface, which is embedded into the
// executable so that netmap ships as a single file.
//
// The frontend is a Vite app in this folder (see README.md). `npm run build`
// writes it to dist/app, which is not tracked. dist/placeholder holds a
// tracked placeholder page, so that go build, go vet and go test work from a
// clean checkout without node; FS serves dist/app when it was built and the
// placeholder otherwise.
package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed dist
var dist embed.FS

// FS returns the files of the web interface, rooted at the folder that
// holds index.html.
func FS() fs.FS {
	root := "dist/app"
	if _, err := fs.Stat(dist, root+"/index.html"); err != nil {
		root = "dist/placeholder"
	}
	sub, err := fs.Sub(dist, root)
	if err != nil {
		panic(err)
	}
	return sub
}

// Handler serves the files of the web interface.
func Handler() http.Handler {
	return http.FileServerFS(FS())
}
