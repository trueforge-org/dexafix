// Package recipes is the folder tree of the firmware recipes, <model>/<stock version>/<id>.json, and
// nothing else: pkg/yow/recipe reads and checks it. The yow<version>.json files are YOW's
// (pkg/yow/upstream/UPSTREAM.md) and the ot<version>.json files OpenThings'
// (pkg/yow/upstream/openthings/SOURCE.md), copied unchanged; DexaFix's recipes use the canonical
// DexaFix-recipe-v2 format; README.md says how to add one.
package recipes

import (
	"embed"
	"io/fs"
)

// A scale's folder is named after YOW's key and a sleep mat's after our name, so a new model or version folder is embedded as it is.
//
//go:embed WBS* WSM*
var files embed.FS

// FS returns the tree, read-only.
func FS() fs.FS { return files }
