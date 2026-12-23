package mainbackend

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
)

// seedWithingsSwitch gives a user 10 months of Withings weigh-ins in which Withings changes its bone
// formula after the fifth month, and a last month of two sparse readings (no fat, bone or muscle).
func seedWithingsSwitch(t *testing.T, st *sqlstore.Store, user int64) {
	t.Helper()
	var ms []models.Measurement
	for m := 0; m < 10; m++ {
		bone := 0.050
		if m >= 5 {
			bone = 0.054
		}
		for d := 0; d < 14; d++ {
			w := 75 + float64((d*7+m)%11)*0.5 - 2.5
			tbw := 0.62*w + float64((d*5+m)%7)*0.25 - 0.75
			ffm := 3 + 1.0*tbw + 0.1*w
			ms = append(ms, mAt(fmt.Sprintf("s%d-%d-%d", user, m, d), time.Date(2025, time.Month(1+m), 1+d*2, 7, 0, 0, 0, time.UTC), models.KindScale, map[string]float64{
				"weight_kg": w, "hydration_kg": tbw, "extracellular_water_kg": 0.38 * tbw, "fat_free_mass_kg": ffm,
				"fat_mass_kg": w - ffm, "bone_mass_kg": bone * ffm, "muscle_mass_kg": (1 - bone) * ffm,
			}))
		}
	}
	for d := 0; d < 2; d++ {
		ms = append(ms, mAt(fmt.Sprintf("sparse%d-%d", user, d), time.Date(2025, 12, 1+d, 7, 0, 0, 0, time.UTC), models.KindScale,
			map[string]float64{"weight_kg": 75, "hydration_kg": 46, "fat_free_mass_kg": 57}))
	}
	seedMeasurements(t, st, user, ms...)
}

// The Withings model page, through the pages as a browser uses them.
func TestTheWithingsModelPageInTheBrowser(t *testing.T) {
	ctx := context.Background()
	ts, c, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, c, "alice") // the first account is the administrator
	bob := noRedirectClient()
	signup(t, ts, bob, "bob")
	carol := noRedirectClient()
	signup(t, ts, carol, "carol")

	// Only an administrator finds it.
	if code, _ := body(t, bob, ts.URL+"/admin/withings-model"); code != http.StatusNotFound {
		t.Fatalf("the page as a user: %d", code)
	}
	if r := post(t, bob, ts.URL+"/admin/withings-model/refit", url.Values{}); r.StatusCode != http.StatusNotFound {
		t.Fatalf("fitting as a user: %d", r.StatusCode)
	}

	code, page := body(t, c, ts.URL+"/admin/withings-model")
	if code != http.StatusOK || !strings.Contains(page, "How Withings calculates its numbers") || !strings.Contains(page, "Not fitted yet") || !strings.Contains(page, `action="/admin/withings-model/refit"`) {
		t.Fatalf("before the first fit: %d", code)
	}
	// The side list of Admin has an entry of its own, and it is the current one, not the overview.
	if !strings.Contains(page, `<a href="/admin/withings-model" class="active" aria-current="page">Withings model</a>`) || !strings.Contains(page, `<a href="/admin">Overview</a>`) {
		t.Error("the side list does not mark the Withings model entry")
	}
	if _, settings := body(t, bob, ts.URL+"/u/2/settings"); strings.Contains(settings, "/admin/withings-model") {
		t.Error("a user's menu has the administrator's Withings model entry")
	}
	if _, admin := body(t, c, ts.URL+"/admin"); !strings.Contains(admin, `<a href="/admin/withings-model">Withings model</a>`) {
		t.Error("the side list of Admin lacks the Withings model entry")
	}
	if _, settings := body(t, c, ts.URL+"/u/1/settings"); strings.Contains(settings, "/admin/withings-model") {
		t.Error("the user menu still has a Withings model entry")
	}
	if strings.Contains(page, "DEXA scans play no part") == false {
		t.Error("the page does not say that DEXA has nothing to do with it")
	}

	flash := func(r *http.Response) string {
		t.Helper()
		if r.StatusCode != http.StatusSeeOther {
			t.Fatalf("status %d", r.StatusCode)
		}
		loc, err := url.Parse(r.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		return loc.Path + "?" + loc.Query().Get("msg")
	}
	if got := flash(post(t, c, ts.URL+"/admin/withings-model/refit", url.Values{})); got != "/admin/withings-model?The Withings model was fitted again." {
		t.Fatalf("refit: %q", got)
	}
	if _, page = body(t, c, ts.URL+"/admin/withings-model"); !strings.Contains(page, "No user has the Withings details on") {
		t.Fatal("nobody has switched the details on, and the page does not say so")
	}

	// bob (id 2) has a formula change in his history, carol (id 3) too few readings to fit.
	seedWithingsSwitch(t, st, 2)
	seedMeasurements(t, st, 3, mAt("c1", time.Date(2025, 3, 1, 7, 0, 0, 0, time.UTC), models.KindScale, map[string]float64{"weight_kg": 60, "hydration_kg": 35, "fat_free_mass_kg": 45}))
	for _, id := range []int64{2, 3} {
		if err := st.SetUserWithingsVerboseAllowed(ctx, id, true); err != nil {
			t.Fatal(err)
		}
		if err := st.SetUserWithingsVerbose(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	post(t, c, ts.URL+"/admin/withings-model/refit", url.Values{})

	_, page = body(t, c, ts.URL+"/admin/withings-model")
	for _, want := range []string{
		`class="active" aria-current="page">bob</a>`, `?user=carol`, // the first user is shown, carol is a tab
		"FFM = ", "residual SD", "bone line (kg)", "Formulas for each scale and algorithm version", "2025-01", "2025-06", "Eras", "2025-01 to 2025-05", "2025-06 to 2025-12",
		`class="moved"`, "a change of formula", "inputs unchanged",
		"–", // a month that lacks values
	} {
		if !strings.Contains(page, want) {
			t.Errorf("bob's page lacks %q", want)
		}
	}
	_, page = body(t, c, ts.URL+"/admin/withings-model?user=carol")
	if !strings.Contains(page, `class="active" aria-current="page">carol</a>`) || !strings.Contains(page, "Too few readings to fit.") || strings.Contains(page, "2025-06 to") {
		t.Errorf("carol's page: %s", page)
	}
	// A name that is nobody's shows the first user.
	if _, page = body(t, c, ts.URL+"/admin/withings-model?user=nobody"); !strings.Contains(page, `class="active" aria-current="page">bob</a>`) {
		t.Error("an unknown user is not the first one")
	}
}
