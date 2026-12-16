package mainbackend

import (
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
	"net/url"
	"strings"
	"testing"
)

func TestAScanKeepsTheTimeItWasTakenAt(t *testing.T) {
	ts, c, _ := newServerAndStore(t, builtin.Options{})
	signup(t, ts, c, "alice")
	r := post(t, c, ts.URL+"/u/1/dexa", url.Values{"measured_at": {"2026-03-02"}, "taken_at": {"08:15"}, "weight_kg": {"80"}})
	if r.StatusCode != 303 {
		t.Fatalf("scan with a time: %d", r.StatusCode)
	}
	if code, b := body(t, c, ts.URL+"/u/1/dexa"); code != 200 || !strings.Contains(b, "2026-03-02 08:15") {
		t.Fatalf("the time is not on the page: %d", code)
	}
	if r := post(t, c, ts.URL+"/u/1/dexa", url.Values{"measured_at": {"2026-03-03"}, "taken_at": {"late"}, "weight_kg": {"80"}}); r.StatusCode != 422 {
		t.Fatalf("a time that is not a time: %d, want 422", r.StatusCode)
	}
}

func TestTheScanTimeOfThePublicAPIMustAgreeWithItsDate(t *testing.T) {
	r := newJobRig(t)
	status := func(payload string) int {
		s, _, _ := r.call("POST", "/dexa-scans", payload)
		return s
	}
	if s := status(`{"taken_at":"2026-03-01T08:00:00Z","weight_kg":80}`); s != 201 {
		t.Errorf("a time alone: %d, want 201", s)
	}
	if s := status(`{"measured_at":"2026-03-01T00:00:00Z","taken_at":"2026-03-01T08:00:00Z","weight_kg":80}`); s != 201 {
		t.Errorf("a time on its date: %d, want 201", s)
	}
	if s := status(`{"measured_at":"2026-03-01T00:00:00Z","taken_at":"2026-03-02T08:00:00Z","weight_kg":80}`); s != 400 {
		t.Errorf("a time on another day: %d, want 400", s)
	}
	if s := status(`{"measured_at":"2026-03-01T00:00:00Z","taken_at":"1800-01-01T08:00:00Z","weight_kg":80}`); s != 400 {
		t.Errorf("a time before 1900: %d, want 400", s)
	}
}

