package bridgeagent

import (
	"errors"
	"os"
	"path/filepath"
)

// WriteFile replaces a file of the bridge's state directory as a whole, readable by its owner only.
//
// yow:mirror bridge/src/yow_bridge/firmware/__init__.py#atomic_write
func WriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".yow-*") // mode 0600
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }() // gone already after the rename
	_, err = f.Write(data)
	// The rename happens only for a file that is whole and on disk.
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	return err
}
