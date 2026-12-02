package assets

import (
	"embed"
	"io/fs"
)

//go:embed builtin
var embedded embed.FS

// BuiltinFS returns the curated asset pack embedded in the binary.
func BuiltinFS() fs.FS {
	sub, err := fs.Sub(embedded, "builtin")
	if err != nil {
		panic(err)
	}
	return sub
}
