package bridgeble

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// Advertisement is one packet, or what a system knows of a device, during a scan.
type Advertisement struct {
	ID       string // what Connect takes: an address, or on macOS the system's own id
	Name     string // "" when the device told none
	Services []string
	RSSI     *int
}

// Radio is the Bluetooth of a system that pairs by itself or through Peripheral.Pair: WinRT and
// CoreBluetooth.
type Radio interface {
	// Scan reports advertisements until ctx ends, and returns once the radio is free again.
	Scan(ctx context.Context, found func(Advertisement)) error
	// Connect opens a device of the last scan. lost is called when the link is lost.
	Connect(ctx context.Context, id string, lost func()) (Peripheral, error)
}

// Peripheral is a connected device.
type Peripheral interface {
	// Services lists the UUIDs of the device's services. It must not fail because of a service that
	// is not asked for: WinRT fails a whole discovery of a WBS13 for one of those.
	Services(ctx context.Context) ([]string, error)
	// Characteristic returns a characteristic of a service; found is false when there is none.
	Characteristic(ctx context.Context, service, uuid string) (c Characteristic, found bool, err error)
	// MTU is the negotiated ATT MTU as known now.
	MTU(c Characteristic) (int, error)
	// Pair pairs with the device, for a system that does not do so by itself.
	Pair(ctx context.Context) error
	// Disconnect ends the link. It may be called once.
	Disconnect() error
}

// Characteristic is the one WPP speaks over.
type Characteristic interface {
	// Notify subscribes; receive must not keep the bytes.
	Notify(ctx context.Context, receive func([]byte)) error
	// Write is one write with response.
	Write(data []byte) error
}

// describer is a Peripheral that can also list what else it has, for the log of a scale that has no
// known pair.
type describer interface {
	Describe(ctx context.Context) []string
}

// Central is the scale.Backend of a Radio. A Central holds the devices of its last scan: a new scan
// forgets them, and only they can be connected.
type Central struct {
	Radio Radio
	// Windows: wait for the MTU exchange to end, pair when a subscription is refused, and say what
	// helps when the scale does not answer.
	Windows bool
	Timings *Timings // nil: DefaultTimings
	Logf    func(format string, args ...any)
	// All reports every device that advertises, not only what may be a scale. For local diagnostics.
	All bool

	mu   sync.Mutex
	seen []string
}

var _ scale.Backend = (*Central)(nil)

func (c *Central) timings() Timings {
	if c.Timings != nil {
		return *c.Timings
	}
	return DefaultTimings()
}

func (c *Central) logf(format string, args ...any) {
	if c.Logf != nil {
		c.Logf(format, args...)
	}
}

// Scan reports the scales that advertise until ctx ends.
//
// yow:mirror bridge/src/yow_bridge/transports/ble.py#Backend.scan
func (c *Central) Scan(ctx context.Context, found func(scale.Candidate)) error {
	c.mu.Lock()
	c.seen = nil
	c.mu.Unlock()
	names := map[string]string{}
	err := c.Radio.Scan(ctx, func(a Advertisement) {
		c.mu.Lock()
		// A later packet may carry the name or the services an earlier one lacked.
		if a.Name != "" {
			names[a.ID] = a.Name
		}
		name := names[a.ID]
		known := slices.Contains(c.seen, a.ID)
		if !known && !c.All && !scale.ScaleCandidate(name, a.Services) {
			c.mu.Unlock()
			return
		}
		if !known {
			c.seen = append(c.seen, a.ID)
		}
		c.mu.Unlock()
		if !known {
			c.logf("Scan found %q (%s), advertised services %v", name, a.ID, a.Services)
		}
		found(candidate(a.ID, name, a.RSSI, a.Services))
	})
	if ctx.Err() != nil {
		return nil // the end of ctx ends a scan
	}
	return err
}

// Connect opens the link, finds the WPP characteristic and subscribes to it.
//
// yow:mirror bridge/src/yow_bridge/transports/ble.py#Backend.connect
func (c *Central) Connect(ctx context.Context, deviceID string, receive func([]byte), disconnected func()) (scale.Transport, error) {
	c.mu.Lock()
	known := slices.Contains(c.seen, deviceID)
	c.mu.Unlock()
	if !known {
		return nil, errScanAgain
	}
	t := c.timings()
	lost := once(disconnected)
	undo := func(p Peripheral) { _ = run(context.Background(), t.Disconnect, p.Disconnect) }
	started := time.Now()
	c.logf("Connecting to %s", deviceID)
	p, err := bounded(ctx, t.Connect, func() (Peripheral, error) { return c.Radio.Connect(ctx, deviceID, lost) }, undo)
	if err != nil {
		c.logf("Connecting failed after %s: %v (%T)", since(started), err, err)
		return nil, c.unreachable(ctx, err)
	}
	c.logf("Connected after %s", since(started))
	transport, err := c.open(ctx, p, receive)
	if err != nil {
		c.logf("Setting up the link failed after %s: %v (%T)", since(started), err, err)
		undo(p)
		return nil, err
	}
	c.logf("Ready after %s, profile %s, writes of up to %d bytes", since(started), transport.info.WPPProfile, transport.maxWrite)
	var closing sync.Once
	var closeErr error
	transport.shut = func() error {
		closing.Do(func() {
			closeErr = run(context.Background(), t.Disconnect, p.Disconnect)
			lost()
		})
		return closeErr
	}
	return transport, nil
}

