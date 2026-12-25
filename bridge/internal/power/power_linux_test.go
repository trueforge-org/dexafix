//go:build linux && !android

package power

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestTheInhibitorIsHeldUntilItIsReleased(t *testing.T) {
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("no dbus-daemon")
	}
	cmd := exec.Command(daemon, "--session", "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	address := strings.TrimSpace(line)
	connect := func(opts ...dbus.ConnOption) (*dbus.Conn, error) { return dbus.Connect(address, opts...) }

	if _, err := inhibit(connect); err == nil {
		t.Fatal("no error without logind")
	}

	logind, err := dbus.Connect(address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logind.Close() })
	var ends [2]int
	if err := syscall.Pipe(ends[:]); err != nil {
		t.Fatal(err)
	}
	read, write := os.NewFile(uintptr(ends[0]), "read"), ends[1]
	t.Cleanup(func() { _ = read.Close() })
	asked := make(chan string, 1)
	err = logind.ExportMethodTable(map[string]any{
		"Inhibit": func(what, who, why, mode string) (dbus.UnixFD, *dbus.Error) {
			asked <- what + " " + mode
			fd, err := syscall.Dup(write)
			if err != nil {
				return 0, dbus.MakeFailedError(err)
			}
			// godbus sends the descriptor after this returns; close our copy later.
			time.AfterFunc(200*time.Millisecond, func() { _ = syscall.Close(fd) })
			return dbus.UnixFD(fd), nil
		},
	}, "/org/freedesktop/login1", "org.freedesktop.login1.Manager")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := logind.RequestName("org.freedesktop.login1", dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	release, err := inhibit(connect)
	if err != nil {
		t.Fatal(err)
	}
	if got := <-asked; got != "sleep:shutdown:idle block" {
		t.Fatal(got)
	}
	time.Sleep(400 * time.Millisecond) // the service has closed its copy
	_ = syscall.Close(write)
	ended := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, read); close(ended) }()
	select {
	case <-ended:
		t.Fatal("the lock was given back at once")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the lock was not given back")
	}
}