func TestAScanRecordsHowAndWhereItWasDone(t *testing.T) {
	ts, c, _ := newServerAndStore(t, builtin.Options{})
	signup(t, ts, c, "alice")
	r := post(t, c, ts.URL+"/u/1/dexa", url.Values{"measured_at": {"2026-03-02"}, "weight_kg": {"80"}, "facility": {"Clinic Zuid"}, "scanner": {"Hologic Horizon W"}, "fasted": {"yes"}, "loaded_last_day": {"1"}})
	if r.StatusCode != 303 {
		t.Fatalf("scan with its context: %d", r.StatusCode)
	}
	_, b := body(t, c, ts.URL+"/u/1/dexa")
	for _, want := range []string{"Hologic Horizon W, Clinic Zuid, fasted, exercise or carb loading"} {
		if !strings.Contains(b, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	post(t, c, ts.URL+"/u/1/dexa", url.Values{"measured_at": {"2026-03-09"}, "weight_kg": {"80"}, "fasted": {"no"}})
	if _, b := body(t, c, ts.URL+"/u/1/dexa"); !strings.Contains(b, "not fasted") {
		t.Error("the page lacks \"not fasted\"")
	}
	long := strings.Repeat("x", 101)
	if r := post(t, c, ts.URL+"/u/1/dexa", url.Values{"measured_at": {"2026-03-10"}, "weight_kg": {"80"}, "facility": {long}}); r.StatusCode != 422 {
		t.Errorf("a facility of 101 characters: %d, want 422", r.StatusCode)
	}
}

func TestTheContextOfAScanComesBackFromThePublicAPI(t *testing.T) {
	r := newJobRig(t)
	if s, _, _ := r.call("POST", "/dexa-scans", `{"measured_at":"2026-03-01T00:00:00Z","weight_kg":80,"scanner":"GE Lunar iDXA","fasted":true}`); s != 201 {
		t.Fatalf("status %d, want 201", s)
	}
	_, b, _ := r.call("GET", "/dexa-scans", "")
	if !strings.Contains(b, `"scanner":"GE Lunar iDXA"`) || !strings.Contains(b, `"fasted":true`) {
		t.Fatalf("the list lacks the context: %s", b)
	}
}

func TestTheCovariatesSettingIsSavedShownAndSentToTheBodyService(t *testing.T) {
	ts, root, _ := newAuthServer(t)
	srv := serverOf(ts)
	signup(t, ts, root, "root")
	subject := func() bool { return srv.body.subject(models.User{ID: 1}).Params.Covariates }
	shown := func() bool {
		return strings.Contains(string(mustGet(t, root, ts.URL+"/admin")), `name="error_covariates" value="1" checked`)
	}
	if subject() || shown() {
		t.Fatal("the covariates are on before anybody asked for it")
	}
	if msg := flashOf(t, post(t, root, ts.URL+"/admin/server", url.Values{"error_covariates": {"1"}})); !strings.Contains(msg, "saved") {
		t.Fatalf("saving: flash %q", msg)
	}
	if !subject() || !shown() || storedSetting(t, srv, settingErrorCovariates) != valueEnabled {
		t.Fatalf("on: sent %v, shown %v, stored %q", subject(), shown(), storedSetting(t, srv, settingErrorCovariates))
	}
	post(t, root, ts.URL+"/admin/server", url.Values{})
	if subject() || shown() {
		t.Fatal("the covariates stayed on after saving without them")
	}
	if (bodyService{}).subject(models.User{}).Params.Covariates {
		t.Fatal("a body service without the setting has the covariates on")
	}
}

func TestTheKalmanSettingIsSavedShownAndSentToTheBodyService(t *testing.T) {
	ts, root, _ := newAuthServer(t)
	srv := serverOf(ts)
	signup(t, ts, root, "root")
	subject := func() bool { return srv.body.subject(models.User{ID: 1}).Params.Kalman }
	shown := func() bool {
		return strings.Contains(string(mustGet(t, root, ts.URL+"/admin")), `name="kalman_smoother" value="1" checked`)
	}
	if subject() || shown() {
		t.Fatal("the Kalman smoother is on before anybody asked for it")
	}
	if msg := flashOf(t, post(t, root, ts.URL+"/admin/server", url.Values{"kalman_smoother": {"1"}})); !strings.Contains(msg, "saved") {
		t.Fatalf("saving: flash %q", msg)
	}
	if !subject() || !shown() || storedSetting(t, srv, settingKalmanSmoother) != valueEnabled {
		t.Fatalf("on: sent %v, shown %v, stored %q", subject(), shown(), storedSetting(t, srv, settingKalmanSmoother))
	}
	if srv.body.subject(models.User{ID: 1}).Params.Covariates {
		t.Fatal("turning on the Kalman smoother turned on the covariates")
	}
	post(t, root, ts.URL+"/admin/server", url.Values{})
	if subject() || shown() {
		t.Fatal("the Kalman smoother stayed on after saving without it")
	}
	if (bodyService{}).subject(models.User{}).Params.Kalman {
		t.Fatal("a body service without the setting has the Kalman smoother on")
	}
}

func TestAPhaseAndTheConditionsOfAWeighInAreRecordedAndShown(t *testing.T) {
	ts, c, _ := newServerAndStore(t, builtin.Options{})
	signup(t, ts, c, "alice")
	r := post(t, c, ts.URL+"/u/1/scale", url.Values{"measured_at": {"2026-03-01T07:30"}, "weight_kg": {"81"}, "fasted": {"yes"}, "phase": {"psmf"}, "loaded_last_day": {"1"}})
	if r.StatusCode != 303 {
		t.Fatalf("weigh-in with conditions: %d", r.StatusCode)
	}
	_, page := body(t, c, ts.URL+"/u/1/scale")
	if !strings.Contains(page, "fasted, exercise or carb loading, PSMF (protein-sparing modified fast)") {
		t.Errorf("the conditions are not on the scale page")
	}
	post(t, c, ts.URL+"/u/1/dexa", url.Values{"measured_at": {"2026-03-02"}, "weight_kg": {"80"}, "phase": {"steroid_bulk"}})
	if _, page := body(t, c, ts.URL+"/u/1/dexa"); !strings.Contains(page, "Steroid bulk") {
		t.Error("the phase of the scan is not on the DEXA page")
	}
	for _, path := range []string{"/u/1/scale", "/u/1/dexa"} {
		form := url.Values{"measured_at": {"2026-03-03"}, "weight_kg": {"80"}, "phase": {"keto"}}
		if path == "/u/1/scale" {
			form.Set("measured_at", "2026-03-03T07:30")
		}
		if r := post(t, c, ts.URL+path, form); r.StatusCode != 422 {
			t.Errorf("%s with an unknown phase: %d, want 422", path, r.StatusCode)
		}
	}
}

func TestTheAPIRefusesAnUnknownPhaseAndKeepsAKnownOne(t *testing.T) {
	r := newJobRig(t)
	for _, c := range []struct{ path, payload string }{
		{"/dexa-scans", `{"measured_at":"2026-03-01T00:00:00Z","weight_kg":80,"phase":"keto"}`},
		{"/scale-readings", `[{"measured_at":"2026-03-01T07:00:00Z","weight_kg":80,"phase":"keto"}]`},
	} {
		if s, _, _ := r.call("POST", c.path, c.payload); s != 400 {
			t.Errorf("%s with an unknown phase: %d, want 400", c.path, s)
		}
	}
	if s, _, _ := r.call("POST", "/scale-readings", `[{"measured_at":"2026-03-01T07:00:00Z","weight_kg":80,"phase":"fasting","fasted":true,"loaded_last_day":false}]`); s != 200 && s != 201 {
		t.Fatalf("a reading with a known phase: %d", s)
	}
	_, b, _ := r.call("GET", "/scale-readings", "")
	if !strings.Contains(b, `"phase":"fasting"`) || !strings.Contains(b, `"fasted":true`) || !strings.Contains(b, `"loaded_last_day":false`) {
		t.Fatalf("the conditions did not come back: %s", b)
	}
}
