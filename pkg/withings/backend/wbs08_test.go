package scalebackend

import (
	"context"
	"fmt"
	"hash/crc32"
	"strings"
	"testing"

	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

// The provisional implementation remains tested directly while its endpoint is disabled.
func provisionalStoreResult(r *rig, kv ...string) scaleapi.ScaleCallResponse {
	r.t.Helper()
	form, err := scaleproto.ParseForm("", values(kv...))
	if err != nil {
		r.t.Fatal(err)
	}
	c := &call{s: r.svc, ctx: context.Background(), now: r.now}
	sc, rep := c.requireSession(form, false)
	if rep != nil {
		r.t.Fatalf("session: %+v", rep)
	}
	return c.storeResult(sc, form)
}

func TestWBS08ResultEndpointIsDisabledWithoutWrites(t *testing.T) {
	for _, user := range []string{"17", "42"} {
		t.Run(user, func(t *testing.T) {
			r := newRig(t)
			r.scaleOf("WBS08", "")
			id := r.session("abc")
			slot := r.st.slots[0]
			session := r.st.sessions["h:"+id]
			payload := `{"measures":[{"type":130,"value":1,"unit":0}]}`
			for i := 0; i < 2; i++ {
				resp := r.do("/measure", "action", "store", "sessionid", id, "userid", user, "meastime", "1766000000", "devtype", "1", "category", "1", "measures", payload)
				if resp.Status != 503 {
					t.Fatalf("status=%d body=%s", resp.Status, resp.Body)
				}
			}
			if r.lim.used != 0 || len(r.rd.reconciles) != 0 || len(r.rd.unattributed) != 0 || len(r.mem.touches) != 0 || len(r.aud.events) != 0 || len(r.st.slots) != 1 || r.st.slots[0] != slot || len(r.st.sessions) != 1 || r.st.sessions["h:"+id] != session {
				t.Fatal("disabled result endpoint modified state")
			}
		})
	}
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
			payload := `{"measures":[{"type":130,"value":1,"unit":0}]}`
			send := func() string {
				resp := provisionalStoreResult(r, "action", "store", "sessionid", r.session("abc"), "userid", tc.user, "meastime", tc.timestamp, "devtype", "1", "category", "1", "measures", payload)
				if resp.Status != 200 {
					t.Fatalf("%d %s", resp.Status, resp.Body)
				}
				return string(resp.Body)
			}
			first := send()
			if second := send(); first != second {
				t.Fatalf("nondeterministic %s %s", first, second)
			}
			if len(r.rd.reconciles) != 2*tc.stored {
				t.Fatalf("reconciles %+v", r.rd.reconciles)
			}
			if tc.stored == 1 {
				m := r.rd.reconciles[0].req.Measurements[0]
				groupID := crc32.ChecksumIEEE([]byte("7:17:1766000000")) & 0x7fffffff
				if m.ExternalID != fmt.Sprintf("ecg:7:%d", groupID) || m.Values["afib_result"] != 1 || string(m.Raw) != payload {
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
		{"reconcile fails", `{"measures":[{"type":130,"value":1,"unit":0}]}`, "Reconcile", "17", 503},
		{"unattributed fails", `{"measures":[{"type":130,"value":1,"unit":0}]}`, "Unattributed", "42", 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			r.scaleOf("WBS08", "")
			if tc.fault != "" {
				r.faults.set(tc.fault)
			}
			resp := provisionalStoreResult(r, "action", "store", "sessionid", r.session("abc"), "userid", tc.user, "meastime", "1766000000", "devtype", "1", "category", "1", "measures", tc.payload)
			if resp.Status != tc.status || r.lim.used != 0 || len(r.rd.reconciles) != 0 || len(r.rd.unattributed) != 0 {
				t.Fatalf("status=%d used=%d", resp.Status, r.lim.used)
			}
		})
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
