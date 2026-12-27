package bridgeclassic

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	bridgeble "github.com/trueforge-org/dexafix/pkg/yow/bridge/ble"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// The names of BlueZ on the system bus.
const (
	ifDevice         = "org.bluez.Device1"
	ifAdapter        = "org.bluez.Adapter1"
	ifAgentManager   = "org.bluez.AgentManager1"
	ifProfileManager = "org.bluez.ProfileManager1"

	serialPortUUID = "00001101-0000-1000-8000-00805f9b34fb"

	// ProfilePath is where the Serial Port client profile is exported.
	ProfilePath = bridgeble.ObjectPath("/org/dexafix/bridge/serial")
	// ProfileInterface is the interface of a profile.
	ProfileInterface = "org.bluez.Profile1"

	// The signals of BlueZ that a scan follows.
	InterfacesAdded   = "InterfacesAdded"
	InterfacesRemoved = "InterfacesRemoved"
	PropertiesChanged = "PropertiesChanged"
)

// Signal is a signal of BlueZ about an object.
type Signal struct {
	Member string // InterfacesAdded, InterfacesRemoved or PropertiesChanged
	Path   bridgeble.ObjectPath
	// Interfaces are the properties by interface: all of an added one, the changed ones of
	// PropertiesChanged, and nil for a removed one.
	Interfaces  map[string]map[string]any
	Invalidated []string // properties that are gone
}

// Profile is what BlueZ calls on a Serial Port client profile.
type Profile interface {
	// NewConnection hands over the connected RFCOMM socket. The profile owns stream from then on,
	// and closes it when it refuses it.
	NewConnection(device bridgeble.ObjectPath, stream io.ReadWriteCloser) error
	RequestDisconnection(device bridgeble.ObjectPath)
	Release()
}

// Bus is what BlueZ needs of a connection to the system bus. Every call goes to org.bluez, and only
// BlueZ's signals and calls are passed on.
type Bus interface {
	// Objects returns the managed objects of BlueZ.
	Objects(ctx context.Context) (bridgeble.Objects, error)
	// Call calls a method. The arguments are strings, ObjectPaths, Variants and map[string]Variant.
	Call(ctx context.Context, path bridgeble.ObjectPath, iface, method string, args ...any) error
	// Subscribe calls changed, one signal after the other, for every signal of BlueZ about its
	// objects, until the connection is closed. changed must not block.
	Subscribe(ctx context.Context, changed func(Signal)) error
	// ExportAgent serves an Agent1 object at path whose methods ask policy.
	ExportAgent(path bridgeble.ObjectPath, policy func(method string, device bridgeble.ObjectPath) error) error
	// ExportProfile serves a Profile1 object at path.
	ExportProfile(path bridgeble.ObjectPath, profile Profile) error
	// Done is closed when the connection ends.
	Done() <-chan struct{}
	// Close ends the connection, which drops the agent, the profile and the discovery.
	Close() error
}

// BlueZTimings are how long BlueZ may take.
type BlueZTimings struct {
	Short   time.Duration // for a quick call
	Stop    time.Duration // for StopDiscovery
	Connect time.Duration // for ConnectProfile
	Stream  time.Duration // for the socket after ConnectProfile
}

// DefaultBlueZTimings are YOW's.
func DefaultBlueZTimings() BlueZTimings {
	return BlueZTimings{Short: 10 * time.Second, Stop: 3 * time.Second, Connect: 35 * time.Second, Stream: 5 * time.Second}
}

// BlueZ is the Radio of Linux. BlueZ does the service lookup (SDP) and opens the RFCOMM channel; it
// pairs when the connection needs it. A bond is never removed.
type BlueZ struct {
	Dial    func(ctx context.Context) (Bus, error) // a new connection to the system bus
	Timings *BlueZTimings                          // nil: DefaultBlueZTimings
	Logf    func(format string, args ...any)

	mu   sync.Mutex
	seen map[string]bridgeble.ObjectPath // by address, of the last scan
}

var _ Radio = (*BlueZ)(nil)

func (b *BlueZ) timings() BlueZTimings {
	if b.Timings != nil {
		return *b.Timings
	}
	return DefaultBlueZTimings()
}

func (b *BlueZ) logf(format string, args ...any) {
	if b.Logf != nil {
		b.Logf(format, args...)
	}
}

func (b *BlueZ) call(ctx context.Context, bus Bus, timeout time.Duration, path bridgeble.ObjectPath, iface, method string, args ...any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return bus.Call(ctx, path, iface, method, args...)
}

// signals is the queue between the bus and a scan: it keeps the order and never blocks the bus.
type signals struct {
	mu      sync.Mutex
	pending []Signal
	ready   chan struct{} // holds one
}

func (q *signals) add(s Signal) {
	q.mu.Lock()
	q.pending = append(q.pending, s)
	q.mu.Unlock()
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *signals) take() []Signal {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.pending
	q.pending = nil
	return out
}

// discovery is the cache of one scan.
type discovery struct {
	adapter     bridgeble.ObjectPath
	devices     map[bridgeble.ObjectPath]map[string]any
	heard       map[bridgeble.ObjectPath]bool
	discovering bool
	found       func(path bridgeble.ObjectPath, d Device)
}

