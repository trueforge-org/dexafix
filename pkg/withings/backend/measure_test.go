package scalebackend

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

func weighIn(at int64) string {
	return fmt.Sprintf(`{"meastime":%d,"algo":218300672,"measures":[`+
		`{"type":1,"value":73250,"unit":-3},{"type":5,"value":60000,"unit":-3},{"type":6,"value":2000,"unit":-2},`+
		`{"type":8,"value":1500,"unit":-2,"position":6},{"type":76,"value":30000,"unit":-3},{"type":77,"value":45000,"unit":-3},`+
		`{"type":88,"value":3000,"unit":-3},{"type":170,"value":8,"unit":0},{"type":155,"value":0,"unit":0},{"type":189,"value":500,"unit":0,"position":6}]}`, at)
}

func pulseOnly(at int64) string {
	return fmt.Sprintf(`{"meastime":%d,"measures":[{"type":11,"value":72,"unit":0}]}`, at)
}

func groups(gs ...string) string { return `{"measuregrps":[` + strings.Join(gs, ",") + `]}` }

func (r *rig) upload(id string, users []string, grs string, extra ...string) int {
	r.t.Helper()
	kv := []string{"action", "batchstore", "sessionid", id, "macaddress", macText, "devtype", "1", "category", "1", "attribstatus", "0", "measuregrps", grs}
	for _, u := range users {
		kv = append(kv, "userid", u)
	}
	return r.do("/measure", append(kv, extra...)...).Status
}

func (r *rig) detail() string {
	for i := len(r.aud.events) - 1; i >= 0; i-- {
		if r.aud.events[i].Action == AuditUpload {
			return r.aud.events[i].Detail
		}
	}
	return ""
}

func TestAnUploadOfOneKnownUserIsReconciledWithTheDeviceAndAudited(t *testing.T) {
	r := newRig(t)
	r.rd.result = bodyapi.ImportResult{Imported: 2}
	r.rd.weight, r.rd.weightOK = 73.25, true
	id := r.session("abc")
	at := t0.Unix() - 100
	if got := r.upload(id, []string{"17"}, groups(weighIn(at), pulseOnly(at), weighIn(at))); got != 200 {
		t.Fatalf("status %d", got)
	}
	if len(r.rd.reconciles) != 1 {
		t.Fatalf("reconciles: %+v", r.rd.reconciles)
	}
	c := r.rd.reconciles[0]
	if c.user != 100 || c.req.Source != models.SourceYOW || c.req.DeviceRef != "device:7" || len(c.req.Devices) != 1 || c.req.Devices[0].ExternalID != macKey {
		t.Fatalf("%+v", c)
	}
	// the weigh-in twice in one upload is one group; the pulse is a measurement without a reading
	if len(c.req.Fetched) != 1 || len(c.req.Measurements) != 2 {
		t.Fatalf("fetched %d, measurements %d", len(c.req.Fetched), len(c.req.Measurements))
	}
	f := c.req.Fetched[0]
	if *f.WeightKg != 73.25 || *f.FatFreeMassKg != 60 || *f.FatRatioPct != 20 || *f.FatMassKg != 15 || *f.MuscleMassKg != 30 ||
		*f.HydrationKg != 45 || *f.BoneMassKg != 3 || *f.VisceralFatIndex != 8 || f.Source != models.SourceYOW || f.Method != models.MethodScale ||
		f.Device == nil || f.Device.ID != macKey || f.Meta == nil || *f.Meta.Algo != 218300672 {
		t.Fatalf("%+v", f)
	}
	var pulse *models.Measurement
	for i := range c.req.Measurements {
		if c.req.Measurements[i].Method == models.MethodDevice {
			pulse = &c.req.Measurements[i]
		}
	}
	if pulse == nil || pulse.Values["heart_pulse"] == 0 && len(pulse.Values) != 1 || pulse.Meta != nil {
		t.Fatalf("%+v", pulse)
	}
	if got := r.detail(); got != "groups=3 stored=2 unassigned=0" {
		t.Fatalf("audit %q", got)
	}
	if !strings.Contains(r.st.slots[0].Reference, "73.25") {
		t.Fatalf("reference %q", r.st.slots[0].Reference)
	}
	if len(r.rd.unattributed) != 0 {
		t.Fatal("nothing unattributed")
	}
}

func TestAnUploadThatChangesNothingKeepsTheReference(t *testing.T) {
	r := newRig(t)
	r.st.slots[0].Reference = ""
	id := r.session("abc")
	if got := r.upload(id, []string{"17"}, groups(weighIn(t0.Unix()-100))); got != 200 {
		t.Fatal(got)
	}
	if r.st.slots[0].Reference != "" {
		t.Fatal("nothing imported, no new reference")
	}
}

