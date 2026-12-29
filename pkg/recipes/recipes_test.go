package recipes

import (
	"io/fs"
	"os"
	"slices"
	"testing"
)

// Every file of a model folder is in the binary: a folder the pattern misses would be left out quietly.
func TestEveryRecipeFileIsEmbedded(t *testing.T) {
	list := func(files fs.FS) []string {
		var out []string
		err := fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && fs.ValidPath(path) && path != "README.md" && path != "recipes.go" && path != "recipes_test.go" {
				out = append(out, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	onDisk, embedded := list(os.DirFS(".")), list(FS())
	if len(embedded) == 0 || !slices.Equal(onDisk, embedded) {
		t.Errorf("on disk %v, embedded %v", onDisk, embedded)
	}
}
