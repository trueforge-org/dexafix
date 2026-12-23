//go:build linux

package cmd

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

const capFOwner = 3

// withoutFOwner runs f as the init container's root does it (deploy/docker-compose.yaml): without
// the FOWNER capability, so root may change the mode of its own files only. Capabilities belong to a
// thread, so f runs on a thread of its own, which ends with its goroutine.
func withoutFOwner(t *testing.T, f func()) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	done := make(chan syscall.Errno)
	go func() {
		runtime.LockOSThread() // never unlocked: nothing else gets this thread
		header := struct {
			version uint32
			pid     int32
		}{version: 0x20080522}
		var data [2]struct{ effective, permitted, inheritable uint32 }
		_, _, errno := syscall.RawSyscall(syscall.SYS_CAPGET, uintptr(unsafe.Pointer(&header)), uintptr(unsafe.Pointer(&data)), 0)
		if errno == 0 {
			data[0].effective &^= 1 << capFOwner
			_, _, errno = syscall.RawSyscall(syscall.SYS_CAPSET, uintptr(unsafe.Pointer(&header)), uintptr(unsafe.Pointer(&data)), 0)
		}
		if errno == 0 {
			f()
		}
		done <- errno
	}()
	if errno := <-done; errno != 0 {
		t.Skipf("cannot drop a capability: %v", errno)
	}
}

// The first `docker compose run --rm --user 0:0 init` on a folder that belongs to root (or to anybody
// else) works at once, not only when run again.
func TestSecretsInitAsRootWithoutFOwnerMakesTheFolderPrivate(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root") // before the chown, which only root may do
	}
	for name, owner := range map[string]int{"of root": 0, "of the containers' user": 12345, "of somebody else": 65534} {
		t.Run(name, func(t *testing.T) {
			o, dirs := testInit(t)
			o.uid, o.gid = 12345, 12345
			if err := os.MkdirAll(dirs["host"], 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chown(dirs["host"], owner, owner); err != nil {
				t.Fatal(err)
			}
			var first, second error
			withoutFOwner(t, func() {
				first = o.run()
				second = o.run()
			})
			if first != nil || second != nil {
				t.Fatalf("first run: %v, second run: %v", first, second)
			}
			info, err := os.Stat(dirs["host"])
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Sys().(*syscall.Stat_t).Uid; info.Mode().Perm() != fs.FileMode(0o700) || got != 12345 {
				t.Errorf("mode %v, owner %d", info.Mode().Perm(), got)
			}
		})
	}
}

// A folder that cannot be taken is reported, not changed.
func TestSecretsInitSaysWhenItCannotTakeAFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "host")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	reachable(t, dir)
	asEuid(t, 0) // init believes it is root
	o := initOptions{uid: 12345, gid: 12345}
	becomeUser(t, 65534)
	if err := o.private(dir); err == nil || !strings.Contains(err.Error(), "take "+dir) {
		t.Errorf("%v", err)
	}
}