// unreachable is the error of a device that could not be connected or asked for its services.
func (c *Central) unreachable(ctx context.Context, err error) error {
	if ctx.Err() == nil && c.Windows {
		c.logf("Connecting failed: %v", err)
		return errNoAnswer
	}
	return err
}

// findWPP returns the first known WPP pair the device exposes.
//
// yow:mirror bridge/src/yow_bridge/transports/ble.py#find_wpp
func (c *Central) findWPP(ctx context.Context, p Peripheral) (scale.WPPService, Characteristic, error) {
	t := c.timings()
	c.logf("Discovering services")
	services, err := bounded(ctx, t.Discover, func() ([]string, error) { return p.Services(ctx) }, nil)
	if err != nil {
		c.logf("Discovering services failed: %v (%T)", err, err)
		return scale.WPPService{}, nil, c.unreachable(ctx, err)
	}
	c.logf("The scale listed %d services: %v", len(services), services)
	for _, pair := range scale.WPPServices() {
		if !slices.ContainsFunc(services, func(u string) bool { return sameUUID(u, pair.Service) }) {
			continue
		}
		type answer struct {
			c     Characteristic
			found bool
		}
		a, err := bounded(ctx, t.Discover, func() (answer, error) {
			ch, found, err := p.Characteristic(ctx, pair.Service, pair.Characteristic)
			return answer{ch, found}, err
		}, nil)
		if err != nil {
			c.logf("Discovering the characteristics of %s failed: %v (%T)", pair.Service, err, err)
			return scale.WPPService{}, nil, c.unreachable(ctx, err)
		}
		if a.found {
			return pair, a.c, nil
		}
		c.logf("Service %s has no characteristic %s", pair.Service, pair.Characteristic)
	}
	logServices(c.logf, services)
	// Windows fails when asked for the characteristics of some of a WBS13's services.
	if d, ok := p.(describer); ok && !c.Windows {
		lines, err := bounded(ctx, t.Discover, func() ([]string, error) { return d.Describe(ctx), nil }, nil)
		if err != nil {
			c.logf("Listing the characteristics failed: %v", err)
		}
		for _, line := range lines {
			c.logf("%s", line)
		}
	}
	return scale.WPPService{}, nil, noWPP(services, "")
}

// yow:mirror bridge/src/yow_bridge/transports/ble.py#Backend.connect
func (c *Central) open(ctx context.Context, p Peripheral, receive func([]byte)) (*link, error) {
	t := c.timings()
	pair, ch, err := c.findWPP(ctx, p)
	if err != nil {
		return nil, err
	}
	c.logf("Using service %s, characteristic %s", pair.Service, pair.Characteristic)
	mtu, err := p.MTU(ch)
	if err != nil {
		c.logf("Reading the MTU failed: %v", err)
		return nil, err
	}
	c.logf("ATT MTU %d; subscribing to notifications", mtu)
	if c.Windows {
		// WinRT reports the default 23 until the MTU exchange ends, about 1.5 s after connecting.
		// Reading it early capped a transfer at 20-byte writes.
		for range t.MTUPolls {
			if mtu > 23 || !pause(ctx, t.Poll) {
				break
			}
			if mtu, err = p.MTU(ch); err != nil {
				return nil, err
			}
		}
		c.logf("Windows negotiated ATT MTU %d", mtu)
	}
	notify := func() error {
		return run(ctx, t.Notify, func() error { return ch.Notify(ctx, receive) })
	}
	if err := notify(); err != nil {
		// The WPP characteristic is protected. macOS pairs implicitly; WinRT may not.
		if !c.Windows || errors.Is(err, context.Canceled) {
			c.logf("Subscribing failed: %v (%T)", err, err)
			return nil, err
		}
		c.logf("Notify refused (%v); pairing with Windows", err)
		if err := run(ctx, t.Pair, func() error { return p.Pair(ctx) }); err != nil {
			c.logf("Pairing failed: %v", err)
			return nil, errWinPair
		}
		c.logf("Paired with Windows; enabling notifications")
		if err := notify(); err != nil {
			return nil, fmt.Errorf("Could not enable notifications: %w", err)
		}
	}
	return &link{
		maxWrite: scale.MaxWriteForMTU(mtu),
		info:     pair.Info(),
		write: func(ctx context.Context, data []byte) error {
			return run(ctx, t.Write, func() error { return ch.Write(data) })
		},
	}, nil
}
