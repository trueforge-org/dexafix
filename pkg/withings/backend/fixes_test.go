package scalebackend

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

func (r *rig) scaleOf(model, captured string) {
	sc := r.st.scales[macKey]
	sc.Model, sc.Captured = model, captured
	r.st.scales[macKey] = sc
}

// loginBody is a login with the right hash that returns the whole reply.
func (r *rig) loginBody(extra ...string) (int, string) {
	r.t.Helper()
	code := r.once()
	m := model(r.st.scales[macKey].Model)
	kv := []string{"action", "new", "auth", macText, "hash", scaleproto.LoginHash(m, macText, secret, code)}
	if m.SendsHashMethod {
		kv = append(kv, "hashmethod", "sha256")
	}
	resp := r.do("/session", append(kv, extra...)...)
	return resp.Status, string(resp.Body)
}

func TestIndFollowsTheModelDefaultsAndNotTheReportedMask(t *testing.T) {
	for _, c := range []struct{ model, want string }{
		{"WBS05", `"ind":{"stp":0,"fm":3,"ws":0,"tmp":11,"w":1,"imt":1,"f":0,"g":98067}`},
		{"WBS05S", `"ind":{"stp":0,"fm":3,"ws":0,"tmp":11,"w":1,"imt":1,"f":0,"g":98067}`},
		{"WBS13", `"ind":{"stp":0,"fm":0,"ws":0}`},
	} {
		r := newRig(t)
		r.scaleOf(c.model, "")
		status, body := r.loginBody("feature_mask", "1234")
		if status != 200 || !strings.Contains(body, c.want) {
			t.Fatalf("%s: %d %s", c.model, status, body)
		}
	}
}

func TestARosterThatNeedsACapturedBaselineIsNotSentWithoutOne(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS04", "")
	if status, body := r.loginBody(); status != 503 {
		t.Fatalf("WBS04 without settings: %d %s", status, body)
	}
	for _, c := range []struct {
		captured string
		sp       bool
	}{{`{}`, false}, {`{"roster":[{"id":1}]}`, true}} {
		r = newRig(t)
		r.scaleOf("WBS04", c.captured)
		status, body := r.loginBody()
		if status != 200 || strings.Contains(body, `"sp"`) != c.sp {
			t.Fatalf("WBS04 with %s: %d %s", c.captured, status, body)
		}
	}
	r = newRig(t)
	r.scaleOf("WS50", "")
	if status, body := r.loginBody(); status != 200 || strings.Contains(body, `"sp"`) {
		t.Fatalf("WS50 without a baseline: %d %s", status, body)
	}
}

func TestASlotWithoutAWeightLearnsItWhenTheRosterIsBuilt(t *testing.T) {
	r := newRig(t)
	r.st.slots[0].Reference = ""
	r.rd.weight, r.rd.weightOK = 81.5, true
	_, body := r.loginBody()
	if !strings.Contains(body, `"wt":81.5`) || r.st.slots[0].Reference == "" {
		t.Fatal(body, r.st.slots[0].Reference)
	}
	r = newRig(t)
	r.rd.weight, r.rd.weightOK = 81.5, true
	r.st.slots[0].Reference = ""
	r.faults.set("UpdateReference") // nothing is learned, so nobody can be sent: no zero goes to the scale
	if status, body := r.loginBody(); status != 503 || strings.Contains(body, `"wt"`) {
		t.Fatal(status, body)
	}
}

func TestADeletedSessionOpensNothingAndCanBeDeletedAgain(t *testing.T) {
	r := newRig(t)
	id := r.session("abc")
	del := func() string {
		res := r.do("/session", "action", "delete", "sessionid", id)
		return fmt.Sprint(res.Status, " ", strings.TrimSpace(string(res.Body)))
	}
	for i := 0; i < 2; i++ {
		if got := del(); got != `200 {"status":0}` {
			t.Fatal(i, got)
		}
	}
	if res := r.do("/v2/event", "action", "fire", "sessionid", id, "type", "1", "epoch", "1766000000"); res.Status != 403 {
		t.Fatal(res.Status)
	}
	r = newRig(t)
	r.session("abc")
	r.faults.set("CreateSession")
	if res := r.do("/session", "action", "delete", "sessionid", "abc"); res.Status != 503 {
		t.Fatal(res.Status)
	}
}