func TestGroupsNobodyOwnsOrNobodyCanTrustAreKeptApart(t *testing.T) {
	good := t0.Unix() - 100
	bad := int64(86400) // 1970: not a trusted time
	cases := []struct {
		name   string
		users  []string
		grs    string
		reason string
		cand   int
		stored int
	}{
		{"no userid", nil, groups(weighIn(good)), ReasonUnsure, 0, 0},
		{"two userids", []string{"17", "18"}, groups(weighIn(good)), ReasonUnsure, 2, 0},
		{"an unknown slot", []string{"42"}, groups(weighIn(good)), ReasonUnsure, 0, 0},
		{"a bad clock", []string{"17"}, groups(weighIn(bad)), ReasonUntrusted, 1, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			r.st.slots[0].Reference = ""
			r.st.slots = append(r.st.slots, yowstore.Slot{DeviceID: 7, YOWUserID: 18, UserID: 101})
			r.mem.members = append(r.mem.members, Member{UserID: 101, Name: "Bo"})
			id := r.session("abc")
			if got := r.upload(id, tc.users, tc.grs); got != 200 {
				t.Fatal(got)
			}
			if len(r.rd.reconciles) != 0 || len(r.rd.unattributed) != 1 {
				t.Fatalf("%+v %+v", r.rd.reconciles, r.rd.unattributed)
			}
			u := r.rd.unattributed[0]
			if u.in.Group.Reason != tc.reason || len(u.candidates) != tc.cand || u.in.UntrustedTime != (tc.reason == ReasonUntrusted) {
				t.Fatalf("%+v", u)
			}
			if tc.name == "a bad clock" && r.st.slots[0].Reference != "" {
				t.Fatal("an untrusted time never becomes the reference")
			}
			if got := r.detail(); got != "groups=1 stored=0 unassigned=1" {
				t.Fatalf("audit %q", got)
			}
		})
	}
}

func TestAWeighInOnATakenDayIsKeptApart(t *testing.T) {
	r := newRig(t)
	r.rd.result = bodyapi.ImportResult{Imported: 1, SkippedDays: []string{"2025-12-17"}}
	id := r.session("abc")
	taken := t0.Unix() - 100 // 2025-12-17 20:31 in Amsterdam
	other := t0.Unix() - 3*86400
	if got := r.upload(id, []string{"17"}, groups(weighIn(taken), weighIn(other), pulseOnly(taken))); got != 200 {
		t.Fatal(got)
	}
	if len(r.rd.unattributed) != 1 || r.rd.unattributed[0].in.Group.Reason != ReasonDayTaken {
		t.Fatalf("%+v", r.rd.unattributed)
	}
	if got := r.detail(); got != "groups=3 stored=2 unassigned=1" {
		t.Fatalf("audit %q", got)
	}
	// a user without a known time zone is read in UTC
	r2 := newRig(t)
	r2.mem.members[0].Timezone = "Nowhere/Land"
	r2.rd.result = bodyapi.ImportResult{SkippedDays: []string{"2025-12-17"}}
	if got := r2.upload(r2.session("abc"), []string{"17"}, groups(weighIn(taken))); got != 200 || len(r2.rd.unattributed) != 1 {
		t.Fatalf("%d %+v", got, r2.rd.unattributed)
	}
}

func TestAnUploadIsRefusedBeforeAnythingIsStored(t *testing.T) {
	good := groups(weighIn(t0.Unix() - 100))
	t.Run("invalid payload", func(t *testing.T) {
		r := newRig(t)
		if got := r.upload(r.session("abc"), []string{"17"}, "{nope"); got != 400 {
			t.Fatal(got)
		}
	})
	t.Run("another MAC", func(t *testing.T) {
		r := newRig(t)
		resp := r.do("/measure", "action", "batchstore", "sessionid", r.session("abc"), "macaddress", "00:24:E4:00:00:09", "devtype", "1", "category", "1", "measuregrps", good)
		if resp.Status != 403 {
			t.Fatal(resp.Status)
		}
	})
	t.Run("quota", func(t *testing.T) {
		r := newRig(t)
		r.lim.deny = true
		if got := r.upload(r.session("abc"), []string{"17"}, good); got != 429 {
			t.Fatal(got)
		}
	})
	for _, name := range []string{"Healthy", "ListSlots", "Reconcile", "Unattributed"} {
		t.Run(name+" fails", func(t *testing.T) {
			r := newRig(t)
			r.faults.set(name)
			users := []string{"17"}
			if name == "Unattributed" {
				users = nil
			}
			if got := r.upload(r.session("abc"), users, good); got != 503 {
				t.Fatal(got)
			}
			if len(r.rd.reconciles)+len(r.rd.unattributed) != 0 {
				t.Fatal("stored")
			}
			if len(r.aud.events) != 0 {
				t.Fatalf("no audit entry for a refused upload: %+v", r.aud.events)
			}
		})
	}
	t.Run("a group that cannot be mapped", func(t *testing.T) {
		r := newRig(t)
		var many []string
		for i := 1; i <= 32; i++ {
			many = append(many, fmt.Sprintf(`{"type":%d,"value":1,"unit":0}`, 1000+i))
		}
		g := fmt.Sprintf(`{"meastime":%d,"measures":[%s]}`, t0.Unix()-100, strings.Join(many, ","))
		if got := r.upload(r.session("abc"), []string{"17"}, groups(g)); got != 200 || len(r.rd.reconciles) != 0 || r.lim.used != 0 {
			t.Fatal("left out, not refused: the scale would send it forever", got)
		}
	})
}

