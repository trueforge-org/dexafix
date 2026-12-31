package app

import (
	"os"
	"path/filepath"
	"runtime/debug"
)

// maxCrashLog is the size at which an old crash log is started anew.
const maxCrashLog = 1 << 20

// KeepCrashLog makes a crash of the program leave its trace in crash.log in the state folder: the
// log of the window is gone with the window. A trace names functions and lines, no text values.
func KeepCrashLog(stateDir string) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(stateDir, "crash.log")
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, err := os.Stat(path); err == nil && info.Size() > maxCrashLog {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return err
	}
	defer f.Close() // the runtime keeps a handle of its own
	return debug.SetCrashOutput(f, debug.CrashOptions{})
}
