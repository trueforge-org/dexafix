// Package bridgeble is the Go translation of YourOwnWeigh's Bluetooth LE transports
// (bridge/src/yow_bridge/transports/ble.py and bluez.py): how a scale is found, connected, paired and
// written to. It drives no radio itself: Central does so over the small Radio interface and BlueZ
// over the D-Bus interface Bus, which the program in bridge/ implements with the libraries of each
// system. So the order of the steps, the refusals and the waits are the same everywhere and are tested
// here, without Bluetooth.
package bridgeble

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// Timings are how long each call of the system may take. No platform library can be trusted to
// return.
type Timings struct {
	Connect    time.Duration
	Discover   time.Duration // for the services and characteristics
	Pair       time.Duration
	Notify     time.Duration // to subscribe
	Write      time.Duration // for one write
	Disconnect time.Duration
	Short      time.Duration // for a clean-up and a small question
	Poll       time.Duration // between two looks at what is being waited for
	MTUPolls   int           // looks for a late MTU
	Settle     time.Duration // after BlueZ's temporary notification handle
	ScanEvery  time.Duration // between two looks at what BlueZ discovered
}

// DefaultTimings returns YOW's timings.
func DefaultTimings() Timings {
	return Timings{Connect: 30 * time.Second, Discover: 30 * time.Second, Pair: time.Minute, Notify: 30 * time.Second,
		Write: 30 * time.Second, Disconnect: 10 * time.Second, Short: 3 * time.Second, Poll: 100 * time.Millisecond,
		MTUPolls: 50, Settle: 50 * time.Millisecond, ScanEvery: 500 * time.Millisecond}
}

// The candidate model and name YOW gives every scale of a scan; the probe finds the real one.
const (
	candidateModel = "WBS06"
	unnamed        = "Unnamed Body Scale"
)

func failure(message string) error { return &scale.Error{Kind: scale.ValueError, Message: message} }

var (
	errScanAgain = failure("Scan again before connecting to this scale")
	errNoAnswer  = failure("The scale did not answer; put it back in setup mode, scan and connect again")
	errNoWPP     = "A recognised Withings WPP service and characteristic were not found"
	errWinPair   = failure("Windows could not pair with the scale; remove it in Settings > Bluetooth & devices and retry in setup mode")
)

func candidate(id, name string, rssi *int, services []string) scale.Candidate {
	present := name != ""
	if name == "" {
		name = unnamed
	}
	return scale.Candidate{DeviceID: id, Name: name, RSSI: rssi, ModelCandidate: candidateModel, Presence: "seen",
		AdvertisedServices: services, NamePresent: present}
}

// bounded runs a call of the system that cannot be interrupted, and gives up after timeout or when
// ctx ends. late, which may be nil, gets the result of a call that succeeded after that, to undo it.
// A panic in the call, which runs a system's library, is an error of that step: it must not end the
// program, least of all during a firmware update.
func bounded[T any](ctx context.Context, timeout time.Duration, call func() (T, error), late func(T)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	type result struct {
		value T
		err   error
	}
	done := make(chan result)
	gone := make(chan struct{})
	go func() {
		value, err := guarded(call)
		select {
		case done <- result{value, err}:
		case <-gone:
			if err == nil && late != nil {
				late(value)
			}
		}
	}()
	select {
	case r := <-done:
		return r.value, r.err
	case <-ctx.Done():
		close(gone)
		var none T
		return none, ctx.Err()
	}
}

// guarded runs a call and makes an error of a panic in it.
func guarded[T any](call func() (T, error)) (value T, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("The Bluetooth of this computer failed: %v", v)
		}
	}()
	return call()
}

func run(ctx context.Context, timeout time.Duration, call func() error) error {
	_, err := bounded(ctx, timeout, func() (struct{}, error) { return struct{}{}, call() }, nil)
	return err
}

// pause waits for d and reports false when ctx ended first.
func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// link is a scale.Transport made of functions.
type link struct {
	write    func(context.Context, []byte) error
	shut     func() error
	maxWrite int
	info     scale.TransportInfo
}

func (l *link) Write(ctx context.Context, data []byte) error { return l.write(ctx, slices.Clone(data)) }
func (l *link) Close() error                                 { return l.shut() }
func (l *link) MaxWrite() int                                { return l.maxWrite }
func (l *link) Info() scale.TransportInfo                    { return l.info }

// once makes the callback of a lost link fire one time only, whether the system or Close said so
// first.
func once(f func()) func() {
	var o sync.Once
	return func() { o.Do(f) }
}

func sameUUID(a, b string) bool { return strings.EqualFold(a, b) }

// withingsModels names the models that are known to have no support, by the model number that is the
// fourth group of a WPP service UUID.
var withingsModels = map[uint64]string{}

// noWPP is the error of a scale without a known WPP pair. A Withings service of another model says
// which scale it is, which helps more than the message about the pair.
func noWPP(services []string, suffix string) error {
	for _, s := range services {
		s = strings.ToLower(s)
		model, ok := strings.CutPrefix(s, "00000020-5749-5448-")
		if !ok {
			continue
		}
		model, ok = strings.CutSuffix(model, "-000000000000")
		if !ok || slices.ContainsFunc(scale.WPPServices(), func(k scale.WPPService) bool { return sameUUID(k.Service, s) }) {
			continue
		}
		n, err := strconv.ParseUint(model, 16, 16)
		if err != nil || n == 0 {
			continue
		}
		name, ok := withingsModels[n]
		if !ok {
			name = fmt.Sprintf("Withings model %d", n)
		}
		return failure("This is a " + name + ", which is not supported: there is no firmware for it, so it stays with Withings")
	}
	return failure(errNoWPP + suffix)
}

func since(t time.Time) time.Duration { return time.Since(t).Round(time.Millisecond) }

// logServices tells what a scale without a known WPP pair did list, one line each, so that a report of
// it says whether discovery gave nothing or something else.
func logServices(logf func(string, ...any), services []string) {
	if len(services) == 0 {
		logf("The scale listed no services")
	}
	for _, s := range services {
		logf("The scale listed service %s", s)
	}
}