func (d *discovery) report(path bridgeble.ObjectPath) {
	props := d.devices[path]
	address, _ := props["Address"].(string)
	if address == "" {
		return
	}
	name, ok := props["Name"].(string)
	if !ok {
		name, _ = props["Alias"].(string)
	}
	out := Device{Address: address, Name: name, Seen: d.heard[path]}
	out.Paired, _ = props["Paired"].(bool)
	out.Connected, _ = props["Connected"].(bool)
	if strength, ok := props["RSSI"].(int16); ok && out.Seen {
		rssi := int(strength)
		out.RSSI = &rssi
	}
	d.found(path, out)
}

func (d *discovery) apply(s Signal) {
	props, ok := s.Interfaces[ifDevice]
	if !ok {
		return
	}
	switch s.Member {
	case InterfacesAdded:
		if !strings.HasPrefix(string(s.Path), string(d.adapter)+"/") {
			return
		}
		d.devices[s.Path] = maps.Clone(props)
		if d.discovering {
			d.heard[s.Path] = true
		}
	case PropertiesChanged:
		cached := d.devices[s.Path]
		if cached == nil {
			return
		}
		maps.Copy(cached, props)
		for _, key := range s.Invalidated {
			delete(cached, key)
		}
		// A cached pairing is not presence; an inquiry tells the signal strength.
		if _, heard := props["RSSI"]; heard && d.discovering {
			d.heard[s.Path] = true
		}
	case InterfacesRemoved:
		delete(d.devices, s.Path)
		return
	}
	d.report(s.Path)
}

// Scan runs a BR/EDR discovery until ctx ends, and reports what BlueZ knows of the adapter's devices.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#Backend.scan
func (b *BlueZ) Scan(ctx context.Context, found func(Device)) error {
	seen := map[string]bridgeble.ObjectPath{}
	b.mu.Lock()
	b.seen = seen
	b.mu.Unlock()
	bus, err := b.Dial(ctx)
	if err != nil {
		return scanError(ctx, err)
	}
	defer bus.Close()
	// Subscribe before reading the objects, and replay what came meanwhile, so that the snapshot
	// cannot erase a newer state.
	queue := &signals{ready: make(chan struct{}, 1)}
	if err := bus.Subscribe(ctx, queue.add); err != nil {
		return scanError(ctx, err)
	}
	t := b.timings()
	octx, cancel := context.WithTimeout(ctx, t.Short)
	objects, err := bus.Objects(octx)
	cancel()
	if err != nil {
		return scanError(ctx, err)
	}
	adapter, err := bridgeble.Adapter(objects)
	if err != nil {
		return err
	}
	d := &discovery{adapter: adapter, devices: map[bridgeble.ObjectPath]map[string]any{}, heard: map[bridgeble.ObjectPath]bool{},
		found: func(path bridgeble.ObjectPath, device Device) {
			b.mu.Lock()
			seen[device.Address] = path
			b.mu.Unlock()
			found(device)
		}}
	for path, interfaces := range objects {
		if props, ok := interfaces[ifDevice]; ok && strings.HasPrefix(string(path), string(adapter)+"/") {
			d.devices[path] = maps.Clone(props)
		}
	}
	drain := func() {
		for _, s := range queue.take() {
			d.apply(s)
		}
	}
	drain()
	for _, path := range slices.Sorted(maps.Keys(d.devices)) {
		d.report(path)
	}
	filter := map[string]bridgeble.Variant{"Transport": {Value: "bredr"}, "DuplicateData": {Value: true}}
	if err := b.call(ctx, bus, t.Short, adapter, ifAdapter, "SetDiscoveryFilter", filter); err != nil {
		return scanError(ctx, err)
	}
	drain()
	d.discovering = true
	if err := b.call(ctx, bus, t.Short, adapter, ifAdapter, "StartDiscovery"); err != nil {
		return scanError(ctx, err)
	}
	defer func() {
		// The adapter may have been switched off or unplugged.
		if err := b.call(context.Background(), bus, t.Stop, adapter, ifAdapter, "StopDiscovery"); err != nil {
			b.logf("Stopping Classic discovery failed: %v", err)
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-bus.Done():
			return fmt.Errorf("Bluetooth scan failed: the connection to the system bus ended")
		case <-queue.ready:
			drain()
		}
	}
}

// scanError is nil for what failed because the scan ended.
func scanError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	return fmt.Errorf("Bluetooth scan failed: %w", err)
}

// Open registers a pairing agent and a Serial Port client profile for one device and lets BlueZ
// connect it. The connection to the bus lives as long as the channel.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#Backend.connect
func (b *BlueZ) Open(ctx context.Context, address string) (Conn, error) {
	b.mu.Lock()
	path, known := b.seen[address]
	b.mu.Unlock()
	if !known {
		return nil, errScanAgain
	}
	bus, err := b.Dial(ctx)
	if err != nil {
		return nil, fmt.Errorf("Could not reach the Bluetooth service: %w", err)
	}
	c := &serialConn{bus: bus, path: path, opened: make(chan struct{}), closed: make(chan struct{}), logf: b.logf}
	if err := b.connect(ctx, c); err != nil {
		_ = c.Close()
		return nil, err
	}
	go c.watchBus()
	return c, nil
}

