// Package capturecheck checks what a yow-capture worker read from Withings before the backend stores
// it and later replays it to a scale. It is pure: it takes bytes and returns
// bytes. Every text of an error is safe to show to an administrator: none repeats captured data.
package capturecheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"

	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

// The endpoints of a fixture.
const (
	Screen  = "screen"
	Summary = "summary"
	Weather = "weather"
)

const (
	// maxCapture and maxFixture bound a whole capture and one compacted fixture, in bytes.
	maxCapture = 128000
	maxFixture = 16000
	maxSeries  = 8
	maxID      = math.MaxInt32
	// The plausible range of a local gravity in 1e-4 m/s².
	minGravity = 97600
	maxGravity = 98400
)

var (
	shortRE = regexp.MustCompile(`^[A-Za-z0-9]{1,3}$`)
	dayRE   = regexp.MustCompile(`^\d{4}-\d{1,2}-\d{1,2}$`)

	errRoster = errors.New("invalid roster baseline")
	errRecord = errors.New("invalid roster record")
)

// User is one person of a captured roster. Height is in metres.
type User struct {
	ID        int64
	ShortName string
	Name      string // "fn", or empty
	Sex       int
	HeightM   float64
	Age       float64
	WeightKg  float64
	CS        string // the screen list, or empty
}

// Ind are the device settings of a capture.
type Ind struct {
	FM, WS, TMP, W int64
	// IMT, F and G are the setup settings, all three or none: a capture without three usable values
	// has none, and the scale keeps what it stored.
	IMT, F, G *int64
}

// Capture is a checked capture. The byte members are compact JSON; what the model has no use for is
// nil.
type Capture struct {
	Users []User
	// Roster is "sp.users" with every member kept, to overlay our members on.
	Roster json.RawMessage
	// CTP and Ind are set for the WBS06 and the WBS04 only, and so are Screen and Summary.
	CTP     *scaleproto.CTP
	Ind     *Ind
	Screen  json.RawMessage
	Summary json.RawMessage
}

// integer is a JSON number without a fraction, within lo and hi.
func integer(v any, lo, hi float64) (int64, bool) {
	f, ok := v.(float64)
	if !ok || f != math.Trunc(f) || f < lo || f > hi {
		return 0, false
	}
	return int64(f), true
}

func between(v any, lo, hi float64) (float64, bool) {
	f, ok := v.(float64)
	return f, ok && f >= lo && f <= hi
}

func compact(raw []byte) []byte {
	var b bytes.Buffer
	_ = json.Compact(&b, raw) // the callers parsed it first
	return b.Bytes()
}

func absent(raw []byte) bool {
	t := bytes.TrimSpace(raw)
	return len(t) == 0 || string(t) == "null"
}

// records is a list of one to eight objects with distinct positive ids.
func records(raw []byte) ([]map[string]any, []int64, error) {
	var list []map[string]any
	if json.Unmarshal(raw, &list) != nil || len(list) < 1 || len(list) > scaleproto.MaxRosterUsers {
		return nil, nil, errRoster
	}
	ids := make([]int64, len(list))
	seen := map[int64]bool{}
	for i, item := range list {
		id, ok := integer(item["id"], 1, maxID)
		if !ok {
			return nil, nil, errRecord
		}
		if seen[id] {
			return nil, nil, errRoster
		}
		ids[i], seen[id] = id, true
	}
	return list, ids, nil
}

// Users checks the people of a captured session ("sp.users") and returns them.
//
// yow:mirror server/ts/app.ts#parseCapture
func Users(raw []byte) ([]User, error) {
	list, ids, err := records(raw)
	if err != nil {
		return nil, errors.New("the capture has no valid roster")
	}
	users := make([]User, len(list))
	for i, item := range list {
		short, _ := item["sn"].(string)
		sex, okSex := integer(item["sx"], 0, 1)
		height, okHeight := between(item["ht"], 0.8, 2.5)
		age, okAge := between(item["agt"], 1, 120)
		weight, okWeight := between(item["wt"], 2, 500)
		if !shortRE.MatchString(short) || !okSex || !okHeight || !okAge || !okWeight {
			return nil, errors.New("the capture contains an invalid user")
		}
		name, _ := item["fn"].(string)
		cs, _ := item["cs"].(string)
		users[i] = User{ID: ids[i], ShortName: short, Name: name, Sex: int(sex), HeightM: height, Age: age, WeightKg: weight, CS: cs}
	}
	return users, nil
}

// Roster checks a whole roster snapshot, for one that a person edits or pastes: every member a
// scale needs must be there. A capture from Withings has no "ptf" and "bd" and is checked with Users
// instead. It returns the compact form, or nil for an empty text.
//
// yow:mirror server/ts/app.ts#validatedRoster
func Roster(raw []byte) (json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	list, _, err := records(raw)
	if err != nil {
		return nil, err
	}
	for _, item := range list {
		for _, key := range []string{"id", "sn", "ht", "agt", "sx", "wt", "cr", "fm", "att", "cs", "ptf", "bd"} {
			if _, ok := item[key]; !ok {
				return nil, errRecord
			}
		}
		if cs, ok := item["cs"].(string); !ok || len(cs) >= 32 {
			return nil, errRecord
		}
	}
	return compact(raw), nil
}

