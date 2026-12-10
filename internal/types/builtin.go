package types

import (
	"embed"
	"io/fs"
)

//go:embed builtin
var builtinFiles embed.FS

// BuiltinFS returns the type definition files that ship with netmap, laid
// out by layer, such as "physical/router.yaml". They are ordinary
// definition files that users may copy as examples.
func BuiltinFS() fs.FS {
	sub, err := fs.Sub(builtinFiles, "builtin")
	if err != nil {
		panic(err)
	}
	return sub
}

// Builtin loads the type definitions that ship with netmap, such as
// router, interface, vlan and bgp-session, with Load.
func Builtin() (*Registry, error) { return Load(BuiltinFS()) }
