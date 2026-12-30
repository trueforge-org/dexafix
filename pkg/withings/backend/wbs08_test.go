package scalebackend

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// signalFrames builds a raw /v2/signal body of n 8-byte frames (4 interleaved little-endian int16
// channel samples each), each sample distinct so a test can tell the channels apart.
func signalFrames(n int) []byte {
	b := make([]byte, n*8)
	for i := 0; i < n; i++ {
		for ch := 0; ch < 4; ch++ {
			binary.LittleEndian.PutUint16(b[i*8+ch*2:], uint16(i*4+ch+1))
		}
	}
	return b
}

// signalArgs is the query of a /v2/signal action=store for grpid, after a session id.
func signalArgs(id, grpid string) []string {
	return []string{"action", "store", "sessionid", id, "userid", "17", "timestamp", "1766000000",
		"signaltype", "8", "metafreq", "500", "metaformat", "0", "metasize", "2", "metaresolution", "16",
		"metachannel", "4", "grpid", grpid}
}

func TestWBS08ResultAttribution(t *testing.T) {
	for _, tc := range []struct {
		name, user, timestamp, reason string
		stored, candidates            int
	}{
		{"known", "17", "1766000000", "", 1, 0},
		{"unknown", "42", "1766000000", ReasonUnsure, 0, 0},
		{"untrusted", "17", "1", ReasonUntrusted, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			r.scaleOf("WBS08", "")
			id := r.session("abc")
			payload := `{"measures":[{"type":130,"value":1,"unit":0}]}`
			send := func() string {
				resp := r.do("/measure", "action", "store", "sessionid", id, "userid", tc.user, "meastime", tc.timestamp, "devtype", "1", "category", "1", "measures", payload)
				if resp.Status != 200 {
					t.Fatalf("%d %s", resp.Status, resp.Body)
				}
				return string(resp.Body)
			}
			first := send()
			if second := send(); first != second {
				t.Fatalf("a retry of the same tuple got a different grpid: %s %s", first, second)
			}
			if !strings.Contains(first, `"measuregrps":[{"grpid":`) {
				t.Fatalf("wrong reply shape: %s", first)
			}
			if r.lim.used != 1 {
				t.Fatalf("the quota was charged %d times, want 1", r.lim.used)
			}
			if len(r.rd.reconciles) != 2*tc.stored {
				t.Fatalf("reconciles %+v", r.rd.reconciles)
			}
			if tc.stored == 1 {
				m := r.rd.reconciles[0].req.Measurements[0]
				if m.ExternalID != fmt.Sprintf("ecg:7:%d", r.st.ecg[0].ID) || m.Values["afib_result"] != 1 || string(m.Raw) != payload {
					t.Fatalf("%+v", m)
				}
			} else if len(r.rd.unattributed) != 2 || r.rd.unattributed[0].in.Group.Reason != tc.reason || len(r.rd.unattributed[0].candidates) != tc.candidates {
				t.Fatalf("%+v", r.rd.unattributed)
			}
		})
	}
}

func TestWBS08ResultNeverAcknowledgesRefusedData(t *testing.T) {
	for _, tc := range []struct {
		name, payload, fault, user string
		status                     int
	}{
		{"non ECG", `{"measures":[{"type":1,"value":80,"unit":0}]}`, "", "17", 400},
		{"duplicate", `{"measures":[{"type":130,"value":1,"unit":0},{"type":130,"value":2,"unit":0}]}`, "", "17", 400},
		{"out of range", `{"measures":[{"type":11,"value":1000,"unit":0}]}`, "", "17", 400},
		{"oversized raw", `{"padding":"` + strings.Repeat("x", 17000) + `","measures":[{"type":130,"value":1,"unit":0}]}`, "", "17", 400},
		{"active slots fails", `{"measures":[{"type":130,"value":1,"unit":0}]}`, "ListSlots", "17", 503},
		{"stage fails", `{"measures":[{"type":130,"value":1,"unit":0}]}`, "StageECGResult", "17", 503},
		{"reconcile fails", `{"measures":[{"type":130,"value":1,"unit":0}]}`, "Reconcile", "17", 503},
		{"unattributed fails", `{"measures":[{"type":130,"value":1,"unit":0}]}`, "Unattributed", "42", 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			r.scaleOf("WBS08", "")
			id := r.session("abc")
			if tc.fault != "" {
				r.faults.set(tc.fault)
			}
			resp := r.do("/measure", "action", "store", "sessionid", id, "userid", tc.user, "meastime", "1766000000", "devtype", "1", "category", "1", "measures", tc.payload)
			if resp.Status != tc.status || r.lim.used != 0 || len(r.rd.reconciles) != 0 || len(r.rd.unattributed) != 0 {
				t.Fatalf("status=%d used=%d", resp.Status, r.lim.used)
			}
		})
	}
}

