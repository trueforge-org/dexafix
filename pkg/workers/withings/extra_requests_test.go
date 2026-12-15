package withings

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
)

func intp(v int) *int { return &v }

func conductanceGroup(id int64, value int64) measureGroup {
	return measureGroup{GrpID: id, Category: 1, Date: ts("2026-03-01T07:00").Unix(), Measures: []measure{{Value: value, Type: skinConductanceType, Unit: 0}}}
}

func TestSkinConductanceIsAskedForByItselfAndPaged(t *testing.T) {
	w, f, _ := setup(t)
	f.extraPageSize = 2
	f.extra = []measureGroup{conductanceGroup(1, 10), conductanceGroup(2, 20), conductanceGroup(3, 30)}
	start, end := ts("2026-03-01T00:00"), ts("2026-03-02T00:00")
	got, err := w.getSkinConductance(context.Background(), "at", start, end)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[2].GrpID != 3 {
		t.Fatalf("groups: %+v", got)
	}
	if n := len(f.events); n != 2 {
		t.Fatalf("want 2 pages, events %v", f.events)
	}
}

func TestSkinConductanceWithoutAWindowSendsNoDates(t *testing.T) {
	w, f, _ := setup(t)
	f.extra = []measureGroup{conductanceGroup(1, 10)}
	got, err := w.getSkinConductance(context.Background(), "at", time.Time{}, time.Time{})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestSkinConductanceFailures(t *testing.T) {
	t.Run("the API refuses the request", func(t *testing.T) {
		w, f, _ := setup(t)
		f.extraFail = true
		if _, err := w.getSkinConductance(context.Background(), "at", time.Time{}, time.Time{}); err == nil {
			t.Fatal("expected an error")
		}
	})
	t.Run("it never stops saying there is more", func(t *testing.T) {
		w, f, _ := setup(t)
		f.extraPageSize = 1
		f.extra = make([]measureGroup, 150)
		for i := range f.extra {
			f.extra[i] = conductanceGroup(int64(i+1), 1)
		}
		got, err := w.getSkinConductance(context.Background(), "at", time.Time{}, time.Time{})
		if err != nil || len(got) != 100 {
			t.Fatalf("want the 100 pages it reads, got %d, %v", len(got), err)
		}
	})
}

func TestMergeGroupsAddsWhatTheExtraGroupsHave(t *testing.T) {
	algo := int64(7)
	other := int64(9)
	groups := []measureGroup{
		{GrpID: 1, Measures: []measure{{Type: 1, Value: 80}}, Raw: []byte(`{"first":true}`)},
		{GrpID: 2, Measures: []measure{{Type: 1, Value: 70}}, Info: models.WithingsGroupInfo{Meta: map[string]models.ValueMeta{"weight": {Algo: &algo}}}},
	}
	extra := []measureGroup{
		{GrpID: 1, Measures: []measure{{Type: 1, Value: 99}, {Type: 229, Value: 5}}, Raw: []byte(`{"second":true}`),
			Info: models.WithingsGroupInfo{Meta: map[string]models.ValueMeta{"skin": {Algo: &algo}}}},
		{GrpID: 2, Info: models.WithingsGroupInfo{Meta: map[string]models.ValueMeta{"weight": {Algo: &other}, "skin": {Algo: &other}}}},
		{GrpID: 3, Measures: []measure{{Type: 229, Value: 6}}},
	}
	got := mergeGroups(groups, extra)
	if len(got) != 3 || got[2].GrpID != 3 {
		t.Fatalf("groups: %+v", got)
	}
	if len(got[0].Measures) != 2 || got[0].Measures[0].Value != 80 || got[0].Measures[1].Type != 229 {
		t.Fatalf("measures of group 1: %+v", got[0].Measures)
	}
	if string(got[0].Raw) != `{"first":true}` || *got[0].Info.Meta["skin"].Algo != 7 {
		t.Fatalf("raw %s, meta %+v", got[0].Raw, got[0].Info.Meta)
	}
	if m := got[1].Info.Meta; *m["weight"].Algo != 7 || *m["skin"].Algo != 9 {
		t.Fatalf("meta of group 2 must keep what it had and gain what it lacked: %+v", m)
	}
}

func TestHasMeasureComparesTypeAndPosition(t *testing.T) {
	ms := []measure{{Type: 173, Position: intp(1)}, {Type: 5}}
	for name, tc := range map[string]struct {
		m    measure
		want bool
	}{
		"same type without a position":     {measure{Type: 5}, true},
		"same type and position":           {measure{Type: 173, Position: intp(1)}, true},
		"same type, another position":      {measure{Type: 173, Position: intp(2)}, false},
		"same type, position only on one":  {measure{Type: 173}, false},
		"same type, position only on ours": {measure{Type: 5, Position: intp(1)}, false},
		"another type":                     {measure{Type: 6}, false},
	} {
		if got := hasMeasure(ms, tc.m); got != tc.want {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}

func TestGetDevices(t *testing.T) {
	ctx := context.Background()
	t.Run("a hashed id wins over the plain one, and the session dates are read", func(t *testing.T) {
		w, f, _ := setup(t)
		f.devices = []map[string]any{
			{"type": "Scale", "model": "Body Scan", "model_id": 56, "battery": "high", "deviceid": "plain", "hash_deviceid": "hashed", "timezone": "Europe/Paris", "fw": "2506", "first_session_date": 1700000000, "last_session_date": 1800000000},
			{"deviceid": "plain-only"},
			{"type": "Ghost"},
		}
		got, err := w.getDevices(ctx, "at")
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 {
			t.Fatalf("a device without an id must be skipped: %+v", got)
		}
		d := got[0]
		if d.Source != Provider || d.ExternalID != "hashed" || d.Type != "Scale" || d.Model != "Body Scan" || d.ModelID == nil || *d.ModelID != 56 ||
			d.Battery != "high" || d.Firmware != "2506" || d.Timezone != "Europe/Paris" {
			t.Fatalf("device: %+v", d)
		}
		if d.FirstSession == nil || !d.FirstSession.Equal(time.Unix(1700000000, 0)) || d.LastSession == nil || !d.LastSession.Equal(time.Unix(1800000000, 0)) {
			t.Fatalf("sessions: %v %v", d.FirstSession, d.LastSession)
		}
		if got[1].ExternalID != "plain-only" || got[1].FirstSession != nil || got[1].LastSession != nil {
			t.Fatalf("second device: %+v", got[1])
		}
	})
	t.Run("the API refuses the request", func(t *testing.T) {
		w, f, _ := setup(t)
		f.noDevice = true
		if _, err := w.getDevices(ctx, "at"); err == nil {
			t.Fatal("expected an error")
		}
	})
}

func TestAFailingExtraRequestDoesNotFailTheImport(t *testing.T) {
	for name, set := range map[string]func(f *fakeWithings){
		"the skin conductance request fails": func(f *fakeWithings) { f.extraFail = true },
		"the device request is refused":      func(f *fakeWithings) { f.noDevice = true },
	} {
		t.Run(name, func(t *testing.T) {
			w, f, rec := setup(t)
			f.groups = []measureGroup{grp(1, "2026-03-01T07:00", 80000)}
			set(f)
			res, err := w.importReadings(context.Background(), workerapi.ImportPayload{App: app, Credentials: creds(t, fresh())}, rec.save)
			if err != nil || len(res.Readings) != 1 || len(res.Devices) != 0 {
				t.Fatalf("result %+v, error %v", res, err)
			}
		})
	}
}

func TestSkinConductanceIsMergedIntoTheImport(t *testing.T) {
	w, f, rec := setup(t)
	f.groups = []measureGroup{grp(1, "2026-03-01T07:00", 80000)}
	f.extra = []measureGroup{conductanceGroup(1, 10)}
	f.devices = []map[string]any{{"hash_deviceid": "d1"}}
	res, err := w.importReadings(context.Background(), workerapi.ImportPayload{App: app, Credentials: creds(t, fresh())}, rec.save)
	if err != nil || len(res.Readings) != 1 || len(res.Devices) != 1 {
		t.Fatalf("result %+v, error %v", res, err)
	}
}

func TestACanceledJobStopsDuringAnExtraRequest(t *testing.T) {
	for _, during := range []string{"conductance", "devices"} {
		t.Run("canceled during "+during, func(t *testing.T) {
			w, f, rec := setup(t)
			f.groups = []measureGroup{grp(1, "2026-03-01T07:00", 80000)}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			// the fake answers only after the import has returned, so the cancel is what ends the call
			f.gate = make(chan struct{})
			defer close(f.gate)
			f.onCall = func(ev string) bool {
				if ev == during {
					cancel()
				}
				return ev == during
			}
			_, err := w.importReadings(ctx, workerapi.ImportPayload{App: app, Credentials: creds(t, fresh())}, rec.save)
			if err == nil || !errors.Is(err, context.Canceled) {
				t.Fatalf("want the context error, got %v", err)
			}
		})
	}
}