// Fixture checks a display reply that will be replayed to a scale (endpoint Screen, Summary or
// Weather) and returns its compact form, or nil for an empty text.
//
// yow:mirror server/ts/app.ts#validatedFixture
func Fixture(raw []byte, endpoint string) (json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		return nil, errors.New("a fixture must have status 0 and a body")
	}
	body, hasBody := doc["body"]
	if status, ok := doc["status"].(float64); !ok || status != 0 || !hasBody {
		return nil, errors.New("a fixture must have status 0 and a body")
	}
	switch endpoint {
	case Summary:
		items, ok := body.([]any)
		if !ok {
			return nil, errors.New("the summary body must be a list")
		}
		for _, item := range items {
			entry, _ := item.(map[string]any)
			t36, _ := entry["t36"].(map[string]any)
			if day, present := t36["d"]; present {
				if s, ok := day.(string); !ok || !dayRE.MatchString(s) {
					return nil, errors.New("invalid summary date")
				}
			}
		}
	case Weather:
		object, _ := body.(map[string]any)
		if series, ok := object["series"].([]any); !ok || len(series) > maxSeries {
			return nil, errors.New("invalid weather series")
		}
	}
	out := compact(raw)
	if len(out) > maxFixture {
		return nil, errors.New("a fixture exceeds 16 KB")
	}
	return out, nil
}

// Settings checks "ctp" and "ind" of a capture: the time zone offsets and the device settings.
//
// yow:mirror server/ts/app.ts#captureSettings
func Settings(ctp, ind []byte) (scaleproto.CTP, Ind, error) {
	var zone scaleproto.CTP
	var set Ind
	var c, i map[string]any
	if json.Unmarshal(ctp, &c) != nil || json.Unmarshal(ind, &i) != nil || c == nil || i == nil {
		return zone, set, errors.New("the capture has no time or device settings")
	}
	var bad string
	read := func(m map[string]any, prefix, key string, lo, hi float64) int64 {
		n, ok := integer(m[key], lo, hi)
		if !ok && bad == "" {
			bad = prefix + key
		}
		return n
	}
	goff := read(c, "ctp.", "goff", -86400, 86400)
	dst := read(c, "ctp.", "dst", math.MinInt32, math.MaxInt32)
	ngoff := read(c, "ctp.", "ngoff", -86400, 86400)
	set.FM = read(i, "ind.", "fm", 0, maxID)
	set.WS = read(i, "ind.", "ws", 0, 1)
	set.TMP = read(i, "ind.", "tmp", 0, 255)
	set.W = read(i, "ind.", "w", 0, 255)
	if bad != "" {
		return zone, Ind{}, fmt.Errorf("invalid %s", bad)
	}
	if set.WS != 0 {
		return zone, Ind{}, errors.New("the captured routing selector points to a Withings beta host")
	}
	imt, okIMT := integer(i["imt"], 0, maxID)
	f, okF := integer(i["f"], 0, maxID)
	g, okG := integer(i["g"], minGravity, maxGravity)
	if okIMT && okF && okG {
		set.IMT, set.F, set.G = &imt, &f, &g
	}
	zone = scaleproto.CTP{Goff: int(goff), Dst: dst, Ngoff: int(ngoff)}
	return zone, set, nil
}

// screenLists requires a valid screen list ("cs") for every person: the WBS04 builds its screens
// from them.
//
// yow:mirror server/ts/app.ts#fetchAndApplyProfile
func screenLists(raw []byte) error {
	var list []map[string]any
	_ = json.Unmarshal(raw, &list) // Users read it
	for _, item := range list {
		cs, ok := item["cs"].(string)
		if _, valid := scaleproto.ScreenIDs(cs); !ok || !valid {
			return errors.New("the capture is missing valid screen IDs (cs) for a user")
		}
	}
	return nil
}

// Check checks a whole capture for the model of the scale. The models that build their own roster
// (WBS13, WBS05, WBS05S) have nothing to capture. The WS-30 and WS-50 take the people only. The WBS04
// also takes the time and device settings, needs a screen list for every person, and may have no
// display replies. The WBS06 needs the settings and both display replies.
func Check(model devicemodel.Model, r scaleapi.CaptureResult) (Capture, error) {
	var out, none Capture
	if model.LocalRoster {
		return none, fmt.Errorf("the %s uses local users only", model.Name)
	}
	if len(r.Ctp)+len(r.Ind)+len(r.Users)+len(r.Screen)+len(r.Summary) > maxCapture {
		return none, errors.New("the capture exceeds 128 KB")
	}
	users, err := Users(r.Users)
	if err != nil {
		return none, err
	}
	out.Users, out.Roster = users, compact(r.Users)
	if model.ClassicGates {
		return out, nil
	}
	if model.SendsBirthDate {
		if err := screenLists(r.Users); err != nil {
			return none, err
		}
	}
	ctp, ind, err := Settings(r.Ctp, r.Ind)
	if err != nil {
		return none, err
	}
	out.CTP, out.Ind = &ctp, &ind
	for _, f := range []struct {
		endpoint string
		raw      []byte
		to       *json.RawMessage
	}{{Screen, r.Screen, &out.Screen}, {Summary, r.Summary, &out.Summary}} {
		if absent(f.raw) {
			if model.ReplaysFixtures {
				return none, errors.New("the capture lacks display responses")
			}
			continue
		}
		if *f.to, err = Fixture(f.raw, f.endpoint); err != nil {
			return none, err
		}
	}
	return out, nil
}
