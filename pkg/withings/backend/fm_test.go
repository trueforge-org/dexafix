package scalebackend

import (
	"fmt"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

func TestAWeighInHasTheFMTheScaleHadWhenItWeighed(t *testing.T) {
	const h = `[{"fm":3,"at":100},{"fm":4,"at":200},{"fm":null,"at":300}]`
	for at, want := range map[int64]int{50: -1, 100: -1, 101: 3, 200: 3, 201: 4, 301: -1} {
		got := -1
		if fm := fmAt(h, at); fm != nil {
			got = *fm
		}
		if got != want {
			t.Errorf("at %d: %d, want %d", at, got, want)
		}
	}
	if fmAt("", 500) != nil || fmAt("{bad", 500) != nil {
		t.Error("nothing stored is nothing known")
	}
}

func TestOnlyWeighInsAfterASessionDeliveredANewBodyTypeGetIt(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS05", "")
	r.rd.result, r.rd.weight, r.rd.weightOK = bodyapi.ImportResult{Imported: 1}, 80, true
	login := func() {
		t.Helper()
		r.svc.InvalidateRoster(7)
		if status, body := r.loginBody(); status != 200 {
			t.Fatal(status, body)
		}
	}
	login() // delivers the standard 3
	first := r.now.Unix()
	r.now = r.now.Add(time.Hour)
	r.st.slots[0].BodyType = "athlete"
	before := r.now.Unix() - 10 // weighed with the old value
	login()                     // delivers 4
	r.now = r.now.Add(time.Hour)
	login() // the same again is not noted twice
	if got := len(fmHistory(r.st.slots[0].FMSent)); got != 2 {
		t.Fatal(r.st.slots[0].FMSent)
	}
	bare := func(at int64) string {
		return fmt.Sprintf(`{"meastime":%d,"measures":[{"type":1,"value":80000,"unit":-3},{"type":8,"value":1500,"unit":-2}]}`, at)
	}
	for range 2 { // a group that is sent again keeps its label
		if got := r.upload(r.session("abc"), []string{"17"}, groups(bare(first-10), bare(before), bare(r.now.Unix()-5))); got != 200 {
			t.Fatal(got)
		}
		req := r.rd.reconciles[len(r.rd.reconciles)-1].req
		if m := req.Fetched[0].Meta; m != nil {
			t.Errorf("before anything was delivered: %+v", m)
		}
		if m := req.Fetched[1].Meta; m == nil || *m.FM != 3 {
			t.Errorf("before the change arrived: %+v", m)
		}
		if m := req.Fetched[2].Meta; m == nil || *m.FM != 4 {
			t.Errorf("after it: %+v", m)
		}
	}
}

func TestASessionThatCannotBeNotedIsNotAnswered(t *testing.T) {
	for _, fault := range []string{"ListSlots", "UpdateFMSent"} {
		r := newRig(t)
		r.scaleOf("WBS05", "")
		if status, body := r.loginBody(); status != 200 { // the roster is now cached: only the note meets the fault
			t.Fatal(status, body)
		}
		r.st.slots[0].FMSent = ""
		r.faults.set(fault)
		if status, body := r.loginBody(); status != 503 {
			t.Errorf("%s: %d %s", fault, status, body)
		}
	}
}

func TestTheHistoryOfFMIsBounded(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS05", "")
	for i := range maxFMHistory + 3 {
		r.st.slots[0].BodyType = []string{"athlete", "standard"}[i%2]
		r.svc.InvalidateRoster(7)
		r.delivered(int64(100 + i))
	}
	if got := len(fmHistory(r.st.slots[0].FMSent)); got != maxFMHistory {
		t.Error(got)
	}
}