func (b *BlueZ) connect(ctx context.Context, c *serialConn) error {
	t := b.timings()
	if err := c.bus.ExportProfile(ProfilePath, c); err != nil {
		return err
	}
	// The policy's refusal says what the user has to do, which BlueZ's error does not.
	var mu sync.Mutex
	var refused error
	policy := bridgeble.PairingPolicy(c.path)
	err := c.bus.ExportAgent(bridgeble.AgentPath, func(method string, device bridgeble.ObjectPath) error {
		err := policy(method, device)
		if err != nil && device == c.path {
			mu.Lock()
			refused = err
			mu.Unlock()
		}
		return err
	})
	if err != nil {
		return err
	}
	if err := b.call(ctx, c.bus, t.Short, "/org/bluez", ifAgentManager, "RegisterAgent", bridgeble.AgentPath, "NoInputNoOutput"); err != nil {
		return err
	}
	options := map[string]bridgeble.Variant{
		"Name": {Value: "DexaFix scale"}, "Role": {Value: "client"},
		"RequireAuthentication": {Value: false}, "RequireAuthorization": {Value: false}, "AutoConnect": {Value: false},
	}
	if err := b.call(ctx, c.bus, t.Short, "/org/bluez", ifProfileManager, "RegisterProfile", ProfilePath, serialPortUUID, options); err != nil {
		return err
	}
	if err := b.call(ctx, c.bus, t.Connect, c.path, ifDevice, "ConnectProfile", serialPortUUID); err != nil {
		mu.Lock()
		defer mu.Unlock()
		if refused != nil {
			return &scale.Error{Kind: scale.ConnectionError, Message: refused.Error()}
		}
		return err
	}
	wait, cancel := context.WithTimeout(ctx, t.Stream)
	defer cancel()
	select {
	case <-c.opened:
	case <-wait.Done():
		return wait.Err()
	}
	if c.current() == nil {
		return &scale.Error{Kind: scale.ConnectionError, Message: "The scale's serial connection closed while connecting"}
	}
	return nil
}

// serialConn is the Conn of BlueZ, and the profile that receives its socket.
type serialConn struct {
	bus  Bus
	path bridgeble.ObjectPath
	logf func(format string, args ...any)

	opened chan struct{} // closed with the socket, or when the Conn ends without one
	closed chan struct{}

	mu     sync.Mutex
	stream io.ReadWriteCloser
	ended  bool
}

var (
	_ Conn    = (*serialConn)(nil)
	_ Profile = (*serialConn)(nil)
)

var errUnexpected = &bridgeble.BusError{Name: "org.bluez.Error.Rejected", Message: "Unexpected serial connection"}

// NewConnection takes the socket of the chosen device, once; any other is closed.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#Profile.NewConnection
func (c *serialConn) NewConnection(device bridgeble.ObjectPath, stream io.ReadWriteCloser) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if device != c.path || c.ended || c.stream != nil {
		_ = stream.Close()
		return errUnexpected
	}
	c.stream = stream
	close(c.opened)
	return nil
}

// RequestDisconnection closes the channel of the chosen device.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#Profile.RequestDisconnection
func (c *serialConn) RequestDisconnection(device bridgeble.ObjectPath) {
	if device == c.path {
		c.end()
	}
}

// Release is BlueZ dropping the profile.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#Profile.Release
func (c *serialConn) Release() { c.end() }

// end closes the socket, which makes Read and Write return. The bus stays until Close: end may run
// inside a call of the bus.
func (c *serialConn) end() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended {
		return
	}
	c.ended = true
	if c.stream == nil {
		close(c.opened)
		return
	}
	if err := c.stream.Close(); err != nil {
		c.logf("Closing the serial socket failed: %v", err)
	}
}

// watchBus ends the channel with the connection that holds its profile and agent.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#Transport.watch_bus
func (c *serialConn) watchBus() {
	select {
	case <-c.bus.Done():
		c.end()
	case <-c.closed:
	}
}

func (c *serialConn) current() io.ReadWriteCloser {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended {
		return nil
	}
	return c.stream
}

// Read returns io.EOF when the channel was closed, by either side.
func (c *serialConn) Read(p []byte) (int, error) {
	stream := c.current()
	if stream == nil {
		return 0, io.EOF
	}
	n, err := stream.Read(p)
	if err != nil && c.current() == nil {
		err = io.EOF
	}
	return n, err
}

func (c *serialConn) Write(p []byte) (int, error) {
	stream := c.current()
	if stream == nil {
		return 0, errClosed
	}
	return stream.Write(p)
}

// Close closes the socket and drops the profile and the agent with the connection.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#Transport.close
func (c *serialConn) Close() error {
	c.end()
	close(c.closed)
	return c.bus.Close()
}

// MaxWrite is YOW's: the kernel splits the stream at the frame size of the channel.
func (c *serialConn) MaxWrite() int { return 516 }