// TestWBS08ResultQuotaRefusalLeavesNothingToReuse checks that a recording refused for being over the
// daily quota is not left staged: the quota was never charged for it, so a later retry of the same
// tuple (once there is room again) starts over rather than being stuck uncharged forever.
func TestWBS08ResultQuotaRefusalLeavesNothingToReuse(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS08", "")
	id := r.session("abc")
	payload := `{"measures":[{"type":130,"value":1,"unit":0}]}`
	r.lim.deny = true
	resp := r.do("/measure", "action", "store", "sessionid", id, "userid", "17", "meastime", "1766000000", "devtype", "1", "category", "1", "measures", payload)
	if resp.Status != 429 {
		t.Fatalf("status=%d", resp.Status)
	}
	if len(r.st.ecg) != 0 {
		t.Fatalf("a refused recording was left behind: %+v", r.st.ecg)
	}
	if len(r.rd.reconciles) != 0 {
		t.Fatal("a refused recording was still written to the body service")
	}
	r.lim.deny = false
	resp = r.do("/measure", "action", "store", "sessionid", id, "userid", "17", "meastime", "1766000000", "devtype", "1", "category", "1", "measures", payload)
	if resp.Status != 200 {
		t.Fatalf("a later retry of the same tuple was not accepted: %d", resp.Status)
	}
}

// A quota refusal whose cleanup also fails is still a 429: the scale is told plainly to try later.
// A failure to note that the scale was heard from does not turn an accepted result into an error.
func TestWBS08ResultAcceptsWhenTouchFails(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS08", "")
	id := r.session("abc")
	payload := `{"measures":[{"type":130,"value":1,"unit":0}]}`
	r.faults.set("Touch")
	resp := r.do("/measure", "action", "store", "sessionid", id, "userid", "17", "meastime", "1766000000", "devtype", "1", "category", "1", "measures", payload)
	if resp.Status != 200 {
		t.Fatalf("status=%d", resp.Status)
	}
}

func TestWBS08ResultQuotaRefusalHandlesACleanupFailure(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS08", "")
	id := r.session("abc")
	payload := `{"measures":[{"type":130,"value":1,"unit":0}]}`
	r.lim.deny = true
	r.faults.set("DeleteECGResult")
	resp := r.do("/measure", "action", "store", "sessionid", id, "userid", "17", "meastime", "1766000000", "devtype", "1", "category", "1", "measures", payload)
	if resp.Status != 429 {
		t.Fatalf("status=%d", resp.Status)
	}
}

func TestWBS08ResultAndSignalRefuseANonECGModel(t *testing.T) {
	r := newRig(t) // the default scale is a WBS13
	id := r.session("abc")
	payload := `{"measures":[{"type":130,"value":1,"unit":0}]}`
	if resp := r.do("/measure", "action", "store", "sessionid", id, "userid", "17", "meastime", "1766000000", "devtype", "1", "category", "1", "measures", payload); resp.Status != 400 {
		t.Fatalf("store: %d %s", resp.Status, resp.Body)
	}
	if resp := r.signal(signalFrames(1), signalArgs(id, "1")...); resp.Status != 400 {
		t.Fatalf("signal: %d %s", resp.Status, resp.Body)
	}
}

