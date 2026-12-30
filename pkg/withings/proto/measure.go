package scaleproto

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// Limits of a /measure upload (design 6.4).
const (
	MaxGroups        = 32
	MaxMeasures      = 32
	MaxCandidates    = 8
	TrustedFrom      = 946684800 // 2000-01-01 UTC
	maxSafe          = 1<<53 - 1
	maxUint32        = 0xffffffff
	maxInt32         = 2147483647
	maxMetricDepth   = 16
	maxExternalIDLen = 128
)

// MeasureError is a refused upload. Reason is one of YOW's reasons, or "ValueError" for anything
// else (an unreadable form or JSON). The scale gets 400 "invalid measurement payload" for all of them.
type MeasureError struct{ Reason string }

func (e *MeasureError) Error() string { return "measure groups: " + e.Reason }

func refuse(reason string) error { return &MeasureError{reason} }

// valueError is the generic refusal: YOW's code throws something outside its list of reasons.
func valueError() error { return refuse("ValueError") }

// Measure is one measure of a group, as the scale sent it.
type Measure struct {
	Type  int
	Value int64
	Unit  int
	// Position is the "position" member, nil when absent.
	Position *int
}

// Group is one measure group of an upload.
type Group struct {
	Index    int
	MeasTime int64
	// Algo is the "algo" member, nil when absent.
	Algo     *int64
	Measures []Measure
	// Weight is the first type-1 measure, nil for a group without a weight.
	Weight *Measure
	// Trusted: the time lies between 2000-01-01 and one day after the server clock. An untrusted
	// group is not refused (the scale would send it forever) but must not be used as a reference.
	Trusted bool
	// Raw is the group as sent, with meastime and measures normalised to integers (keys sorted).
	Raw json.RawMessage
}

// Batch is a parsed /measure upload.
type Batch struct {
	// MAC is the canonical MAC of "macaddress"; the backend compares it with the session's scale.
	MAC          string
	AttribStatus int64
	DevType      int64
	Category     int64
	// Candidates are the "userid" values: who the scale thinks stood on it (0 to 8).
	Candidates []int64
	Groups     []Group
}