func TestTouchFailureOfAnUploadIsOnlyLogged(t *testing.T) {
	r := newRig(t)
	r.faults.set("Touch")
	if got := r.upload(r.session("abc"), nil, groups(weighIn(t0.Unix()-100))); got != 200 {
		t.Fatal(got)
	}
}

func TestConvertRefusesWhatCannotBeStored(t *testing.T) {
	sc := &sessionCtx{dev: Device{ID: 7}, model: model("WBS13")}
	if _, _, err := convert(sc, scaleproto.Group{MeasTime: 1, Measures: []scaleproto.Measure{{Type: 1, Value: 1, Unit: 99}}, Weight: &scaleproto.Measure{}}); err == nil {
		t.Fatal("a unit out of range")
	}
	types := make([]scaleproto.Measure, 0, 80)
	for i := 0; i < 80; i++ {
		types = append(types, scaleproto.Measure{Type: 2000 + i})
	}
	if _, ok, err := convert(sc, scaleproto.Group{MeasTime: 1, Measures: types}); err != nil || ok {
		t.Fatal("an external id that is too long is left out, not refused: the scale would send it forever")
	}
}

// A scale that calculates body fat by each person's fm does not say which it used, so the upload of a
// known person records what the roster carries for them, on a weigh-in with body composition.
func TestAWeighInRecordsTheFatMethodTheScaleWasTold(t *testing.T) {
	const copied = `{"roster":[{"id":5,"fm":3},{"id":17,"sn":"ANN","fm":131,"cs":"2"}]}`
	for name, c := range map[string]struct {
		model, captured, body string
		want                  int // -1: nothing recorded
	}{
		"the chosen body type":    {"WBS05", "", "athlete", 4},
		"the model's standard":    {"WBS05", "", "", 3},
		"the copied value":        {"WBS04", copied, "", 131},
		"a choice over a copy":    {"WBS04", copied, "athlete", 132},
		"a model without it":      {"WBS13", "", "", -1},
		"an unreadable roster":    {"WBS04", `{"roster":{}}`, "", -1},
		"an fm that is no number": {"WBS04", `{"roster":[{"id":17,"sn":"ANN","fm":"x","cs":"2"}]}`, "", -1},
		"a copy without the fm":   {"WBS04", `{"roster":[{"id":17,"sn":"ANN","cs":"2"}]}`, "", -1},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.scaleOf(c.model, c.captured)
			r.st.slots[0].BodyType = c.body
			r.rd.result, r.rd.weight, r.rd.weightOK = bodyapi.ImportResult{Imported: 1}, 73.25, true
			r.delivered(t0.Unix() - 1000)
			at := t0.Unix() - 100
			weightOnly := fmt.Sprintf(`{"meastime":%d,"measures":[{"type":1,"value":73250,"unit":-3}]}`, at-60)
			// A group without "algo" has no metadata of its own to add the fm to.
			bare := fmt.Sprintf(`{"meastime":%d,"measures":[{"type":1,"value":73250,"unit":-3},{"type":8,"value":1500,"unit":-2}]}`, at-120)
			if got := r.upload(r.session("abc"), []string{"17"}, groups(weighIn(at), weightOnly, bare)); got != 200 {
				t.Fatalf("status %d", got)
			}
			req := r.rd.reconciles[0].req
			full, plain := req.Fetched[0], req.Fetched[1]
			if plain.Meta != nil {
				t.Errorf("a weight alone: %+v", plain.Meta)
			}
			if got, meta := req.Fetched[2].Meta, req.Measurements[2].Meta["fat_mass_kg"]; c.want >= 0 && (got == nil || *got.FM != c.want || *meta.FM != c.want) {
				t.Fatalf("without algo: %+v %+v", got, meta)
			}
			m := req.Measurements[0].Meta["fat_mass_kg"]
			w := req.Measurements[0].Meta["weight_kg"]
			if c.want < 0 {
				if full.Meta.FM != nil || m.FM != nil {
					t.Fatalf("%+v %+v", full.Meta, m)
				}
				return
			}
			if full.Meta.FM == nil || *full.Meta.FM != c.want || m.FM == nil || *m.FM != c.want || w.FM == nil || m.Position == nil {
				t.Fatalf("%+v %+v %+v", full.Meta, m, w)
			}
		})
	}
}

// delivered notes what a session at the given time would have sent the scale.
func (r *rig) delivered(at int64) {
	r.t.Helper()
	sc := r.st.scales[macKey]
	ctx := &sessionCtx{scale: sc, dev: r.mem.devs[7], model: model(sc.Model), captured: parseCaptured(sc.Captured)}
	entries, err := r.svc.rosterEntries(context.Background(), ctx, r.now)
	if err != nil {
		return // an unreadable roster delivers nothing
	}
	if err := r.svc.recordFM(context.Background(), 7, entries, at); err != nil {
		r.t.Fatal(err)
	}
	r.svc.InvalidateRoster(7)
}
