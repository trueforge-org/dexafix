package mainbackend

import (
	"net/url"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
)

func TestTheEstimatesPageShowsTheUncertaintyOfTheSmootherAndRemembersWhatTheUserSees(t *testing.T) {
	ts, c, _ := newServerAndStore(t, builtin.Options{})
	signup(t, ts, c, "alice")
	for i, day := range []string{"2026-03-01", "2026-03-02", "2026-03-03", "2026-03-04"} {
		post(t, c, ts.URL+"/u/1/scale", url.Values{"measured_at": {day + "T07:30"}, "weight_kg": {"82"}, "fat_ratio_pct": {[]string{"20", "20.4", "19.8", "20.1"}[i]}})
	}
	post(t, c, ts.URL+"/u/1/estimates/charts", url.Values{"chart": {"fat_ratio_pct"}})
	page := func() string {
		_, p := body(t, c, ts.URL+"/u/1/estimates?range=all")
		return p
	}
	if p := page(); strings.Contains(p, "Uncertainty</summary>") || strings.Contains(p, `class="band`) || strings.Contains(p, "tile-sd") {
		t.Fatal("the uncertainty is offered without the Kalman smoother")
	}

	if p := page(); !strings.Contains(p, "None: values are shown uncorrected") {
		t.Fatal("without the smoother the calibrations are listed")
	}
	post(t, c, ts.URL+"/admin/server", url.Values{"kalman_smoother": {"1"}})
	p := page()
	if strings.Contains(p, "None: values are shown uncorrected") || strings.Contains(p, "Factor = DEXA") {
		t.Error("with the smoother the factors are not used and not listed")
	}
	for _, want := range []string{"Uncertainty</summary>", `name="chart" value="1" checked`, `name="tiles" value="1" checked`, `class="band s0"`, `class="tile-sd"`, "The Kalman smoother is on (0 scans", "reads the fat-free share of the weight", "has the same ± in kilograms"} {
		if !strings.Contains(p, want) {
			t.Errorf("with the smoother the page lacks %q", want)
		}
	}

	r := post(t, c, ts.URL+"/u/1/estimates/uncertainty", url.Values{"tiles": {"1"}, "range": {"all"}})
	if loc := r.Header.Get("Location"); r.StatusCode != 303 || loc != "/u/1/estimates?range=all" {
		t.Fatalf("save: %d %q", r.StatusCode, loc)
	}
	p = page()
	if strings.Contains(p, `class="band`) || strings.Contains(p, `name="chart" value="1" checked`) || !strings.Contains(p, `class="tile-sd"`) || !strings.Contains(p, `name="tiles" value="1" checked`) {
		t.Error("the band is hidden and the tiles keep their ±")
	}
	post(t, c, ts.URL+"/u/1/estimates/uncertainty", url.Values{})
	if p = page(); strings.Contains(p, `class="band`) || strings.Contains(p, "tile-sd") || !strings.Contains(p, "Uncertainty</summary>") {
		t.Error("with both hidden the menu stays so that they can be shown again")
	}
	if _, export := body(t, c, ts.URL+"/u/1/export/profile"); !strings.Contains(export, `"uncertainty_chart": false`) && !strings.Contains(export, `"uncertainty_chart":false`) {
		t.Errorf("the profile export lacks the choice: %.300s", export)
	}
}
