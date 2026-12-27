package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	bridgeble "github.com/trueforge-org/dexafix/pkg/yow/bridge/ble"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// noRSSI is what CoreBluetooth reports when it does not know the signal strength.
const noRSSI = 127

// ScanSink takes the advertisements of one scan.
type ScanSink struct {
	mu    sync.Mutex
	found func(bridgeble.Advertisement) // nil once the scan is over
}

// Found reports one advertisement. name may be empty, serviceUUIDs are separated by commas, and an
// rssi of 127 is an unknown one.
func (s *ScanSink) Found(deviceID, name, serviceUUIDs string, rssi int) {
	defer swallow()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.found == nil {
		return // late: the scan is over
	}
	a := bridgeble.Advertisement{ID: deviceID, Name: name, Services: list(serviceUUIDs)}
	if rssi != noRSSI {
		a.RSSI = &rssi
	}
	s.found(a)
}

func (s *ScanSink) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.found = nil
}

// LinkEvents is told about one connection.
type LinkEvents struct {
	gone atomic.Bool
	lost func()
}

// Disconnected reports that the link is lost or was closed. It may be called more than once, before
// Connect returned too.
func (e *LinkEvents) Disconnected() {
	defer swallow()
	if !e.gone.Swap(true) {
		e.lost()
	}
}

// NotifySink takes the notifications of one subscription.
type NotifySink struct {
	events  *LinkEvents
	receive func([]byte)
}

// Notify is one notification.
func (s *NotifySink) Notify(data []byte) {
	defer swallow()
	if !s.events.gone.Load() {
		s.receive(slices.Clone(data))
	}
}

// swallow keeps a panic from crossing into the app, which it would end.
func swallow() { _ = recover() }

// list splits a list of UUIDs.
func list(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}

// guard runs a call into the app and makes an error of a panic.
func guard(call func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("Bluetooth failed: %v", p)
		}
	}()
	return call()
}

var (
	errScanTimeout    = errors.New("Bluetooth did not start to scan")
	errConnectTimeout = errors.New("The scale did not answer; put it back in setup mode, scan and connect again")
	errNoPeripheral   = errors.New("Bluetooth returned no connection")
)

// radio is a Radio as pkg/yow/bridge/ble takes it.
type radio struct {
	r       Radio
	timings bridgeble.Timings // of the calls that ble.Central does not bound, and of Connect
}

func (a radio) Scan(ctx context.Context, found func(bridgeble.Advertisement)) error {
	sink := &ScanSink{found: found}
	defer sink.close()
	var services []string
	for _, s := range scale.WPPServices() {
		services = append(services, s.Service)
	}
	stop := func() {
		_ = guard(func() error { a.r.StopScan(); return nil })
	}
	// A start that is given up on is stopped when it returns after all.
	var mu sync.Mutex
	abandoned := false
	started := make(chan error, 1)
	go func() {
		err := guard(func() error { return a.r.StartScan(strings.Join(services, ","), sink) })
		mu.Lock()
		defer mu.Unlock()
		if abandoned {
			stop()
		}
		started <- err
	}()
	timeout := time.NewTimer(a.timings.Connect)
	defer timeout.Stop()
	var gaveUp error
	select {
	case err := <-started:
		if err != nil {
			return err
		}
		<-ctx.Done()
		a.within(stop)
		return nil
	case <-timeout.C:
		gaveUp = errScanTimeout
	case <-ctx.Done():
		gaveUp = ctx.Err()
	}
	mu.Lock()
	defer mu.Unlock()
	abandoned = true
	if len(started) > 0 { // it returned meanwhile
		a.within(stop)
	}
	return gaveUp
}

// within runs a clean-up call and stops waiting for it after a short time.
func (a radio) within(call func()) {
	done := make(chan struct{})
	go func() { defer close(done); call() }()
	select {
	case <-done:
	case <-time.After(a.timings.Short):
	}
}

func (a radio) Connect(ctx context.Context, id string, lost func()) (bridgeble.Peripheral, error) {
	events := &LinkEvents{lost: lost}
	type result struct {
		p   Peripheral
		err error
	}
	done := make(chan result)
	gone := make(chan struct{})
	go func() {
		var p Peripheral
		err := guard(func() (err error) { p, err = a.r.Connect(id, events); return err })
		if err == nil && p == nil {
			err = errNoPeripheral
		}
		select {
		case done <- result{p, err}:
		case <-gone:
			if err == nil { // connected too late: undo it
				(&peripheral{p: p, events: events}).Disconnect()
			}
		}
	}()
	timeout := time.NewTimer(a.timings.Connect)
	defer timeout.Stop()
	var gaveUp error
	select {
	case r := <-done:
		if r.err != nil {
			return nil, r.err
		}
		return &peripheral{p: r.p, events: events, timings: a.timings}, nil
	case <-timeout.C:
		gaveUp = errConnectTimeout
	case <-ctx.Done():
		gaveUp = ctx.Err()
	}
	close(gone)
	a.within(func() { _ = guard(func() error { a.r.CancelConnect(id); return nil }) })
	return nil, gaveUp
}

// peripheral is a Peripheral as ble takes it, and its characteristic.
type peripheral struct {
	p       Peripheral
	events  *LinkEvents
	timings bridgeble.Timings
}

func (p *peripheral) Services(context.Context) (services []string, err error) {
	var wanted []string
	for _, s := range scale.WPPServices() {
		wanted = append(wanted, s.Service)
	}
	err = guard(func() error {
		if err := p.p.Discover(strings.Join(wanted, ",")); err != nil {
			return err
		}
		services = list(p.p.Services())
		return nil
	})
	return services, err
}

func (p *peripheral) Characteristic(_ context.Context, service, uuid string) (c bridgeble.Characteristic, found bool, err error) {
	err = guard(func() error { found = p.p.HasCharacteristic(service, uuid); return nil })
	if !found {
		return nil, false, err
	}
	return &characteristic{p, service, uuid}, true, nil
}

var errNoMTU = errors.New("Bluetooth did not say how much it can write")

func (p *peripheral) MTU(bridgeble.Characteristic) (int, error) {
	type result struct {
		mtu int
		err error
	}
	done := make(chan result, 1)
	go func() {
		var mtu int
		err := guard(func() error { mtu = p.p.MTU(); return nil })
		done <- result{mtu, err}
	}()
	select {
	case r := <-done:
		return r.mtu, r.err
	case <-time.After(p.timings.Short):
		return 0, errNoMTU
	}
}

// Pair does nothing: CoreBluetooth pairs by itself, and ble.Central asks on Windows only.
func (p *peripheral) Pair(context.Context) error { return nil }

func (p *peripheral) Disconnect() error {
	err := guard(func() error { p.p.Disconnect(); return nil })
	p.events.gone.Store(true) // nothing more is taken from this link; ble reports the loss itself
	return err
}

type characteristic struct {
	p             *peripheral
	service, uuid string
}

func (c *characteristic) Notify(_ context.Context, receive func([]byte)) error {
	sink := &NotifySink{events: c.p.events, receive: receive}
	return guard(func() error { return c.p.p.Subscribe(c.service, c.uuid, sink) })
}

func (c *characteristic) Write(data []byte) error {
	return guard(func() error { return c.p.p.Write(c.service, c.uuid, data) })
}