func TestTooLargeAndTooManyCodesAnswerAsYOWWithoutAStatusMember(t *testing.T) {
	r := newRig(t)
	res := r.do("/once", "action", "get", "pad", strings.Repeat("x", 130<<10))
	if res.Status != 413 || strings.TrimSpace(string(res.Body)) != `{"error":"body too large"}` {
		t.Fatal(res.Status, string(res.Body))
	}
	r.faults.mu.Lock()
	r.faults.on = map[string]error{"IssueCode": yowstore.ErrTooManyCodes}
	r.faults.mu.Unlock()
	res = r.do("/once", "action", "get")
	if res.Status != 429 || strings.TrimSpace(string(res.Body)) != `{"error":"too many challenges"}` {
		t.Fatal(res.Status, string(res.Body))
	}
}

func TestOnlyFailuresOfAnUnlockedPairFromAQuietAddressCountForTheScale(t *testing.T) {
	r := newRig(t)
	const addr = "203.0.113.9"
	_, byMAC, byAddr := (&call{s: r.svc, addr: addr}).failureKeys(macKey)
	bad := func() {
		r.from(addr, "/session", "action", "new", "auth", macText, "hash", strings.Repeat("0", 64), "hashmethod", "sha256")
	}
	for i := 0; i < PairMax+5; i++ {
		bad()
	}
	if got := r.fl.counts[byMAC]; got != PairMax {
		t.Fatalf("a locked pair still counted for the scale: %d", got)
	}
	if got := r.fl.counts[byAddr]; got != PairMax+5 {
		t.Fatalf("every failure counts for the address: %d", got)
	}
	// Guessing at made-up scales from one address neither locks a known scale nor lets that
	// address add to its count.
	r = newRig(t)
	for i := 0; i < AddrMax; i++ {
		r.from(addr, "/session", "action", "new", "auth", fmt.Sprintf("0024E40000%02X", i), "hash", strings.Repeat("0", 64), "hashmethod", "sha256")
	}
	if status, body := r.login(addr); status != 200 {
		t.Fatal(status, body)
	}
	bad()
	if got := r.fl.counts[byMAC]; got != 0 {
		t.Fatalf("a noisy address counted for the scale: %d", got)
	}
}

// pickyReadings refuses the content of anything that holds a weight of 66 kg.
type pickyReadings struct{ *fakeReadings }

func rejected(v any) error {
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), `"weight_kg":66`) {
		return fmt.Errorf("%w: no", ErrRejected)
	}
	return nil
}

func (p pickyReadings) Reconcile(ctx context.Context, u int64, req bodyapi.ReconcileRequest) (bodyapi.ImportResult, error) {
	if err := rejected(req); err != nil {
		return bodyapi.ImportResult{}, err
	}
	return p.fakeReadings.Reconcile(ctx, u, req)
}

func (p pickyReadings) Unattributed(ctx context.Context, d int64, in bodyapi.UnattributedInput, c []int64) error {
	if err := rejected(in); err != nil {
		return err
	}
	return p.fakeReadings.Unattributed(ctx, d, in, c)
}

