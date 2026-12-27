package models

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// DeviceRef is the device that made a measurement, as the source names it: Withings' hashed device
// id, the model name ("Body Scan") and its numeric model id.
type DeviceRef struct {
	ID      string `json:"id,omitempty"`
	Model   string `json:"model,omitempty"`
	ModelID *int   `json:"model_id,omitempty"`
}

// ValueMeta is what the source says about one value of a measurement, kept with that value. These
// are fields Withings does not document (see docs/developer/09-withings-api-notes.md):
//
//   - Algo is the version of the algorithm that calculated the value, four numbers packed one per
//     byte (see AlgoVersion). It is 0 for what a person typed in or the server derived.
//   - FM is the "fat method" of the value, the body-fat calculation selected for the person
//     (3, 131, 4, 0 so far); FatMethod names it.
//   - Position is the body position the value belongs to; whole-body values carry 7.
//   - AlgoParams holds the settings of the algorithm (heart rate values carry {"1":0}).
//   - AppPlatform and AppVersion are the platform id and the build of the app that handed a
//     Bluetooth measurement to Withings (9 is the iOS app).
type ValueMeta struct {
	Algo        *int64          `json:"algo,omitempty"`
	FM          *int            `json:"fm,omitempty"`
	Position    *int            `json:"position,omitempty"`
	AlgoParams  json.RawMessage `json:"algo_params,omitempty"`
	AppPlatform *int            `json:"app_platform,omitempty"`
	AppVersion  *int            `json:"app_version,omitempty"`
	// Written from FM by MarshalJSON; see derivedField.
	Name derivedField `json:"fat_method,omitempty"`
}

// AlgoVersion is the version in Algo as dotted numbers, "13.3.1.0": the four bytes of the 32-bit
// number, highest first. It is "" when Algo is absent or 0.
func (m ValueMeta) AlgoVersion() string {
	if m.Algo == nil {
		return ""
	}
	return AlgoVersion(*m.Algo)
}

// AlgoVersion decodes an algorithm number into dotted bytes ("" for 0 and for anything that is
// not a 32-bit number).
func AlgoVersion(algo int64) string {
	if algo <= 0 || algo > 0xFFFFFFFF {
		return ""
	}
	return strconv.Itoa(int(algo>>24&255)) + "." + strconv.Itoa(int(algo>>16&255)) + "." +
		strconv.Itoa(int(algo>>8&255)) + "." + strconv.Itoa(int(algo&255))
}

// WithingsGroupInfo is what a Withings measure group says about where and how it was measured, apart
// from the values: the device, the time zone, the attribution and the metadata of each value (by the
// key the value is kept under).
type WithingsGroupInfo struct {
	Device   *DeviceRef
	Timezone string
	Attrib   int
	Meta     map[string]ValueMeta
}

// maxAlgoParams is the longest algorithm settings document that is kept.
const maxAlgoParams = 256

// ParseWithingsGroup reads the metadata from a measure group as Withings sent it. The worker uses it
// on a fresh group and the store on the raw document of an older measurement, so both agree. A group
// that is not what it should be gives an error and no information.
func ParseWithingsGroup(b []byte) (WithingsGroupInfo, error) {
	var g struct {
		Attrib   int     `json:"attrib"`
		Timezone *string `json:"timezone"`
		DeviceID *string `json:"deviceid"`
		Hash     *string `json:"hash_deviceid"`
		Model    *string `json:"model"`
		ModelID  *int    `json:"modelid"`
		Measures []struct {
			Type     int             `json:"type"`
			Position *int            `json:"position"`
			Algo     *int64          `json:"algo"`
			FM       *int            `json:"fm"`
			Params   json.RawMessage `json:"algo_params"`
			Platform *int            `json:"apppfmid"`
			Version  *int            `json:"appliver"`
		} `json:"measures"`
	}
	if err := json.Unmarshal(b, &g); err != nil {
		return WithingsGroupInfo{}, fmt.Errorf("measure group: %w", err)
	}
	info := WithingsGroupInfo{Attrib: g.Attrib}
	if g.Timezone != nil {
		info.Timezone = *g.Timezone
	}
	d := DeviceRef{ModelID: g.ModelID}
	if g.Hash != nil {
		d.ID = *g.Hash
	} else if g.DeviceID != nil {
		d.ID = *g.DeviceID
	}
	if g.Model != nil {
		d.Model = *g.Model
	}
	if d.ID != "" || d.Model != "" {
		info.Device = &d
	}
	for _, m := range g.Measures {
		key, ok := MeasureKey(m.Type, m.Position)
		if !ok {
			continue
		}
		v := ValueMeta{Algo: m.Algo, FM: m.FM, Position: m.Position, AppPlatform: m.Platform, AppVersion: m.Version}
		if p := bytes.TrimSpace(m.Params); len(p) > 0 && string(p) != "null" {
			var out bytes.Buffer
			if json.Compact(&out, p) == nil && out.Len() <= maxAlgoParams {
				v.AlgoParams = out.Bytes()
			}
		}
		if v.AlgoParams == nil && v.Algo == nil && v.FM == nil && v.Position == nil && v.AppPlatform == nil && v.AppVersion == nil {
			continue
		}
		if info.Meta == nil {
			info.Meta = map[string]ValueMeta{}
		}
		info.Meta[key] = v
	}
	return info, nil
}
