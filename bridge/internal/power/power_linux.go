//go:build linux && !android

package power

import (
	"context"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

// KeepAwake takes an inhibitor lock of logind; release gives it back.
func KeepAwake() (release func(), err error) {
	return inhibit(func(opts ...dbus.ConnOption) (*dbus.Conn, error) { return dbus.ConnectSystemBus(opts...) })
}

func inhibit(connect func(...dbus.ConnOption) (*dbus.Conn, error)) (func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := connect(dbus.WithContext(context.Background()))
	if err != nil {
		return nil, err
	}
	// The lock is the file descriptor: it stays without the connection.
	defer func() { _ = conn.Close() }()
	var fd dbus.UnixFD
	err = conn.Object("org.freedesktop.login1", "/org/freedesktop/login1").CallWithContext(ctx,
		"org.freedesktop.login1.Manager.Inhibit", 0, "sleep:shutdown:idle", "DexaFix bridge", reason, "block").Store(&fd)
	if err != nil {
		return nil, err
	}
	return func() { _ = syscall.Close(int(fd)) }, nil
}