// integer reads a JSON number that is a safe integer, or a string of decimal digits (with an
// optional sign) that is one.
//
// yow:mirror server/ts/scale_api.ts#integer
func integer(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		if x != math.Trunc(x) || math.Abs(x) > maxSafe {
			return 0, false
		}
		return int64(x), true
	case string:
		if !signedDigits.MatchString(x) {
			return 0, false
		}
		n, err := strconv.ParseInt(x, 10, 64)
		if err != nil || n > maxSafe || n < -maxSafe {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

var signedDigits = regexp.MustCompile(`^[+-]?[0-9]+$`)

func formInteger(f Form, key, def string) (int64, error) {
	v, found := f.Lookup(key)
	if !found {
		v = def
	}
	n, ok := integer(v)
	if !ok {
		return 0, valueError()
	}
	return n, nil
}

// validateMetricJSON bounds free-form sensor metadata: at most 16 levels deep.
//
// yow:mirror server/ts/metrics.ts#validateMetricJson
func validateMetricJSON(v any, depth int) error {
	if depth > maxMetricDepth {
		return refuse("invalid metric metadata")
	}
	switch x := v.(type) {
	case map[string]any:
		for _, c := range x {
			if err := validateMetricJSON(c, depth+1); err != nil {
				return err
			}
		}
	case []any:
		for _, c := range x {
			if err := validateMetricJSON(c, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func safeInt(v any, lo, hi float64) bool {
	x, ok := v.(float64)
	return ok && x == math.Trunc(x) && math.Abs(x) <= maxSafe && x >= lo && x <= hi
}

// ParseMeasure reads and validates the form of /measure action=batchstore, in the order and with the
// reasons of YOW's parseGroups: a valid MAC; integer attribstatus, devtype and category; at most 8
// candidate ids from 1 to 2^31-1; 1 to 32 groups with a meastime from 0 to 2^32-1 and 1 to 32 measures
// each, whose unit is -12 to 12, value a 32-bit integer, type 1 to 65535 and position (optional) 0 to
// 65535; a weight above 0; an "algo" (optional) from 0 to 2^32-1; and last devtype 1 and category 1.
// now sets the trust window of the group times. Nothing is stored for a refused upload.
//
// yow:mirror server/ts/scale_api.ts#parseGroups
func ParseMeasure(f Form, now time.Time) (Batch, error) {
	return ParseMeasureLimit(f, now, MaxMeasures)
}

// ParseMeasureLimit parses an upload with the model's per-group measure limit.
func ParseMeasureLimit(f Form, now time.Time, maxMeasures int) (Batch, error) {
	var b Batch
	mac, ok := yowprofile.CanonicalMAC(f.Get("macaddress"))
	if !ok {
		return b, valueError()
	}
	b.MAC = mac
	var err error
	if b.AttribStatus, err = formInteger(f, "attribstatus", "0"); err != nil {
		return b, err
	}
	if b.DevType, err = formInteger(f, "devtype", "0"); err != nil {
		return b, err
	}
	if b.Category, err = formInteger(f, "category", "0"); err != nil {
		return b, err
	}
	b.Candidates = []int64{}
	for _, s := range f.GetAll("userid") {
		n, ok := integer(s)
		if !ok {
			return b, valueError()
		}
		b.Candidates = append(b.Candidates, n)
	}
	if b.AttribStatus < -(1<<31) || b.AttribStatus >= 1<<31 {
		return b, refuse("invalid attribution status")
	}
	if len(b.Candidates) > MaxCandidates {
		return b, refuse("invalid candidate IDs")
	}
	for _, id := range b.Candidates {
		if id < 1 || id > maxInt32 {
			return b, refuse("invalid candidate IDs")
		}
	}
	var payload any
	if err := json.Unmarshal([]byte(f.Get("measuregrps")), &payload); err != nil {
		return b, valueError()
	}
	if err := validateMetricJSON(payload, 0); err != nil {
		return b, err
	}
	obj, isObj := payload.(map[string]any)
	if payload == nil {
		return b, valueError() // null.measuregrps throws in YOW
	}
	source, _ := obj["measuregrps"].([]any)
	if !isObj || len(source) < 1 || len(source) > MaxGroups {
		return b, refuse("invalid measure groups")
	}
	for i, g := range source {
		group, err := parseGroup(i, g, now, maxMeasures)
		if err != nil {
			return b, err
		}
		b.Groups = append(b.Groups, group)
	}
	if b.DevType != 1 || b.Category != 1 {
		return b, refuse("unexpected device/category")
	}
	return b, nil
}

func parseGroup(index int, v any, now time.Time, maxMeasures int) (Group, error) {
	raw, ok := v.(map[string]any)
	if !ok {
		return Group{}, valueError()
	}
	meastime, ok := integer(raw["meastime"])
	if !ok {
		return Group{}, valueError()
	}
	if meastime < 0 || meastime > maxUint32 {
		return Group{}, refuse("invalid timestamp")
	}
	list, ok := raw["measures"].([]any)
	if !ok || len(list) < 1 || len(list) > maxMeasures {
		return Group{}, refuse("invalid measures")
	}
	g := Group{Index: index, MeasTime: meastime}
	normalized := make([]any, len(list))
	for i, item := range list {
		m, nm, err := parseMeasure(item)
		if err != nil {
			return Group{}, err
		}
		g.Measures = append(g.Measures, m)
		normalized[i] = nm
		if m.Type == 1 && g.Weight == nil {
			w := g.Measures[len(g.Measures)-1]
			g.Weight = &w
		}
	}
	if g.Weight != nil && g.Weight.Value <= 0 {
		return Group{}, refuse("invalid weight")
	}
	if a, present := raw["algo"]; present {
		if !safeInt(a, 0, maxUint32) {
			return Group{}, refuse("invalid metric metadata")
		}
		n := int64(a.(float64))
		g.Algo = &n
	}
	g.Trusted = meastime >= TrustedFrom && meastime <= now.Unix()+86400
	out := map[string]any{}
	for k, val := range raw {
		out[k] = val
	}
	out["meastime"], out["measures"] = meastime, normalized
	g.Raw, _ = json.Marshal(out) // the values came from JSON, so they marshal
	return g, nil
}

func parseMeasure(v any) (Measure, map[string]any, error) {
	item, ok := v.(map[string]any)
	if !ok {
		return Measure{}, nil, valueError()
	}
	value, ok1 := integer(item["value"])
	typ, ok2 := integer(item["type"])
	unit, ok3 := integer(item["unit"])
	if !ok1 || !ok2 || !ok3 {
		return Measure{}, nil, valueError()
	}
	if unit < -12 || unit > 12 {
		return Measure{}, nil, refuse("invalid unit")
	}
	if value < -(1<<31) || value >= 1<<31 {
		return Measure{}, nil, refuse("invalid measure value")
	}
	m := Measure{Type: int(typ), Value: value, Unit: int(unit)}
	pos, hasPos := item["position"]
	if typ < 1 || typ > 0xffff || (hasPos && !safeInt(pos, 0, 0xffff)) {
		return Measure{}, nil, refuse("invalid metric metadata")
	}
	if hasPos {
		p := int(pos.(float64))
		m.Position = &p
	}
	norm := map[string]any{}
	for k, val := range item {
		norm[k] = val
	}
	norm["value"], norm["type"], norm["unit"] = value, typ, unit
	return m, norm, nil
}

// Reason is the reason to log for a refused upload: one of YOW's, or "ValueError".
func Reason(err error) string {
	var me *MeasureError
	if errors.As(err, &me) {
		return me.Reason
	}
	return "ValueError"
}

// ErrExternalIDTooLong is returned when the identity of a reading would pass 128 characters.
var ErrExternalIDTooLong = errors.New("external id longer than 128 characters")

// ExternalID is the identity of a stored reading: "v1:<device id>:<meastime>:<kind>". The device id is
// our own number for the scale, never the MAC. kind is "w" for a group with a weight (type 1) and
// "m<types>" otherwise, the distinct measure types sorted and joined with "-" (for example "m11").
// The values are not part of it, so a resend makes no duplicate and a resend with corrected values
// updates the reading.
func ExternalID(deviceID, meastime int64, types []int) (string, error) {
	kind := "w"
	if !contains(types, 1) {
		set := append([]int(nil), types...)
		sort.Ints(set)
		parts := make([]string, 0, len(set))
		for i, t := range set {
			if i == 0 || t != set[i-1] {
				parts = append(parts, strconv.Itoa(t))
			}
		}
		kind = "m" + strings.Join(parts, "-")
	}
	id := "v1:" + strconv.FormatInt(deviceID, 10) + ":" + strconv.FormatInt(meastime, 10) + ":" + kind
	if len(id) > maxExternalIDLen {
		return "", ErrExternalIDTooLong
	}
	return id, nil
}

func contains(list []int, x int) bool {
	for _, v := range list {
		if v == x {
			return true
		}
	}
	return false
}

// Types lists the measure types of a group, in the order sent.
func (g Group) Types() []int {
	out := make([]int, len(g.Measures))
	for i, m := range g.Measures {
		out[i] = m.Type
	}
	return out
}

// EventData is a parsed /v2/event action=fire.
type EventData struct {
	Type   int64
	Epoch  int64
	UserID *int64 // nil when the scale sent no userid
	Data   string // the JSON text, "{}" when absent
}

// ParseEvent validates an event call: type from 0 to 2^31-1, epoch from 2000-01-01 to 2100-01-01, an
// optional userid from 1 to 2^31-1 and "data" of at most 16000 bytes of valid JSON. The event is
// logged at debug level and never stored.
//
// yow:mirror server/ts/scale_api.ts#event
func ParseEvent(f Form) (EventData, error) {
	var e EventData
	bad := errors.New(TextInvalidEvent)
	e.Data = "{}"
	if d, present := f.Lookup("data"); present {
		e.Data = d
	}
	if !json.Valid([]byte(e.Data)) || len(e.Data) > 16000 || !f.Has("type") || !f.Has("epoch") {
		return e, bad
	}
	var ok1, ok2 bool
	e.Type, ok1 = eventNumber(f.Get("type"))
	e.Epoch, ok2 = eventNumber(f.Get("epoch"))
	if !ok1 || !ok2 || e.Type < 0 || e.Type >= 1<<31 || e.Epoch < TrustedFrom || e.Epoch > 4102444800 {
		return e, bad
	}
	if s, present := f.Lookup("userid"); present {
		n, ok := eventNumber(s)
		if !ok || n < 1 || n > maxInt32 {
			return e, bad
		}
		e.UserID = &n
	}
	return e, nil
}

// eventNumber is JavaScript's Number() restricted to integers: surrounding white space is ignored and
// the empty string is 0.
func eventNumber(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, true
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}
