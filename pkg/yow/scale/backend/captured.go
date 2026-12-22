package scalebackend

import (
	"encoding/json"
	"slices"

	yowcommon "github.com/trueforge-org/dexafix/pkg/yow/common"
	"github.com/trueforge-org/dexafix/pkg/yow/scale/capturecheck"
	scaleproto "github.com/trueforge-org/dexafix/pkg/yow/scale/proto"
)

// indSettings are the captured device settings. STP is read for settings entered by hand.
type indSettings struct {
	STP, FM, WS, TMP, W *int64
}

// captured is the settings copied from Withings (yow_scales.captured, sealed).
type captured struct {
	Ind *indSettings    `json:"ind,omitempty"`
	CTP *scaleproto.CTP `json:"ctp,omitempty"`
	// Roster is the list of people copied from Withings: without it, a model that does not build
	// its own roster is sent only our people.
	Roster json.RawMessage `json:"roster,omitempty"`
	// Left are the ids of captured people who were taken off the scale here.
	Left    []int64         `json:"left,omitempty"`
	Screen  json.RawMessage `json:"screen,omitempty"`
	Summary json.RawMessage `json:"summary,omitempty"`
}

func parseCaptured(text string) captured {
	var c captured
	if text != "" {
		_ = json.Unmarshal([]byte(text), &c) // unreadable settings count as missing
	}
	return c
}

func (c captured) text() string {
	b, _ := json.Marshal(c) // every raw member was read as JSON
	return string(b)
}

// CapturedPerson is one person of a captured roster. ID is the number the scale knows them by.
type CapturedPerson struct {
	ID        int64
	ShortName string
	Name      string
}

// CapturedPeople lists the people of the captured roster in the stored settings.
func CapturedPeople(stored string) []CapturedPerson {
	var list []struct {
		ID int64  `json:"id"`
		SN string `json:"sn"`
		FN string `json:"fn"`
	}
	_ = json.Unmarshal(parseCaptured(stored).Roster, &list) // none, or unreadable: nobody
	out := make([]CapturedPerson, len(list))
	for i, p := range list {
		out[i] = CapturedPerson{ID: p.ID, ShortName: p.SN, Name: p.FN}
	}
	return out
}

// KeptIDs are the numbers of the captured people a scale of the model is sent unchanged when its
// slots are slotIDs: they take a place on the scale, and no new slot should get their number.
func KeptIDs(m yowcommon.Model, stored string, slotIDs []int) []int {
	if !m.AppendsLocalUsers {
		return nil
	}
	left := parseCaptured(stored).Left
	var out []int
	for _, p := range CapturedPeople(stored) {
		if !slices.Contains(left, p.ID) && !slices.Contains(slotIDs, int(p.ID)) {
			out = append(out, int(p.ID))
		}
	}
	return out
}

// ForgetCaptured marks the captured people with these numbers as taken off the scale, so that they
// are not sent as captured again. changed is false when there is nothing to store.
//
// yow:mirror server/ts/scale_api.ts#rosterEntries
func ForgetCaptured(stored string, ids []int) (out string, changed bool) {
	c := parseCaptured(stored)
	for _, p := range CapturedPeople(stored) {
		if slices.Contains(ids, int(p.ID)) && !slices.Contains(c.Left, p.ID) {
			c.Left, changed = append(c.Left, p.ID), true
		}
	}
	if !changed {
		return stored, false
	}
	return c.text(), true
}

// ApplyCapture merges a checked capture into the stored settings, by YOW's rules: the first
// captured roster is kept; the time and device settings and the display replies are taken only
// while the scale has none; the WS-30 and WS-50 take the roster only.
//
// yow:mirror server/ts/app.ts#fetchAndApplyProfile
func ApplyCapture(m yowcommon.Model, stored string, got capturecheck.Capture) string {
	c := parseCaptured(stored)
	if len(c.Roster) == 0 {
		c.Roster = got.Roster
	}
	if !m.ClassicGates && c.Ind == nil && got.Ind != nil {
		c.Ind = &indSettings{FM: &got.Ind.FM, WS: &got.Ind.WS, TMP: &got.Ind.TMP, W: &got.Ind.W}
		c.CTP, c.Screen, c.Summary = got.CTP, got.Screen, got.Summary
	}
	return c.text()
}
