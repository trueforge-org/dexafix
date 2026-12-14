package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
)

// The details are allowed by an administrator, switched on by the user, and show only Withings
// measurements, with their raw group.
func TestTheWithingsDetailsNeedThePermissionAndTheUsersSwitch(t *testing.T) {
	ctx := context.Background()
	r := newJobRig(t)
	own := func() models.User {
		u, err := r.st.GetUser(ctx, 2)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	at := time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)
	w := mAt("g1", at, models.KindScale, map[string]float64{"weight_kg": 80.5, "withings_type_999": 4})
	w.Raw = json.RawMessage(`{"grpid":1,"measures":[{"value":805,"type":1,"unit":-1,"algo":3,"fm":131}]}`)
	other := mAt("c1", at.Add(time.Hour), models.KindBloodPressure, map[string]float64{"systolic_bp_mmhg": 120})
	other.Source = "csv"
	seedMeasurements(t, r.st, 2, w, other)

	forbidden := func(when string) {
		t.Helper()
		if _, err := r.api.WithingsDetails(r.alice, 2, ""); !apiclient.IsCode(err, apiclient.CodeForbidden) {
			t.Fatalf("%s: %v", when, err)
		}
	}
	forbidden("before anything")
	if f, err := r.api.SetWithingsVerbose(r.alice, 2, true); err != nil || f.Message != withingsDetailsNotAllowed || own().WithingsVerbose {
		t.Fatalf("switching on before the permission: %+v %v", f, err)
	}
	if _, err := r.api.AdminSetWithingsVerbose(r.alice, 2, true); err == nil {
		t.Fatal("a user allowed their own details")
	}
	if res, err := r.api.AdminSetWithingsVerbose(r.root, 2, true); err != nil || !strings.Contains(res.Message, "may now switch on the Withings details") {
		t.Fatalf("allowing: %+v %v", res, err)
	}
	page, err := r.api.AdminPage(r.root, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range page.Users {
		if x.ID == 2 && !x.WithingsVerbose {
			t.Fatal("the admin page does not show the permission")
		}
	}
	forbidden("allowed but not switched on")
	settings, err := r.api.SettingsPage(r.alice, 2, "")
	if err != nil || settings.Withings == nil || !settings.Withings.VerboseAllowed || settings.Withings.VerboseOn {
		t.Fatalf("settings before the switch: %+v %v", settings.Withings, err)
	}

	if f, err := r.api.SetWithingsVerbose(r.alice, 2, true); err != nil || f.Message != "The Withings details are on." {
		t.Fatalf("switching on: %+v %v", f, err)
	}
	if settings, _ = r.api.SettingsPage(r.alice, 2, ""); !settings.Withings.VerboseOn {
		t.Fatal("the settings page does not show the switch on")
	}
	got, err := r.api.WithingsDetails(r.alice, 2, "")
	if err != nil || len(got.Measurements) != 1 {
		t.Fatalf("details: %+v %v", got, err)
	}
	if m := got.Measurements[0]; m.Source != "withings" || m.Values["withings_type_999"] != 4 || !strings.Contains(string(m.Raw), `"fm":131`) {
		t.Fatalf("the measurement: %+v", m)
	}
	if _, err := r.api.WithingsDetails(r.alice, 2, "not-a-cursor"); !apiclient.IsCode(err, apiclient.CodeInvalid) {
		t.Fatalf("a bad cursor: %v", err)
	}

	if f, err := r.api.SetWithingsVerbose(r.alice, 2, false); err != nil || f.Message != "The Withings details are off." || own().WithingsVerbose {
		t.Fatalf("switching off: %+v %v", f, err)
	}
	forbidden("switched off")
	if _, err := r.api.SetWithingsVerbose(r.alice, 2, true); err != nil {
		t.Fatal(err)
	}
	if res, err := r.api.AdminSetWithingsVerbose(r.root, 2, false); err != nil || !strings.Contains(res.Message, "are off for alice") {
		t.Fatalf("forbidding: %+v %v", res, err)
	}
	if u := own(); u.WithingsVerboseAllowed || u.WithingsVerbose {
		t.Fatalf("forbidding left %+v", u)
	}
	forbidden("forbidden again")
}

func TestTheWithingsDetailsFailCleanly(t *testing.T) {
	ctx := context.Background()
	r := newJobRig(t)
	r.flaky.failOn("SetUserWithingsVerboseAllowed")
	if _, err := r.api.AdminSetWithingsVerbose(r.root, 2, true); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Fatalf("allowing when the store fails: %v", err)
	}
	r.flaky.heal()
	if err := r.st.SetUserWithingsVerboseAllowed(ctx, 2, true); err != nil {
		t.Fatal(err)
	}
	r.flaky.failOn("SetUserWithingsVerbose")
	if _, err := r.api.SetWithingsVerbose(r.alice, 2, true); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Fatalf("switching on when the store fails: %v", err)
	}
	r.flaky.heal()
	if err := r.st.SetUserWithingsVerbose(ctx, 2, true); err != nil {
		t.Fatal(err)
	}
	r.b.body = bodyService{c: bodyDown(t)}
	if _, err := r.api.WithingsDetails(r.alice, 2, ""); err == nil {
		t.Fatal("details from a body service that is down")
	}
}

// The pages: the admin button, the switch in Settings and the details page with every value and the
// raw group.
func TestTheWithingsDetailsPagesInTheBrowser(t *testing.T) {
	ts, c, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, c, "alice")
	ctx := context.Background()
	at := time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)
	w := mAt("g1", at, models.KindScale, map[string]float64{"weight_kg": 80.5, "withings_type_999": 4})
	w.Raw = json.RawMessage(`{"grpid":1,"measures":[{"value":805,"type":1,"unit":-1,"fm":131}]}`)
	big := mAt("g2", at.Add(time.Hour), models.KindOther, map[string]float64{"spo2_pct": 97})
	seedMeasurements(t, st, 1, w, big)

	if code, _ := body(t, c, ts.URL+"/u/1/withings-details"); code != 403 {
		t.Fatalf("the page before the permission: %d", code)
	}
	if err := st.SetUserWithingsVerboseAllowed(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	if _, b := body(t, c, ts.URL+"/u/1/settings"); !strings.Contains(b, "Switch on Withings details") || strings.Contains(b, "Open Withings details") {
		t.Fatal("the settings page does not offer the switch")
	}
	if r := post(t, c, ts.URL+"/u/1/withings/verbose", url.Values{"enabled": {"1"}}); r.StatusCode != 303 || !strings.Contains(r.Header.Get("Location"), "#withings") {
		t.Fatalf("switching on: %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	if _, b := body(t, c, ts.URL+"/u/1/settings"); !strings.Contains(b, `href="/u/1/withings-details"`) {
		t.Fatal("the settings page does not link the details")
	}
	code, b := body(t, c, ts.URL+"/u/1/withings-details")
	if code != 200 {
		t.Fatalf("details page: %d", code)
	}
	for _, want := range []string{"Withings details", "2026-03-01 07:00:00", "withings_type_999", "80.5", "spo2_pct", "&#34;fm&#34;: 131", "too large to keep"} {
		if !strings.Contains(b, want) {
			t.Errorf("the details page lacks %q", want)
		}
	}
	if code, _ := body(t, c, ts.URL+"/u/1/withings-details?before=garbage"); code != 400 {
		t.Errorf("a bad cursor: %d", code)
	}
	if _, b := body(t, c, ts.URL+"/admin"); !strings.Contains(b, "Disallow Withings details") {
		t.Error("the admin page does not show the permission")
	}
}