func TestWBS08SignalStoreFailures(t *testing.T) {
	t.Run("lookup fails", func(t *testing.T) {
		r := newRig(t)
		r.scaleOf("WBS08", "")
		id := r.session("abc")
		grpid := grpidOf(t, r, id, "17")
		r.faults.set("ECGResultByGrpID")
		if resp := r.signal(signalFrames(1), signalArgs(id, grpid)...); resp.Status != 503 {
			t.Fatalf("%d %s", resp.Status, resp.Body)
		}
	})
	t.Run("reconcile fails", func(t *testing.T) {
		r := newRig(t)
		r.scaleOf("WBS08", "")
		id := r.session("abc")
		grpid := grpidOf(t, r, id, "17")
		r.faults.set("Reconcile")
		if resp := r.signal(signalFrames(1), signalArgs(id, grpid)...); resp.Status != 503 {
			t.Fatalf("%d %s", resp.Status, resp.Body)
		}
	})
	t.Run("unattributed fails", func(t *testing.T) {
		r := newRig(t)
		r.scaleOf("WBS08", "")
		id := r.session("abc")
		grpid := grpidOf(t, r, id, "42")
		r.faults.set("Unattributed")
		if resp := r.signal(signalFrames(1), signalArgs(id, grpid)...); resp.Status != 503 {
			t.Fatalf("%d %s", resp.Status, resp.Body)
		}
	})
	t.Run("mark received fails but the signal is stored", func(t *testing.T) {
		r := newRig(t)
		r.scaleOf("WBS08", "")
		id := r.session("abc")
		grpid := grpidOf(t, r, id, "17")
		r.faults.set("MarkECGSignalReceived")
		if resp := r.signal(signalFrames(1), signalArgs(id, grpid)...); resp.Status != 200 {
			t.Fatalf("%d %s", resp.Status, resp.Body)
		}
	})
}

