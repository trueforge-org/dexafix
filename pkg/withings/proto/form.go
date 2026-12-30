// Package scaleproto is the pure core of the YOW scale protocol (the Withings scale protocol that a
// scale on YOW firmware speaks to its host): form parsing, the login hash, the measure groups, the
// time-zone triplet, the roster, the replies and their HTTP framing. It does no I/O and imports the
// standard library, pkg/withings/model and the pure packages of pkg/yow only. The gateway and the backend of the YOW feature use it.
package scaleproto

import (
	"errors"
	"strings"
	"unicode/utf8"

	_ "time/tzdata" // the zone database travels with the binary: a container may have none
)

// MaxBody is the largest request body a scale may send: 128 KiB.
const MaxBody = 128 * 1024

// ErrTooLarge is returned for a body over MaxBody (HTTP 413).
var ErrTooLarge = errors.New("body too large")

// Form is the merged query and form body of a scale request. A key may repeat.
type Form struct {
	keys []string
	vals map[string][]string
}

func (f *Form) add(k, v string) {
	if f.vals == nil {
		f.vals = map[string][]string{}
	}
	if _, ok := f.vals[k]; !ok {
		f.keys = append(f.keys, k)
	}
	f.vals[k] = append(f.vals[k], v)
}

// Lookup returns the first value of a key, and whether the key is there.
func (f Form) Lookup(key string) (string, bool) {
	if v := f.vals[key]; len(v) > 0 {
		return v[0], true
	}
	return "", false
}

// Get returns the first value of a key, or "" when it is absent.
func (f Form) Get(key string) string { v, _ := f.Lookup(key); return v }

// Has reports whether the key is present, even with an empty value.
func (f Form) Has(key string) bool { _, ok := f.Lookup(key); return ok }

// GetAll returns every value of a key, in order. The slice is a copy.
func (f Form) GetAll(key string) []string { return append([]string(nil), f.vals[key]...) }

// Keys returns the distinct keys in order of first appearance.
func (f Form) Keys() []string { return append([]string(nil), f.keys...) }

// ParseForm merges the query string (without the "?") and the form body into one Form, the query
// first: the WBS13 adds "?appliver=1311&appname=WBS13&apppfm=device". The body may be at
// most MaxBody bytes. Parsing is as lenient as a browser's URLSearchParams: "+" is a space, a "%"
// that does not start an escape stays as it is, empty pairs are skipped, and invalid UTF-8 becomes
// U+FFFD. It never fails except for the size.
func ParseForm(query string, body []byte) (Form, error) {
	if len(body) > MaxBody {
		return Form{}, ErrTooLarge
	}
	var f Form
	parsePairs(&f, query)
	parsePairs(&f, string(body))
	return f, nil
}

func parsePairs(f *Form, s string) {
	for s != "" {
		var pair string
		pair, s, _ = strings.Cut(s, "&")
		if pair == "" {
			continue
		}
		k, v, _ := strings.Cut(pair, "=")
		f.add(decode(k), decode(v))
	}
}

func unhex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

func decode(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '+':
			out = append(out, ' ')
		case c == '%' && i+2 < len(s) && isHexPair(s[i+1], s[i+2]):
			hi, _ := unhex(s[i+1])
			lo, _ := unhex(s[i+2])
			out = append(out, hi<<4|lo)
			i += 2
		default:
			out = append(out, c)
		}
	}
	if utf8.Valid(out) {
		return string(out)
	}
	return strings.ToValidUTF8(string(out), "\uFFFD")
}

func isHexPair(a, b byte) bool {
	_, x := unhex(a)
	_, y := unhex(b)
	return x && y
}

// The scale endpoints, without the optional "/cgi-bin" prefix of "/once", "/session" and "/measure".
const (
	EndpointOnce    = "/once"
	EndpointSession = "/session"
	EndpointMeasure = "/measure"
	EndpointScreen  = "/v2/screen"
	EndpointSummary = "/v2/summary"
	EndpointWeather = "/v2/weather"
	EndpointEvent   = "/v2/event"
	EndpointUpdate  = "/v2/measure"
	EndpointFeature = "/v2/feature"
	// EndpointSignal is the ECG recording upload that follows a /measure action=store accept. Unlike
	// the other endpoints it has no "/cgi-bin" alternative (design 22): the WBS08 always sends it at
	// this exact path.
	EndpointSignal = "/v2/signal"
)

