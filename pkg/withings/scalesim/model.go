// Package scalesim simulates a scale (a Withings WBS08, WBS13, WBS05, WBS05S, WBS04, WBS06, WS-30 or
// WS-50) for tests. WBS08 is synthetic and does not imply a way to connect stock firmware; the
// other models simulate YOW firmware. It plays a call order against a server,
// uploads scripted weigh-ins, checks the replies, and behaves like the firmware's HTTP and TLS
// client (design sections 22 and 23).
//
// The package is test support. It is independent of the code under test on purpose: it imports
// no other package of this module, and it builds its requests (form encoding, JSON,
// hashes) and parses its replies on its own, from YOW's sources (scale_api.ts, the capture tools).
// Production code must not import it (pkg/yow/boundary_test.go).
package scalesim

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// Model is a scale model.
type Model string

// The supported models (design section 2).
const (
	WBS08  Model = "WBS08"
	WBS13  Model = "WBS13"
	WBS05  Model = "WBS05"
	WBS05S Model = "WBS05S"
	WBS04  Model = "WBS04"
	WBS06  Model = "WBS06"
	WS30   Model = "WS30"
	WS50   Model = "WS50"
)

// Models lists models with simulated YOW bridge setup. WBS08 is server-only.
func Models() []Model {
	return []Model{WBS13, WBS05, WBS05S, WBS04, WBS06, WS30, WS50}
}

// spec is what differs between models: the hash, the transport and the call order.
type spec struct {
	sha256   bool // SHA-256 login (else MD5, WS-30 and WS-50)
	httpOnly bool // the TLS stack of WS-30 and WS-50 cannot be patched: HTTP only
	stock    int  // the stock firmware number, sent as appliver by the WBS13
	fw       int  // the YOW firmware number, sent as currentfw
	mfgid    int
	hostMax  int
	query    bool // appends ?appliver=..&appname=..&apppfm=device (WBS13)
	event    bool // fires /v2/event type 116 (WBS13)
	weather  bool // asks /v2/weather (WS-30, WS-50)
	content  bool // asks /v2/screen getcontentbydeviceid (WBS13)
	full     bool // /v2/measure, /v2/screen and /v2/feature after the upload
}

var specs = map[Model]spec{
	// The transport limits and YOW-style server calls are synthetic assumptions, not a hardware trace.
	WBS08:  {sha256: true, stock: 3201, fw: 3201, mfgid: 262153, hostMax: 48, query: true, full: true, content: true},
	WBS13:  {sha256: true, stock: 1311, fw: 103, mfgid: 262153, hostMax: 48, query: true, event: true, content: true, full: true},
	WBS05:  {sha256: true, stock: 1651, fw: 100, mfgid: 262153, hostMax: 48, full: true},
	WBS05S: {sha256: true, stock: 171, fw: 100, mfgid: 262153, hostMax: 48, full: true},
	WBS04:  {sha256: true, stock: 2231, fw: 100, mfgid: 262153, hostMax: 48, full: true},
	WBS06:  {sha256: true, stock: 1181, fw: 127, mfgid: 262153, hostMax: 48, full: true},
	WS30:   {httpOnly: true, stock: 921, fw: 102, mfgid: 262153, hostMax: 59, weather: true},
	WS50:   {httpOnly: true, stock: 1721, fw: 1023, mfgid: 262153, hostMax: 59, weather: true},
}

// ParseModel accepts a model name in any case, with or without a hyphen ("ws-30").
func ParseModel(s string) (Model, error) {
	m := Model(strings.ToUpper(strings.ReplaceAll(s, "-", "")))
	if _, ok := specs[m]; !ok {
		return "", fmt.Errorf("scalesim: unknown model %q", s)
	}
	return m, nil
}

// FakeClock is a clock that only moves when told to, so nothing sleeps.
type FakeClock struct {
	mu sync.Mutex
	t  time.Time
}

// NewFakeClock starts a clock at t.
func NewFakeClock(t time.Time) *FakeClock { return &FakeClock{t: t} }

// Now returns the time of the clock.
func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// Advance moves the clock forward.
func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}
