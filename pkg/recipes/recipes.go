// Package recipes is the folder tree of the firmware recipes, <model>/<stock version>/<id>.json, and
// nothing else: pkg/yow/recipe reads and checks it. The yow<version>.json files are YOW's, copied
// unchanged (pkg/yow/upstream/UPSTREAM.md); README.md says how to add one.
package recipes

import (
	"embed"
	"io/fs"
)

// Every model folder is named after YOW's key, so a new model or version folder is embedded as it is.
//
//go:embed WBS*
var files embed.FS

// FS returns the tree, read-only.
func FS() fs.FS { return files }
