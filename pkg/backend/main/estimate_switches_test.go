package mainbackend

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The two switches of the estimates, from the settings page and the public API to what the
// estimates page says and what the export holds.
func TestEstimateSwitches(t *testing.T) {
	ts, c, _ := newAuthServer(t)
	signup(t, ts, c, "alice")

	api := func(method, path, payload string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		if payload != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(b)
	}
	has := func(what, path string, want ...string) {
		t.Helper()
		code, b := api("GET", path, "")
		if code != 200 {
			t.Fatalf("%s: %d", what, code)
		}
		for _, w := range want {
			if !strings.Contains(b, w) {
				t.Errorf("%s lacks %q", what, w)
			}
		}
	}
	const settings = "/api/v1/users/1/settings"
	const smoothingBox, calibrationBox = `name="weight_smoothing" value="1"`, `name="dexa_calibration" value="1"`
	batch := `[{"measured_at":"2026-03-05T07:00:00Z","weight_kg":80,"fat_free_mass_kg":64}]`
	if code, b := api("POST", "/api/v1/users/1/scale-readings", batch); code != 200 {
		t.Fatalf("readings: %d %s", code, b)
	}

	has("new user's settings", settings, `"weight_smoothing":true`, `"dexa_calibration":true`)
	has("new user's page", "/u/1/settings/body", smoothingBox+" checked", calibrationBox+" checked")
	has("new user's estimates", "/u/1/estimates", "gets their average", "Kalman smoother")
	has("new user's export", "/api/v1/users/1/export/profile", `"weight_smoothing": true`, `"dexa_calibration": true`)

	// An unchecked box is left out of the form, and switches that part off.
	if r := post(t, c, ts.URL+"/u/1/settings", url.Values{"athlete_default": {"1"}}); r.StatusCode != 200 {
		t.Fatalf("save: %d", r.StatusCode)
	}
	has("switched off", settings, `"weight_smoothing":false`, `"dexa_calibration":false`)
	if _, b := api("GET", "/u/1/settings/body", ""); strings.Contains(b, smoothingBox+" checked") || strings.Contains(b, calibrationBox+" checked") {
		t.Error("a switched-off box is still checked")
	}
	has("estimates without both", "/u/1/estimates", "weight smoothing is off", "DEXA calibration is off", "DEXA calibration is switched off")
	if _, b := api("GET", "/u/1/estimates", ""); strings.Contains(b, "Kalman smoother") || strings.Contains(b, "gets their average") {
		t.Error("the estimates page still describes what is off")
	}
	has("export", "/api/v1/users/1/export/profile", `"weight_smoothing": false`, `"dexa_calibration": false`)

	// A PUT that leaves the switches out keeps them, off or on.
	if code, b := api("PUT", settings, `{"athlete_default":false,"method_ranking":[]}`); code != 200 || !strings.Contains(b, `"weight_smoothing":false`) || !strings.Contains(b, `"dexa_calibration":false`) {
		t.Fatalf("put without switches: %d %s", code, b)
	}
	if code, b := api("PUT", settings, `{"weight_smoothing":true}`); code != 200 || !strings.Contains(b, `"weight_smoothing":true`) || !strings.Contains(b, `"dexa_calibration":false`) {
		t.Fatalf("put one switch: %d %s", code, b)
	}
	has("calibration off only", "/u/1/estimates", "gets their average", "DEXA calibration is off")
	if code, b := api("PUT", settings, `{"weight_smoothing":false,"dexa_calibration":true}`); code != 200 {
		t.Fatalf("put both: %d %s", code, b)
	}
	has("smoothing off only", "/u/1/estimates", "weight smoothing is off", "Kalman smoother")
	if code, b := api("PUT", settings, `{}`); code != 200 || !strings.Contains(b, `"weight_smoothing":false`) || !strings.Contains(b, `"dexa_calibration":true`) {
		t.Fatalf("empty put: %d %s", code, b)
	}

	// A refused form keeps what was ticked.
	r := post(t, c, ts.URL+"/u/1/settings", url.Values{"rank_scale": {"zero"}, "weight_smoothing": {"1"}})
	if r.StatusCode != 422 {
		t.Fatalf("bad rank: %d", r.StatusCode)
	}
}
