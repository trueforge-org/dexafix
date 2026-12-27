package mainbackend

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
)

func algoOf(a, b, c, d int64) *int64 {
	v := a<<24 | b<<16 | c<<8 | d
	return &v
}

func intPtr(v int) *int { return &v }

// versionedScale is a Withings weigh-in of a device whose body composition algorithm has a version.
func versionedScale(id string, at time.Time, device *models.DeviceRef, algo *int64) models.Measurement {
	m := mAt(id, at, models.KindScale, map[string]float64{"weight_kg": 80, "fat_free_mass_kg": 60})
	m.Device = device
	m.Meta = map[string]models.ValueMeta{"fat_free_mass_kg": {Algo: algo, FM: intPtr(131)}}
	return m
}

func TestTheHiddenWithingsVersionsPageSumsEveryUsersDevicesForAdministratorsOnly(t *testing.T) {
	ts, c, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, c, "alice") // the first account is the administrator
	bob := noRedirectClient()
	signup(t, ts, bob, "bob")

	if code, _ := body(t, bob, ts.URL+"/admin/withings-versions"); code != http.StatusNotFound {
		t.Fatalf("the page as a user: %d", code)
	}
	if code, page := body(t, c, ts.URL+"/admin/withings-versions"); code != http.StatusOK || !strings.Contains(page, "No Withings versions found.") {
		t.Fatalf("before any measurement: %d", code)
	}

	scan := &models.DeviceRef{ID: "dev-a", Model: "Body Scan", ModelID: intPtr(6)}
	other := &models.DeviceRef{ID: "dev-b", Model: "Body+"}
	day := time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)
	seedMeasurements(t, st, 1,
		versionedScale("a1", day, scan, algoOf(13, 3, 0, 0)),
		versionedScale("a2", day.AddDate(0, 0, 20), scan, algoOf(13, 3, 1, 0)))
	seedMeasurements(t, st, 2, versionedScale("b1", day.AddDate(0, 0, 21), scan, algoOf(13, 3, 1, 0)), versionedScale("b2", day, other, algoOf(7, 1, 0, 0)))

	code, page := body(t, c, ts.URL+"/admin/withings-versions")
	if code != http.StatusOK {
		t.Fatalf("the page: %d", code)
	}
	for _, want := range []string{"<h2>Body Scan (6)</h2>", "<h2>Body&#43;</h2>", "13.3.0.0", "13.3.1.0", "7.1.0.0", "2026-03-01", "2026-03-21", "Body composition"} {
		if !strings.Contains(page, want) {
			t.Errorf("the versions page lacks %q", want)
		}
	}
	if strings.Contains(page, "bob") {
		t.Error("the versions page names a user")
	}
}

func TestTheWithingsVersionsPageFailsCleanly(t *testing.T) {
	r := newJobRig(t)
	if _, err := r.api.AdminWithingsVersions(r.alice); !apiclient.IsCode(err, apiclient.CodeForbidden) {
		t.Fatalf("a user read the versions: %v", err)
	}
	empty, err := r.api.AdminWithingsVersions(r.root)
	if err != nil || empty.Devices == nil || len(empty.Devices) != 0 {
		t.Fatalf("without measurements: %+v %v", empty, err)
	}
	t.Run("a body service that is down", func(t *testing.T) {
		r.b.body = bodyService{c: bodyDown(t)}
		if _, err := r.api.AdminWithingsVersions(r.root); err == nil {
			t.Fatalf("versions from a body service that is down: %v", err)
		}
	})
}

func TestTheWithingsDetailsPageShowsDevicesVersionsAndWhatWithingsSaysAboutEachValue(t *testing.T) {
	ts, c, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, c, "alice")
	ctx := context.Background()
	if err := st.SetUserWithingsVerboseAllowed(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserWithingsVerbose(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	first := time.Date(2025, 1, 5, 12, 0, 0, 0, time.UTC)
	last := time.Date(2026, 2, 6, 12, 0, 0, 0, time.UTC)
	if _, err := st.UpsertDevices(ctx, 1, []models.Device{
		{Source: "withings", ExternalID: "d1", Type: "Scale", Model: "Body Scan", ModelID: intPtr(6), Battery: "high", Firmware: "1.2.3", FirstSession: &first, LastSession: &last, LastSeen: last},
		{Source: "withings", ExternalID: "d2", Type: "Scale", Model: "Body+", LastSeen: last}, // never connected: no dates
		{Source: "csv", ExternalID: "d3", Type: "Scale", Model: "Not Withings", LastSeen: last},
	}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)
	w := versionedScale("g1", at, &models.DeviceRef{ID: "dev-a", Model: "Body Scan", ModelID: intPtr(6)}, algoOf(13, 3, 1, 0))
	w.Meta["weight_kg"] = models.ValueMeta{Position: intPtr(7), AppPlatform: intPtr(1), AppVersion: intPtr(42)}
	bare := mAt("g2", at.Add(time.Hour), models.KindScale, map[string]float64{"weight_kg": 79}) // no device, no metadata
	seedMeasurements(t, st, 1, w, bare)

	code, page := body(t, c, ts.URL+"/u/1/withings-details")
	if code != http.StatusOK {
		t.Fatalf("the details page: %d", code)
	}
	for _, want := range []string{
		"Body Scan (6)", "Body&#43;", "high", "1.2.3", "2025-01-05", "2026-02-06",
		"algorithm 13.3.1.0, fm 131 (standard fat method)", "position 7, app 1/42", "13.3.1.0", "Body composition",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the details page lacks %q", want)
		}
	}
	if strings.Contains(page, "Not Withings") {
		t.Error("the details page lists a device of another source")
	}
}
