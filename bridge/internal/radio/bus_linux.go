//go:build linux && !android

package radio

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"slices"
	"sync"
	"syscall"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"

	bridgeble "github.com/trueforge-org/dexafix/pkg/yow/bridge/ble"
	bridgeclassic "github.com/trueforge-org/dexafix/pkg/yow/bridge/classic"
)

const (
	bluez      = "org.bluez"
	properties = "org.freedesktop.DBus.Properties"
)

// bus is bridgeble.Bus over one godbus connection to a system bus.
type bus struct {
	conn    *dbus.Conn
	signals chan *dbus.Signal
	done    chan struct{}

	mu sync.Mutex
	// owner is the unique name that owns org.bluez, "" without one. Signals and calls of others are
	// refused: any program on the bus can send them. dispatch keeps it up to date.
	owner   string
	watches map[int]watch
	next    int
	objects []func(bridgeclassic.Signal) // the subscribers to every object
}

type watch struct {
	path    dbus.ObjectPath
	changed func(string, map[string]any)
}

// openBus connects with connect. Signals are handled one after the other, so that the notifications
// of a scale keep their order.
func openBus(ctx context.Context, connect func(...dbus.ConnOption) (*dbus.Conn, error)) (*bus, error) {
	type result struct {
		conn *dbus.Conn
		err  error
	}
	connected := make(chan result, 1)
	go func() {
		conn, err := connect(dbus.WithSignalHandler(dbus.NewSequentialSignalHandler()))
		connected <- result{conn, err}
	}()
	select {
	case r := <-connected:
		if r.err != nil {
			return nil, r.err
		}
		b := &bus{conn: r.conn, signals: make(chan *dbus.Signal, 512), done: make(chan struct{}), watches: map[int]watch{}}
		b.conn.Signal(b.signals)
		if err := b.followOwner(ctx); err != nil {
			_ = r.conn.Close()
			return nil, err
		}
		go b.dispatch()
		return b, nil
	case <-ctx.Done():
		go func() {
			if r := <-connected; r.err == nil {
				_ = r.conn.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

const (
	daemon       = "org.freedesktop.DBus"
	ownerChanged = daemon + ".NameOwnerChanged"
)

// followOwner asks who owns org.bluez and to be told when that changes. The signals about it wait
// for dispatch, which has them in order.
func (b *bus) followOwner(ctx context.Context) error {
	err := b.conn.AddMatchSignalContext(ctx, dbus.WithMatchSender(daemon), dbus.WithMatchInterface(daemon),
		dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, bluez))
	if err != nil {
		return busError(err)
	}
	err = b.conn.BusObject().CallWithContext(ctx, daemon+".GetNameOwner", 0, bluez).Store(&b.owner)
	var reply dbus.Error
	if errors.As(err, &reply) && reply.Name == daemon+".Error.NameHasNoOwner" {
		return nil // BlueZ is not there, or not started yet
	}
	return busError(err)
}

func (b *bus) dispatch() {
	for {
		select {
		case <-b.done:
			return
		case s, ok := <-b.signals:
			if !ok {
				return
			}
			if s.Name == ownerChanged && s.Sender == daemon && len(s.Body) == 3 {
				if name, _ := s.Body[0].(string); name == bluez {
					owner, _ := s.Body[2].(string)
					b.mu.Lock()
					b.owner = owner
					b.mu.Unlock()
				}
				continue
			}
			if s.Sender != b.ownerName() {
				continue
			}
			signal, ok := objectSignal(s)
			if !ok {
				continue
			}
			b.mu.Lock()
			subscribers := slices.Clone(b.objects)
			var call []func(string, map[string]any)
			if signal.Member == bridgeclassic.PropertiesChanged {
				for _, w := range b.watches {
					if w.path == s.Path {
						call = append(call, w.changed)
					}
				}
			}
			b.mu.Unlock()
			for _, f := range subscribers {
				f(signal)
			}
			for iface, values := range signal.Interfaces {
				for _, f := range call {
					f(iface, values)
				}
			}
		}
	}
}

const objectManager = daemon + ".ObjectManager"

// objectSignal reads the three signals about BlueZ's objects.
func objectSignal(s *dbus.Signal) (bridgeclassic.Signal, bool) {
	out := bridgeclassic.Signal{Path: bridgeble.ObjectPath(s.Path), Interfaces: map[string]map[string]any{}}
	if len(s.Body) < 2 {
		return out, false
	}
	switch s.Name {
	case properties + ".PropertiesChanged":
		out.Member = bridgeclassic.PropertiesChanged
		iface, _ := s.Body[0].(string)
		changed, _ := s.Body[1].(map[string]dbus.Variant)
		out.Interfaces[iface] = plainAll(changed)
		if len(s.Body) > 2 {
			out.Invalidated, _ = s.Body[2].([]string)
		}
	case objectManager + ".InterfacesAdded":
		out.Member = bridgeclassic.InterfacesAdded
		path, _ := s.Body[0].(dbus.ObjectPath)
		added, _ := s.Body[1].(map[string]map[string]dbus.Variant)
		out.Path = bridgeble.ObjectPath(path)
		for name, props := range added {
			out.Interfaces[name] = plainAll(props)
		}
	case objectManager + ".InterfacesRemoved":
		out.Member = bridgeclassic.InterfacesRemoved
		path, _ := s.Body[0].(dbus.ObjectPath)
		removed, _ := s.Body[1].([]string)
		out.Path = bridgeble.ObjectPath(path)
		for _, name := range removed {
			out.Interfaces[name] = nil
		}
	default:
		return out, false
	}
	return out, true
}

func (b *bus) Subscribe(ctx context.Context, changed func(bridgeclassic.Signal)) error {
	for _, match := range [][]dbus.MatchOption{
		{dbus.WithMatchSender(bluez), dbus.WithMatchInterface(properties), dbus.WithMatchMember("PropertiesChanged")},
		{dbus.WithMatchSender(bluez), dbus.WithMatchInterface(objectManager)},
	} {
		if err := b.conn.AddMatchSignalContext(ctx, match...); err != nil {
			return busError(err)
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.objects = append(b.objects, changed)
	return nil
}

// profile is the org.bluez.Profile1 object; it takes calls of BlueZ only. The socket of a refused or
// foreign call is closed.
func profile(owner func() string, p bridgeclassic.Profile) map[string]any {
	only := func(sender dbus.Sender) *dbus.Error {
		if string(sender) != owner() {
			return dbus.NewError("org.bluez.Error.Rejected", []any{"Only BlueZ may call this"})
		}
		return nil
	}
	return map[string]any{
		"Release": func(s dbus.Sender) *dbus.Error {
			if err := only(s); err != nil {
				return err
			}
			p.Release()
			return nil
		},
		"RequestDisconnection": func(s dbus.Sender, d dbus.ObjectPath) *dbus.Error {
			if err := only(s); err != nil {
				return err
			}
			p.RequestDisconnection(bridgeble.ObjectPath(d))
			return nil
		},
		"NewConnection": func(s dbus.Sender, d dbus.ObjectPath, fd dbus.UnixFD, _ map[string]dbus.Variant) *dbus.Error {
			if err := only(s); err != nil {
				_ = syscall.Close(int(fd))
				return err
			}
			stream, err := socket(int(fd))
			if err == nil {
				err = p.NewConnection(bridgeble.ObjectPath(d), stream)
			}
			if err != nil {
				return dbus.NewError("org.bluez.Error.Rejected", []any{err.Error()})
			}
			return nil
		},
	}
}

// socket makes a received descriptor a stream that Close interrupts.
func socket(fd int) (io.ReadWriteCloser, error) {
	if err := syscall.SetNonblock(fd, true); err != nil {
		_ = syscall.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), "rfcomm"), nil
}

func (b *bus) ExportProfile(path bridgeble.ObjectPath, p bridgeclassic.Profile) error {
	return b.conn.ExportMethodTable(profile(b.ownerName, p), dbus.ObjectPath(path), bridgeclassic.ProfileInterface)
}

// Done is closed when the connection ends.
func (b *bus) Done() <-chan struct{} { return b.conn.Context().Done() }

func (b *bus) ownerName() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.owner
}

// plain turns a D-Bus value into the plain Go value bridgeble expects.
func plain(v any) any {
	switch x := v.(type) {
	case dbus.ObjectPath:
		return bridgeble.ObjectPath(x)
	case []byte:
		return slices.Clone(x)
	}
	return v
}

func plainAll(m map[string]dbus.Variant) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = plain(v.Value())
	}
	return out
}

// wire is the reverse of plain for the arguments of a call.
func wire(v any) any {
	switch x := v.(type) {
	case bridgeble.ObjectPath:
		return dbus.ObjectPath(x)
	case bridgeble.Variant:
		return dbus.MakeVariant(wire(x.Value))
	case map[string]bridgeble.Variant:
		out := make(map[string]dbus.Variant, len(x))
		for k, v := range x {
			out[k] = dbus.MakeVariant(wire(v.Value))
		}
		return out
	}
	return v
}

func busError(err error) error {
	var e dbus.Error
	if !errors.As(err, &e) {
		return err
	}
	out := &bridgeble.BusError{Name: e.Name}
	if len(e.Body) > 0 {
		out.Message, _ = e.Body[0].(string)
	}
	return out
}

func (b *bus) object(path bridgeble.ObjectPath) dbus.BusObject {
	return b.conn.Object(bluez, dbus.ObjectPath(path))
}

func (b *bus) Objects(ctx context.Context) (bridgeble.Objects, error) {
	var managed map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	err := b.object("/").CallWithContext(ctx, "org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&managed)
	if err != nil {
		return nil, busError(err)
	}
	out := make(bridgeble.Objects, len(managed))
	for path, interfaces := range managed {
		m := make(map[string]map[string]any, len(interfaces))
		for name, props := range interfaces {
			m[name] = plainAll(props)
		}
		out[bridgeble.ObjectPath(path)] = m
	}
	return out, nil
}

func (b *bus) Call(ctx context.Context, path bridgeble.ObjectPath, iface, method string, args ...any) error {
	converted := make([]any, len(args))
	for i, a := range args {
		converted[i] = wire(a)
	}
	return busError(b.object(path).CallWithContext(ctx, iface+"."+method, 0, converted...).Err)
}

func (b *bus) HasMethod(ctx context.Context, path bridgeble.ObjectPath, iface, method string) (bool, error) {
	var data string
	err := b.object(path).CallWithContext(ctx, "org.freedesktop.DBus.Introspectable.Introspect", 0).Store(&data)
	if err != nil {
		return false, busError(err)
	}
	var node introspect.Node
	if err := xml.Unmarshal([]byte(data), &node); err != nil {
		return false, err
	}
	for _, i := range node.Interfaces {
		if i.Name == iface && slices.ContainsFunc(i.Methods, func(m introspect.Method) bool { return m.Name == method }) {
			return true, nil
		}
	}
	return false, nil
}

func (b *bus) AcquireNotify(ctx context.Context, path bridgeble.ObjectPath) (int, error) {
	var fd dbus.UnixFD
	var mtu uint16
	err := b.object(path).CallWithContext(ctx, "org.bluez.GattCharacteristic1.AcquireNotify", 0, map[string]dbus.Variant{}).Store(&fd, &mtu)
	if err != nil {
		return 0, busError(err)
	}
	// Only the MTU was wanted: notifications come through StartNotify.
	_ = syscall.Close(int(fd))
	return int(mtu), nil
}

func (b *bus) Watch(ctx context.Context, path bridgeble.ObjectPath, changed func(string, map[string]any)) (func(), error) {
	match := []dbus.MatchOption{dbus.WithMatchSender(bluez), dbus.WithMatchObjectPath(dbus.ObjectPath(path)),
		dbus.WithMatchInterface(properties), dbus.WithMatchMember("PropertiesChanged")}
	if err := b.conn.AddMatchSignalContext(ctx, match...); err != nil {
		return nil, busError(err)
	}
	b.mu.Lock()
	b.next++
	id := b.next
	b.watches[id] = watch{dbus.ObjectPath(path), changed}
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		// The match goes with the connection; only the callback must stop now.
		delete(b.watches, id)
	}, nil
}

// agent is the org.bluez.Agent1 object; every method takes calls of BlueZ only and asks the policy.
func agent(owner func() string, policy func(string, bridgeble.ObjectPath) error) map[string]any {
	ask := func(sender dbus.Sender, method string, device dbus.ObjectPath) *dbus.Error {
		if string(sender) != owner() {
			return dbus.NewError("org.bluez.Error.Rejected", []any{"Only BlueZ may call this"})
		}
		err := policy(method, bridgeble.ObjectPath(device))
		if err == nil {
			return nil
		}
		name, message := "org.bluez.Error.Rejected", err.Error()
		var e *bridgeble.BusError
		if errors.As(err, &e) {
			name = e.Name
		}
		return dbus.NewError(name, []any{message})
	}
	return map[string]any{
		"Release":              func(s dbus.Sender) *dbus.Error { return ask(s, "Release", "") },
		"Cancel":               func(s dbus.Sender) *dbus.Error { return ask(s, "Cancel", "") },
		"RequestAuthorization": func(s dbus.Sender, d dbus.ObjectPath) *dbus.Error { return ask(s, "RequestAuthorization", d) },
		"AuthorizeService": func(s dbus.Sender, d dbus.ObjectPath, _ string) *dbus.Error {
			return ask(s, "AuthorizeService", d)
		},
		"RequestConfirmation": func(s dbus.Sender, d dbus.ObjectPath, _ uint32) *dbus.Error {
			return ask(s, "RequestConfirmation", d)
		},
		"RequestPinCode": func(s dbus.Sender, d dbus.ObjectPath) (string, *dbus.Error) {
			return "", ask(s, "RequestPinCode", d)
		},
		"RequestPasskey": func(s dbus.Sender, d dbus.ObjectPath) (uint32, *dbus.Error) {
			return 0, ask(s, "RequestPasskey", d)
		},
	}
}

func (b *bus) ExportAgent(path bridgeble.ObjectPath, policy func(string, bridgeble.ObjectPath) error) error {
	return b.conn.ExportMethodTable(agent(b.ownerName, policy), dbus.ObjectPath(path), bridgeble.AgentInterface)
}

func (b *bus) Close() error {
	close(b.done)
	return b.conn.Close()
}
