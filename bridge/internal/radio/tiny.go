//go:build windows || (darwin && !ios)

package radio

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"tinygo.org/x/bluetooth"

	bridgeble "github.com/trueforge-org/dexafix/pkg/yow/bridge/ble"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// The adapter of tinygo.org/x/bluetooth is one for the process: its state is kept here.
var tiny struct {
	mu      sync.Mutex
	enabled bool
	lost    map[string]func() // by device id
	reason  map[string]error  // why the system ended the last link, by device id
	seen    map[string]bluetooth.Address
}

var (
	central     *bridgeble.Central
	centralOnce sync.Once
)

func lowEnergy(logf func(string, ...any)) scale.Backend {
	// One for the process: only it knows the devices of its last scan.
	centralOnce.Do(func() { central = &bridgeble.Central{Radio: tinyRadio{}, Windows: windows, Logf: logf} })
	return central
}

func unfiltered() scale.Backend {
	return &bridgeble.Central{Radio: tinyRadio{}, Windows: windows, All: true}
}

func enable() error {
	tiny.mu.Lock()
	defer tiny.mu.Unlock()
	if tiny.enabled {
		return nil
	}
	if err := bluetooth.DefaultAdapter.Enable(); err != nil {
		message := errors.New("Bluetooth is not available. Turn it on and allow this program to use it. " + err.Error())
		// TinyGo v0.17.0 returns this untyped error for CBManagerStateUnauthorized.
		// Keep the desktop bridge's message; let the diagnostics CLI classify it.
		if !windows && err.Error() == "bluetooth is not authorized for this app" {
			return scanAccessDenied{message}
		}
		return message
	}
	tiny.lost, tiny.seen, tiny.reason = map[string]func(){}, map[string]bluetooth.Address{}, map[string]error{}
	bluetooth.DefaultAdapter.SetConnectionStateHandler(func(d bluetooth.Device, state bluetooth.ConnectionState) {
		if state.Connected {
			return
		}
		tiny.mu.Lock()
		lost := tiny.lost[d.Address.String()]
		delete(tiny.lost, d.Address.String())
		tiny.reason[d.Address.String()] = state.Err
		tiny.mu.Unlock()
		if lost != nil {
			// Not on the system's own thread: it takes the agent's locks.
			go lost()
		}
	})
	tiny.enabled = true
	return nil
}

type scanAccessDenied struct{ error }

func (scanAccessDenied) Unwrap() error { return ErrGATTDenied }

type tinyRadio struct{}

// Scan reports what the adapter hears until ctx ends, and returns once the library's scan did.
func (tinyRadio) Scan(ctx context.Context, found func(bridgeble.Advertisement)) error {
	if err := enable(); err != nil {
		return err
	}
	tiny.mu.Lock()
	clear(tiny.seen)
	tiny.mu.Unlock()
	done := make(chan error, 1)
	go func() {
		done <- bluetooth.DefaultAdapter.Scan(func(_ *bluetooth.Adapter, r bluetooth.ScanResult) {
			id := r.Address.String()
			tiny.mu.Lock()
			tiny.seen[id] = r.Address
			tiny.mu.Unlock()
			var services []string
			for _, pair := range scale.WPPServices() {
				if uuid, err := bluetooth.ParseUUID(pair.Service); err == nil && r.HasServiceUUID(uuid) {
					services = append(services, pair.Service)
				}
			}
			rssi := int(r.RSSI)
			found(bridgeble.Advertisement{ID: id, Name: r.LocalName(), Services: services, RSSI: &rssi})
		})
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	return stopScan(done)
}

// stopTinyScan keeps a late TinyGo StopScan hand-off from crashing the process if the scan has
// just completed (v0.17.0 does not synchronize StopScan with Scan closing its channel).
func stopTinyScan() (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("Bluetooth scan stop raced completion")
		}
	}()
	return bluetooth.DefaultAdapter.StopScan()
}