var routes = map[string]string{
	"/once": EndpointOnce, "/cgi-bin/once": EndpointOnce,
	"/session": EndpointSession, "/cgi-bin/session": EndpointSession,
	"/measure": EndpointMeasure, "/cgi-bin/measure": EndpointMeasure,
	"/v2/screen": EndpointScreen, "/v2/summary": EndpointSummary, "/v2/weather": EndpointWeather,
	"/v2/event": EndpointEvent, "/v2/measure": EndpointUpdate, "/v2/feature": EndpointFeature,
	"/v2/signal": EndpointSignal,
}

// Route maps a request to its endpoint. Only a POST to one of the scale paths is a scale request;
// anything else is a 404.
func Route(method, path string) (endpoint string, ok bool) {
	if method != "POST" {
		return "", false
	}
	endpoint, ok = routes[path]
	return endpoint, ok
}

// Call is what a request asks for once its endpoint and "action" are known.
type Call string

// The calls of design section 6.2.
const (
	CallOnce          Call = "once"
	CallProbe         Call = "probe"
	CallNewSession    Call = "session-new"
	CallDeleteSession Call = "session-delete"
	CallMeasure       Call = "measure"
	CallStore         Call = "store"
	// CallSignalStore is /v2/signal action=store: the raw ECG recording that follows an accepted
	// result (CallStore).
	CallSignalStore Call = "signal-store"
	CallScreen      Call = "screen"
	CallSummary     Call = "summary"
	CallWeather     Call = "weather"
	CallEvent       Call = "event"
	// CallQuery is /v2/measure, /v2/feature and /v2/screen getcontentbydeviceid: canned replies for
	// the WBS13 only (the action is checked by QueryReply, after the session).
	CallQuery Call = "query"
)

// Dispatch finds the call of an endpoint and the form's "action". ok is false for an action the
// endpoint does not support (HTTP 400 "unsupported action").
func Dispatch(endpoint string, f Form) (call Call, ok bool) {
	action := f.Get("action")
	want := func(a string, c Call) (Call, bool) { return c, action == a }
	switch endpoint {
	case EndpointOnce:
		if action == "probe" {
			return CallProbe, true
		}
		return want("get", CallOnce)
	case EndpointSession:
		if action == "delete" {
			return CallDeleteSession, true
		}
		return want("new", CallNewSession)
	case EndpointMeasure:
		if action == "store" {
			return CallStore, true
		}
		return want("batchstore", CallMeasure)
	case EndpointScreen:
		if action == "getcontentbydeviceid" {
			return CallQuery, true
		}
		return want("getbydeviceid", CallScreen)
	case EndpointSummary:
		return want("getforscale", CallSummary)
	case EndpointWeather:
		return want("getforecast", CallWeather)
	case EndpointEvent:
		return want("fire", CallEvent)
	case EndpointSignal:
		return want("store", CallSignalStore)
	}
	return CallQuery, true // /v2/measure and /v2/feature: QueryReply checks the action
}

// BatteryLevel reads the battery percentage from a session form: exactly one whole number from 0 to
// 100.
//
// yow:mirror server/ts/scale_api.ts#batteryLevel
func BatteryLevel(f Form) (int, bool) {
	v := f.GetAll("batterylvl")
	if len(v) != 1 || len(v[0]) == 0 || len(v[0]) > 3 {
		return 0, false
	}
	n := 0
	for _, c := range []byte(v[0]) {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, n <= 100
}

// ReportedInt reads a number a scale reports about itself (mfgid, feature_mask): one to ten digits,
// at most 0x7fffffff.
func ReportedInt(s string) (int64, bool) {
	if len(s) == 0 || len(s) > 10 {
		return 0, false
	}
	var n int64
	for _, c := range []byte(s) {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int64(c-'0')
	}
	return n, n <= 0x7fffffff
}
