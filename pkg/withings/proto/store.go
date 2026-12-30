package scaleproto

import (
	"encoding/json"
	"time"
)

// StoreResult is one ECG result sent by /measure action=store.
type StoreResult struct {
	UserID, MeasTime, AttribStatus int64
	Trusted                        bool
	Measures                       []Measure
	Raw                            json.RawMessage
}

// ParseStore validates an ECG result and preserves the measures JSON as sent.
func ParseStore(f Form, now time.Time) (StoreResult, error) {
	var r StoreResult
	var err error
	ids := f.GetAll("userid")
	if len(ids) != 1 {
		return r, refuse("invalid candidate IDs")
	}
	if r.UserID, err = formInteger(f, "userid", ""); err != nil {
		return r, err
	}
	if r.UserID < 1 || r.UserID > maxInt32 {
		return r, refuse("invalid candidate IDs")
	}
	if r.MeasTime, err = formInteger(f, "meastime", ""); err != nil {
		return r, err
	}
	if r.MeasTime < 0 || r.MeasTime > maxUint32 {
		return r, refuse("invalid timestamp")
	}
	if r.AttribStatus, err = formInteger(f, "attribstatus", "0"); err != nil {
		return r, err
	}
	if r.AttribStatus < -(1<<31) || r.AttribStatus >= 1<<31 {
		return r, refuse("invalid attribution status")
	}
	if f.Get("devtype") != "1" || f.Get("category") != "1" {
		return r, refuse("unexpected device/category")
	}
	r.Raw = json.RawMessage(f.Get("measures"))
	var payload any
	if json.Unmarshal(r.Raw, &payload) != nil {
		return r, valueError()
	}
	obj, ok := payload.(map[string]any)
	if !ok {
		return r, refuse("invalid measures")
	}
	list, ok := obj["measures"].([]any)
	if !ok || len(list) < 1 || len(list) > MaxMeasures {
		return r, refuse("invalid measures")
	}
	for _, item := range list {
		m, _, err := parseMeasure(item)
		if err != nil {
			return r, err
		}
		fields := item.(map[string]any)
		if a, ok := fields["algo"]; ok && !safeInt(a, 0, maxUint32) {
			return r, refuse("invalid metric metadata")
		}
		if a, ok := fields["algo_params"]; ok {
			if err := validateMetricJSON(a, 0); err != nil {
				return r, err
			}
		}
		// Only types identified as ECG results are accepted. Unknown types must not be
		// acknowledged as an ECG until their meaning is established.
		switch m.Type {
		case 11, 130, 135, 136, 137, 138:
		default:
			return r, refuse("invalid metric metadata")
		}
		r.Measures = append(r.Measures, m)
	}
	r.Trusted = r.MeasTime >= TrustedFrom && r.MeasTime <= now.Unix()+86400
	return r, nil
}