// stopScan asks until the scan ended. It can be asked before the scan really started, so the
// question is repeated: on Windows also after a yes, which a watcher that has not started ignores.
// On macOS a second question after a yes would be a send on a closed channel.
func stopScan(done <-chan error) error {
	deadline := time.After(10 * time.Second)
	stopped := false
	for {
		if !stopped {
			err := stopTinyScan()
			stopped = err == nil && !windows
		}
		select {
		case err := <-done:
			return err
		case <-time.After(200 * time.Millisecond):
		case <-deadline:
			return errors.New("The Bluetooth scan did not stop; turn Bluetooth off and on")
		}
	}
}

func (tinyRadio) Connect(_ context.Context, id string, lost func()) (bridgeble.Peripheral, error) {
	tiny.mu.Lock()
	address, ok := tiny.seen[id]
	if ok {
		tiny.lost[id] = lost
		delete(tiny.reason, id)
	}
	tiny.mu.Unlock()
	if !ok {
		return nil, errors.New("Scan again before connecting to this scale")
	}
	device, err := bluetooth.DefaultAdapter.Connect(address, bluetooth.ConnectionParams{
		ConnectionTimeout: bluetooth.NewDuration(25 * time.Second),
	})
	tiny.mu.Lock()
	reason := tiny.reason[id]
	tiny.mu.Unlock()
	if err = accepted(device.Address, address, err, reason); err != nil {
		tiny.mu.Lock()
		delete(tiny.lost, id)
		tiny.mu.Unlock()
		return nil, err
	}
	return &peripheral{device: device, address: address}, nil
}

type peripheral struct {
	device  bluetooth.Device
	address bluetooth.Address

	mu       sync.Mutex
	services []bluetooth.DeviceService
}

func (p *peripheral) Services(context.Context) ([]string, error) {
	// Without a filter: asking for services the scale lacks fails the call. No characteristic of
	// another service is read, which fails on a WBS13 on Windows.
	services, err := p.device.DiscoverServices(nil)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.services = services
	out := make([]string, len(services))
	for i, s := range services {
		out[i] = s.UUID().String()
	}
	return out, nil
}

func (p *peripheral) Characteristic(_ context.Context, service, uuid string) (bridgeble.Characteristic, bool, error) {
	p.mu.Lock()
	services := slices.Clone(p.services)
	p.mu.Unlock()
	for _, s := range services {
		if !strings.EqualFold(s.UUID().String(), service) {
			continue
		}
		all, err := s.DiscoverCharacteristics(nil)
		if err != nil {
			return nil, false, err
		}
		for _, c := range all {
			if strings.EqualFold(c.UUID().String(), uuid) {
				return &characteristic{c}, true, nil
			}
		}
	}
	return nil, false, nil
}

// Describe lists every service and characteristic, for the log of a scale that has no known pair. It
// is not asked for on Windows, where this fails on a WBS13.
func (p *peripheral) Describe(context.Context) []string {
	p.mu.Lock()
	services := slices.Clone(p.services)
	p.mu.Unlock()
	var out []string
	for _, s := range services {
		all, err := s.DiscoverCharacteristics(nil)
		if err != nil {
			out = append(out, "Service "+s.UUID().String()+": listing its characteristics failed: "+err.Error())
			continue
		}
		for _, c := range all {
			out = append(out, "Service "+s.UUID().String()+" has characteristic "+c.UUID().String())
		}
	}
	return out
}

func (p *peripheral) MTU(c bridgeble.Characteristic) (int, error) {
	n, err := c.(*characteristic).c.GetMTU()
	return int(n) + mtuHeader, err
}

func (p *peripheral) Disconnect() error {
	tiny.mu.Lock()
	delete(tiny.lost, p.address.String())
	tiny.mu.Unlock()
	return p.device.Disconnect()
}

type characteristic struct {
	c bluetooth.DeviceCharacteristic
}

func (c *characteristic) Notify(_ context.Context, receive func([]byte)) error {
	return c.c.EnableNotifications(func(data []byte) { receive(slices.Clone(data)) })
}

// Write is a write with response on both systems.
func (c *characteristic) Write(data []byte) error {
	_, err := c.c.Write(data)
	return err
}
