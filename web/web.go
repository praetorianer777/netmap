// Package web holds the netmap web interface, which is embedded into the
// executable so that netmap ships as a single file.
//
// The files under dist are embedded at compile time. Today dist holds a
// placeholder page; the frontend stories replace its contents with the
// bundler's output in a build step that runs before go build.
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
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}

// Handler serves the files of the web interface.
func Handler() http.Handler {
	return http.FileServerFS(FS())
}
