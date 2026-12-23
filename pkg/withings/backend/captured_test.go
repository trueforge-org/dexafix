package scalebackend

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/withings/capturecheck"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

func capture(ids string) capturecheck.Capture {
	return capturecheck.Capture{
		Roster: []byte(ids), CTP: &scaleproto.CTP{Goff: 3600, Dst: 5, Ngoff: 7200}, Ind: &capturecheck.Ind{FM: 3, TMP: 11, W: 1},
		Screen: []byte(`{"status":0,"body":{"a":1}}`), Summary: []byte(`{"status":0,"body":[]}`),
	}
}

func TestACaptureIsAppliedByYOWsRules(t *testing.T) {
	wbs06 := model("WBS06")
	first := ApplyCapture(wbs06, "", capture(`[{"id":17,"sn":"A","fn":"Al"}]`))
	c := parseCaptured(first)
	if c.Ind == nil || *c.Ind.TMP != 11 || *c.Ind.FM != 3 || c.CTP.Goff != 3600 || len(c.Screen) == 0 || len(c.Summary) == 0 {
		t.Fatalf("%s", first)
	}
	// A second capture changes neither the roster nor the settings.
	again := capture(`[{"id":99}]`)
	again.Ind.TMP = 99
	if got := ApplyCapture(wbs06, first, again); got != first {
		t.Fatalf("%s != %s", got, first)
	}
	// The WS-30 and WS-50 take the people only.
	if got := parseCaptured(ApplyCapture(model("WS30"), "", capture(`[{"id":1}]`))); got.Ind != nil || got.CTP != nil || got.Screen != nil || len(got.Roster) == 0 {
		t.Fatalf("%+v", got)
	}
	want := []CapturedPerson{{ID: 17, ShortName: "A", Name: "Al"}}
	if got := CapturedPeople(first); !reflect.DeepEqual(got, want) || len(CapturedPeople("")) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestCapturedPeopleTakenOffAreRememberedAndNotKept(t *testing.T) {
	wbs06, ws30 := model("WBS06"), devicemodel.Model{}
	stored := `{"roster":[{"id":1},{"id":2},{"id":3}]}`
	if got := KeptIDs(wbs06, stored, []int{2}); !slices.Equal(got, []int{1, 3}) {
		t.Fatal(got)
	}
	if got := KeptIDs(ws30, stored, nil); got != nil {
		t.Fatal(got)
	}
	out, changed := ForgetCaptured(stored, []int{1, 9})
	if !changed || !strings.Contains(out, `"left":[1]`) || !slices.Equal(KeptIDs(wbs06, out, nil), []int{2, 3}) {
		t.Fatal(out)
	}
	if same, changed := ForgetCaptured(out, []int{1}); changed || same != out {
		t.Fatal(same)
	}
}

func TestLoginOfACapturedScaleSendsTheOverlaidRosterAndOffsets(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS04", `{"ctp":{"goff":100,"dst":5,"ngoff":200},"roster":[{"id":99,"sn":"X","fn":"Kept","cs":"2"}]}`)
	d := r.mem.devs[7]
	d.TimeZone = ""
	r.mem.devs[7] = d
	status, body := r.loginBody()
	if status != 200 || !strings.Contains(body, `"ctp":{"goff":100,"dst":5,"ngoff":200}`) || !strings.Contains(body, `"sp":{"users":[{"id":99,"sn":"X","fn":"Kept","cs":"2"},`) {
		t.Fatal(status, body)
	}
	r = newRig(t)
	r.scaleOf("WBS04", `{"roster":"not a list"}`)
	if status, body := r.loginBody(); status != 503 {
		t.Fatal(status, body)
	}
}

func TestSlotsWithoutANumberSkipTheReservedOnes(t *testing.T) {
	got, err := CheckSlots(model("WBS06"), 7, []SlotInput{{UserID: 1, ShortName: "A"}}, 1, 2)
	if err != nil || got[0].YOWUserID != 3 {
		t.Fatal(got, err)
	}
}
