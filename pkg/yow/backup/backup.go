// Package yowbackup reads the household backup of YourOwnWeigh ("YOW-backup-v1", GET
// /api/backup/export), of which it takes only the people, the scales' model and MAC address and the
// readings. The file is untrusted: its size, its counts, its texts and its nesting are bounded.
//
// The export holds device secrets and password hashes. They have no field here, so they are skipped
// while the file is read and are never kept, stored or logged.
package yowbackup

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"unicode"
)

// The limits of a file. MaxBytes and MaxRows are YOW's own for its restore.
const (
	Format      = "YOW-backup-v1"
	MaxBytes    = 10 << 20
	MaxRows     = 25000
	MaxPeople   = 100
	MaxScales   = 100
	MaxMeasures = 32

	maxName  = 128
	maxShort = 16
	maxModel = 16
	maxMAC   = 32
	// maxGroup is the most text the measures or the group of one reading may be.
	maxGroup = 64 << 10
	maxDepth = 16
	maxAlgo  = 1<<32 - 1
)

// Error is a refused file. The text is fit to show and holds nothing of the file.
type Error string

func (e Error) Error() string { return string(e) }

const (
	errTooBig   Error = "The file is larger than 10 MiB."
	errFormat   Error = "This is not a YourOwnWeigh backup (YOW-backup-v1)."
	errRows     Error = "The backup holds too many rows."
	errPerson   Error = "The backup holds a person that cannot be read."
	errScale    Error = "The backup holds a scale that cannot be read."
	errReading  Error = "The backup holds a reading that cannot be read."
	errPayload  Error = "The previewed import cannot be read. Choose the file again."
	errRepeated Error = "The backup holds the same id twice."
)

// User is a person of the export.
type User struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	ShortName string   `json:"short_name"`
	BodyType  BodyType `json:"body_type,omitempty"`
}

// BodyType is a person's choice of body-fat calculation: "standard", "athlete" or empty. Older
// backups have none, and anything else reads as none.
type BodyType string

// UnmarshalJSON keeps the two known body types and drops the rest.
func (b *BodyType) UnmarshalJSON(data []byte) error {
	var s string
	if json.Unmarshal(data, &s) == nil && (s == "standard" || s == "athlete") {
		*b = BodyType(s)
	}
	return nil
}

// Scale is a scale of the export: only what says which device took a reading.
type Scale struct {
	ID    int64  `json:"id"`
	Model string `json:"model"`
	MAC   string `json:"mac"`
}

// Measure is one measure of a group, as the scale sent it.
type Measure struct {
	Type     int64  `json:"type"`
	Value    int64  `json:"value"`
	Unit     int64  `json:"unit"`
	Position *int64 `json:"position,omitempty"`
}

// Reading is one measure group. UserID is nil for a weigh-in that YOW gave to nobody.
type Reading struct {
	ScaleID     *int64  `json:"scale_id"`
	UserID      *int64  `json:"user_id"`
	MeasTime    int64   `json:"meastime"`
	TimeQuality string  `json:"time_quality"`
	WeightValue *int64  `json:"weight_value"`
	WeightUnit  *int64  `json:"weight_unit"`
	Measured    string  `json:"measures_json"`
	GroupJSON   *string `json:"group_json"`

	// Filled by Parse.
	Measures []Measure       `json:"-"`
	Algo     *int64          `json:"-"`
	Group    json.RawMessage `json:"-"` // the group as sent, or what is left of it
}

// Trusted says whether the clock of the scale was right when YOW stored the reading.
func (r Reading) Trusted() bool { return r.TimeQuality != "untrusted" }

// Export is what is taken of a backup.
type Export struct {
	Users    []User
	Scales   []Scale
	Readings []Reading
}

// file is the envelope. Sections that are not named (settings, events, receipts, captures and the
// access settings with the password hashes) are skipped.
type file struct {
	Format        string `json:"format"`
	SchemaVersion int    `json:"schemaVersion"`
	Sections      struct {
		Users    json.RawMessage `json:"users"`
		Scales   json.RawMessage `json:"scales"`
		Readings json.RawMessage `json:"readings"`
	} `json:"sections"`
}

// Parse reads a backup.
func Parse(data []byte) (Export, error) {
	var e Export
	if len(data) > MaxBytes {
		return e, errTooBig
	}
	var f file
	if json.Unmarshal(data, &f) != nil || f.Format != Format || f.SchemaVersion != 1 {
		return e, errFormat
	}
	var err error
	if e.Users, err = rows[User](f.Sections.Users, MaxPeople, errPerson); err != nil {
		return Export{}, err
	}
	if len(f.Sections.Scales) > 0 {
		if e.Scales, err = rows[Scale](f.Sections.Scales, MaxScales, errScale); err != nil {
			return Export{}, err
		}
	}
	if e.Readings, err = rows[Reading](f.Sections.Readings, MaxRows, errReading); err != nil {
		return Export{}, err
	}
	return e, e.check()
}