func TestContentTheBodyServiceRefusesIsLeftOutAndTheRestIsStored(t *testing.T) {
	at := t0.Unix()
	grp := func(i int64, kg int) string {
		return fmt.Sprintf(`{"meastime":%d,"measures":[{"type":1,"value":%d,"unit":0}]}`, at-i*1000, kg)
	}
	for _, users := range [][]string{{"17"}, nil} {
		r := newRig(t)
		r.svc.c.Readings = pickyReadings{r.rd}
		if got := r.upload(r.session("abc"), users, groups(grp(1, 66), grp(2, 70))); got != 200 {
			t.Fatal(users, got)
		}
		if len(r.rd.reconciles)+len(r.rd.unattributed) != 1 || r.lim.used != 1 {
			t.Fatal(users, len(r.rd.reconciles), len(r.rd.unattributed), r.lim.used)
		}
	}
	// The one-by-one retry still says 503 when the service goes away.
	r := newRig(t)
	r.svc.c.Readings = pickyReadings{r.rd}
	r.faults.set("Reconcile")
	if got := r.upload(r.session("abc"), []string{"17"}, groups(grp(1, 66), grp(2, 70))); got != 503 || r.lim.used != 0 {
		t.Fatal(got, r.lim.used)
	}
}

func TestValuesOutOfRangeAreDroppedAndAGroupWithNothingLeftIsNotStored(t *testing.T) {
	r := newRig(t)
	at := t0.Unix()
	bad := fmt.Sprintf(`{"meastime":%d,"measures":[{"type":1,"value":1,"unit":-3}]}`, at-10)
	good := fmt.Sprintf(`{"meastime":%d,"pad":"%s","measures":[{"type":1,"value":70,"unit":0},{"type":88,"value":500,"unit":0},{"type":207,"value":2000000000,"unit":0}]}`,
		at-20, strings.Repeat("p", 17<<10))
	if got := r.upload(r.session("abc"), []string{"17"}, groups(bad, good)); got != 200 {
		t.Fatal(got)
	}
	req := r.rd.reconciles[0].req
	if len(req.Fetched) != 1 || len(req.Measurements) != 1 || r.lim.used != 1 {
		t.Fatal(len(req.Fetched), len(req.Measurements), r.lim.used)
	}
	m := req.Measurements[0]
	if *req.Fetched[0].WeightKg != 70 || req.Fetched[0].BoneMassKg != nil || len(m.Values) != 1 || m.Raw != nil {
		t.Fatal(m.Values, len(m.Raw))
	}
}

// A factory reset clears imt, f and g, and without them a Body+ stops measuring body composition: a
// scale without a capture gets the defaults, one with a capture its own values or none.
func TestSetupSettingsComeFromTheCaptureElseTheModel(t *testing.T) {
	const roster = `"roster":[{"id":99,"sn":"X","fn":"Kept","cs":"2"}]`
	for name, c := range map[string]struct{ model, captured, want string }{
		"no capture":          {"WBS05", "", `"w":1,"imt":1,"f":0,"g":98067}`},
		"captured values":     {"WBS04", `{"ind":{"FM":3,"TMP":11,"W":1,"IMT":0,"F":2,"G":98100},` + roster + `}`, `"imt":0,"f":2,"g":98100}`},
		"capture lacks one":   {"WBS04", `{"ind":{"FM":3,"TMP":11,"W":1,"IMT":1,"F":0},` + roster + `}`, ""},
		"capture without ind": {"WBS04", `{` + roster + `}`, ""},
		"a model without":     {"WBS13", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.scaleOf(c.model, c.captured)
			status, body := r.loginBody()
			if status != 200 {
				t.Fatal(status, body)
			}
			if c.want == "" && strings.Contains(body, `"imt"`) || !strings.Contains(body, c.want) {
				t.Fatal(body)
			}
		})
	}
}

func TestACaptureKeepsItsSetupSettings(t *testing.T) {
	got := capture(`[{"id":1}]`)
	one, two, g := int64(1), int64(2), int64(98100)
	got.Ind.IMT, got.Ind.F, got.Ind.G = &one, &two, &g
	want := devicemodel.SetupSettings{IMT: 1, F: 2, G: 98100}
	if s := parseCaptured(ApplyCapture(model("WBS04"), "", got)).setup(model("WBS04")); s == nil || *s != want {
		t.Fatalf("%+v", s)
	}
}