func TestAnOversizedBodyOnAnUnknownPathIsStillTooLarge(t *testing.T) {
	r := newRig(t)
	resp := r.do("/nowhere", "pad", strings.Repeat("x", 130<<10))
	if resp.Status != 413 {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
}

// grpidOf stages a WBS08 ECG result and returns its grpid as a string, ready for a /v2/signal call.
func grpidOf(t *testing.T, r *rig, id, user string) string {
	t.Helper()
	payload := `{"measures":[{"type":130,"value":1,"unit":0}]}`
	resp := r.do("/measure", "action", "store", "sessionid", id, "userid", user, "meastime", "1766000000", "devtype", "1", "category", "1", "measures", payload)
	if resp.Status != 200 {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	if len(r.st.ecg) != 1 {
		t.Fatalf("no staged result: %+v", r.st.ecg)
	}
	return strconv.FormatInt(r.st.ecg[len(r.st.ecg)-1].ID, 10)
}

func TestWBS08SignalFlushesTheRecordingToTheResolvedUser(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS08", "")
	id := r.session("abc")
	grpid := grpidOf(t, r, id, "17") // a known, trusted slot: resolved to a user
	resp := r.signal(signalFrames(3), signalArgs(id, grpid)...)
	if resp.Status != 200 || strings.TrimSpace(string(resp.Body)) != `{"status":0}` {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	// The first reconcile stored the classification; the second carries the signal's channels.
	if len(r.rd.reconciles) != 2 || len(r.rd.reconciles[1].req.Series) != 4 {
		t.Fatalf("reconciles %+v", r.rd.reconciles)
	}
	for ch, s := range r.rd.reconciles[1].req.Series {
		if s.Channel != ch+1 || s.ExternalID != "7:"+grpid+strconv.Itoa(ch+1) || s.SamplingHz != 500 || len(s.Samples) != 3 {
			t.Fatalf("channel %d: %+v", ch, s)
		}
		// The raw samples travel unconverted: no claim about their physical unit or meaning.
		for i, v := range s.Samples {
			if v != float64(i*4+ch+1) {
				t.Fatalf("channel %d sample %d: got %v", ch, i, v)
			}
		}
		if len(s.Values) != 0 {
			t.Fatalf("channel %d: an unverified classification was added to the series: %+v", ch, s.Values)
		}
	}
	// A repeat of the same signal (the device resent it) does not write it again.
	resp = r.signal(signalFrames(3), signalArgs(id, grpid)...)
	if resp.Status != 200 || len(r.rd.reconciles) != 2 {
		t.Fatalf("a repeat signal was processed again: %d %+v", resp.Status, r.rd.reconciles)
	}
}

func TestWBS08SignalFlushesTheRecordingToTheUnattributedGroup(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS08", "")
	id := r.session("abc")
	grpid := grpidOf(t, r, id, "42") // no slot: stays with the device
	if len(r.rd.unattributed) != 1 {
		t.Fatalf("unattributed %+v", r.rd.unattributed)
	}
	resp := r.signal(signalFrames(2), signalArgs(id, grpid)...)
	if resp.Status != 200 {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	if len(r.rd.unattributed) != 2 {
		t.Fatalf("unattributed %+v", r.rd.unattributed)
	}
	g := r.rd.unattributed[1].in.Group
	if len(g.Measurements) != 1 || g.Measurements[0].Values["afib_result"] != 1 || len(g.Series) != 4 {
		t.Fatalf("the classification did not travel with the signal: %+v", g)
	}
}

func TestWBS08SignalRefusesAGrpidThatIsNotThisDevicesOwn(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS08", "")
	id := r.session("abc")
	for _, tc := range []struct {
		name, grpid string
	}{
		{"unknown", "999999"}, {"zero", "0"}, {"not a number", "x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := r.signal(signalFrames(1), signalArgs(id, tc.grpid)...)
			if resp.Status != 400 {
				t.Fatalf("%d %s", resp.Status, resp.Body)
			}
		})
	}
}

func TestWBS08SignalValidatesTheBodyLength(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS08", "")
	id := r.session("abc")
	grpid := grpidOf(t, r, id, "17")
	for _, tc := range []struct {
		name string
		body []byte
	}{
		{"empty", nil},
		{"too short", []byte{1, 2, 3}},
		{"not a multiple of 8", signalFrames(3)[:17]},
		{"over the limit", make([]byte, 120008)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := r.signal(tc.body, signalArgs(id, grpid)...)
			if resp.Status != 400 {
				t.Fatalf("%d %s", resp.Status, resp.Body)
			}
			if len(r.rd.reconciles) != 1 {
				t.Fatal("an invalid signal was still stored")
			}
		})
	}
}

func TestWBS08SignalValidatesMetaTotalSize(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS08", "")
	id := r.session("abc")
	grpid := grpidOf(t, r, id, "17")
	if resp := r.signal(signalFrames(2), append(signalArgs(id, grpid), "metatotalsize", "999")...); resp.Status != 400 {
		t.Fatalf("mismatched metatotalsize: %d %s", resp.Status, resp.Body)
	}
	if len(r.rd.reconciles) != 1 {
		t.Fatal("a mismatched signal was still stored")
	}
	if resp := r.signal(signalFrames(2), append(signalArgs(id, grpid), "metatotalsize", "16")...); resp.Status != 200 {
		t.Fatalf("matching metatotalsize: %d %s", resp.Status, resp.Body)
	}
}

func TestWBS08SignalRejectsUnconfirmedMetadata(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS08", "")
	id := r.session("abc")
	for _, bad := range [][]string{
		{"signaltype", "1"}, {"metaformat", "1"}, {"metasize", "4"},
		{"metaresolution", "8"}, {"metachannel", "2"}, {"metafreq", "0"},
	} {
		grpid := grpidOf(t, r, id, "17")
		args := signalArgs(id, grpid)
		for i, k := range args {
			if k == bad[0] {
				args[i+1] = bad[1]
			}
		}
		resp := r.signal(signalFrames(1), args...)
		if resp.Status != 400 {
			t.Fatalf("%s=%s: %d %s", bad[0], bad[1], resp.Status, resp.Body)
		}
	}
}

func TestWBS08SegmentalMeasuresAndFeatures(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS08", "")
	r.st.slots[0].Screens = "2,1,20"
	r.st.slots[0].Pacemaker = true
	id := r.session("abc")
	result := r.do("/v2/feature", "action", "getbydevice", "sessionid", id)
	if result.Status != 200 || !strings.Contains(string(result.Body), `{"id":50,"active":true}`) || !strings.Contains(string(result.Body), `{"id":4,"active":true}`) {
		t.Fatalf("%d %s", result.Status, result.Body)
	}
	g := fmt.Sprintf(`{"meastime":%d,"measures":[{"type":177,"value":500,"unit":0,"position":3}]}`, t0.Unix())
	if status := r.upload(id, []string{"17"}, groups(g)); status != 200 || r.rd.reconciles[0].req.Measurements[0].Values["impedance_50k_left_arm_ohm"] != 500 {
		t.Fatal(status, r.rd.reconciles)
	}
	slots, err := CheckSlots(model("WBS08"), 7, []SlotInput{{UserID: 1, ShortName: "A", Pacemaker: true}})
	if err != nil || !slots[0].Pacemaker {
		t.Fatal(slots, err)
	}
	if _, err := CheckSlots(model("WBS13"), 7, []SlotInput{{UserID: 1, ShortName: "A", Pacemaker: true}}); err == nil {
		t.Fatal("pacemaker accepted")
	}
}
