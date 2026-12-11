package main

import (
	"io"
	"os"
	"runtime/debug"
)

// version is set by release builds with
// -ldflags "-X main.version=v0.1.0".
var version = "dev"

var stdout io.Writer = os.Stdout

// versionString returns the version, followed by the commit it was built
// from when the Go toolchain recorded one.
func versionString() string {
	v := version
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "netmap " + v
	}
	if v == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
		v = info.Main.Version
	}
	var rev, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				modified = ", modified"
			}
		}
	}
	if rev == "" {
		return "netmap " + v
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	return "netmap " + v + " (commit " + rev + modified + ")"
}