// rows reads an array one element at a time, so that a huge number of small ones cannot be made in
// memory before it is counted.
func rows[T any](raw json.RawMessage, most int, bad Error) ([]T, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('[') {
		return nil, errFormat
	}
	var out []T
	for dec.More() {
		if len(out) == most {
			return nil, errRows
		}
		var v T
		if dec.Decode(&v) != nil {
			return nil, bad
		}
		out = append(out, v)
	}
	return out, nil
}

// clean trims a text and drops what cannot be shown.
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s))
}

func (e *Export) check() error {
	users := map[int64]bool{}
	for i := range e.Users {
		u := &e.Users[i]
		if u.ID <= 0 || len(u.Name) > maxName || len(u.ShortName) > maxShort {
			return errPerson
		}
		if users[u.ID] {
			return errRepeated
		}
		users[u.ID] = true
		u.Name, u.ShortName = clean(u.Name), clean(u.ShortName)
	}
	scales := map[int64]bool{}
	for _, s := range e.Scales {
		if s.ID <= 0 || len(s.Model) > maxModel || len(s.MAC) > maxMAC {
			return errScale
		}
		if scales[s.ID] {
			return errRepeated
		}
		scales[s.ID] = true
	}
	for i := range e.Readings {
		r := &e.Readings[i]
		if r.UserID != nil && !users[*r.UserID] {
			return errReading
		}
		if !r.read() {
			return errReading
		}
	}
	return nil
}

// read fills the measures of a reading from its group, or from its list of measures when the backup
// is from before YOW kept the group.
func (r *Reading) read() bool {
	if r.MeasTime < 0 || r.MeasTime > maxAlgo || len(r.Measured) > maxGroup {
		return false
	}
	group := map[string]any{}
	var list []Measure
	if r.GroupJSON != nil {
		var g struct {
			Measures []Measure `json:"measures"`
			Algo     *int64    `json:"algo"`
		}
		text := []byte(*r.GroupJSON)
		if len(text) > maxGroup || json.Unmarshal(text, &group) != nil || group == nil || tooDeep(group, 0) || json.Unmarshal(text, &g) != nil {
			return false
		}
		list, r.Algo = g.Measures, g.Algo
	} else {
		var items []any
		if json.Unmarshal([]byte(r.Measured), &items) != nil || tooDeep(items, 0) || json.Unmarshal([]byte(r.Measured), &list) != nil {
			return false
		}
		group["measures"] = items
	}
	if len(list) > MaxMeasures || r.Algo != nil && (*r.Algo < 0 || *r.Algo > maxAlgo) {
		return false
	}
	// Rows from before the measures were kept have the weight in its own columns only.
	weight := false
	for _, m := range list {
		weight = weight || m.Type == 1
	}
	if !weight && r.WeightValue != nil && r.WeightUnit != nil {
		list = append(list, Measure{Type: 1, Value: *r.WeightValue, Unit: *r.WeightUnit})
		group["measures"] = list
	}
	for _, m := range list {
		if m.Type < 1 || m.Type > 0xffff || m.Value < -(1<<31) || m.Value >= 1<<31 || m.Unit < -12 || m.Unit > 12 ||
			m.Position != nil && (*m.Position < 0 || *m.Position > 0xffff) {
			return false
		}
	}
	group["meastime"] = r.MeasTime
	r.Measures = list
	r.Group, _ = json.Marshal(group) // it came from JSON
	return len(list) > 0
}

func tooDeep(v any, depth int) bool {
	if depth > maxDepth {
		return true
	}
	switch x := v.(type) {
	case map[string]any:
		for _, c := range x {
			if tooDeep(c, depth+1) {
				return true
			}
		}
	case []any:
		for _, c := range x {
			if tooDeep(c, depth+1) {
				return true
			}
		}
	}
	return false
}

// Encode is what was taken of the backup, small and without any of its secrets: a preview hands it to
// the browser, which sends it back to import what was previewed.
func (e Export) Encode() string {
	var f struct {
		Format        string `json:"format"`
		SchemaVersion int    `json:"schemaVersion"`
		Sections      struct {
			Users    []User    `json:"users"`
			Scales   []Scale   `json:"scales"`
			Readings []Reading `json:"readings"`
		} `json:"sections"`
	}
	f.Format, f.SchemaVersion = Format, 1
	f.Sections.Users, f.Sections.Scales, f.Sections.Readings = list(e.Users), list(e.Scales), list(e.Readings)
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	enc := json.NewEncoder(zw)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(f) // writing to memory cannot fail
	_ = zw.Close()
	return base64.RawURLEncoding.EncodeToString(out.Bytes())
}

func list[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// Decode reads what Encode made. It comes back from a browser, so it is checked like a file.
func Decode(s string) (Export, error) {
	zipped, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Export{}, errPayload
	}
	zr, err := gzip.NewReader(bytes.NewReader(zipped))
	if err != nil {
		return Export{}, errPayload
	}
	data, err := io.ReadAll(io.LimitReader(zr, MaxBytes+1))
	if err != nil {
		return Export{}, errPayload
	}
	return Parse(data)
}
