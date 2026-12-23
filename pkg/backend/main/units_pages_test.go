package mainbackend

import (
	"context"
	"math"
	"net/url"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
)

// The units a person chooses reach every page they read and type in, and nothing that is stored.
func TestChosenUnitsAreReadAndTypedAndStoredInMetric(t *testing.T) {
	ts, c, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, c, "alice")
	ctx := context.Background()
	me := func() (height float64, weight, heightUnit string) {
		t.Helper()
		us, err := st.ListUsers(ctx)
		if err != nil || len(us) != 1 {
			t.Fatal(us, err)
		}
		if us[0].HeightCm != nil {
			height = *us[0].HeightCm
		}
		return height, us[0].WeightUnit, us[0].HeightUnit
	}
	get := func(path string) string {
		t.Helper()
		status, p := body(t, c, ts.URL+path)
		if status != 200 {
			t.Fatalf("%s: %d", path, status)
		}
		return p
	}
	has := func(p string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(p, w) {
				t.Errorf("the page lacks %q", w)
			}
		}
	}
	profile := func(extra url.Values) (int, string) {
		t.Helper()
		v := url.Values{"username": {"alice"}, "email": {"alice@example.com"}}
		for k, x := range extra {
			v[k] = x
		}
		resp, err := c.PostForm(ts.URL+"/u/1/profile", v)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, bodyOf(t, resp)
	}

	// The defaults are what there was: kg and cm.
	has(get("/u/1/settings"), `name="height_cm"`, `<option value="kg" selected>`, `<option value="cm" selected>`)
	has(get("/u/1/add/reading"), `name="units" value="kg"`, "Weight (kg)")

	// The preset sets both, a selection sets each, and an unknown unit is refused.
	if r := post(t, c, ts.URL+"/u/1/units", url.Values{"preset": {"us"}, "weight_unit": {"kg"}}); r.StatusCode != 303 {
		t.Fatal(r.StatusCode)
	}
	if _, w, h := me(); w != "lb" || h != "ft" {
		t.Fatalf("US preset: %q %q", w, h)
	}
	post(t, c, ts.URL+"/u/1/units", url.Values{"preset": {"metric"}})
	if _, w, h := me(); w != "kg" || h != "cm" {
		t.Fatalf("metric preset: %q %q", w, h)
	}
	if r := post(t, c, ts.URL+"/u/1/units", url.Values{"weight_unit": {"oz"}}); r.StatusCode != 422 {
		t.Fatal("an unknown unit:", r.StatusCode)
	}
	post(t, c, ts.URL+"/u/1/units", url.Values{"weight_unit": {"st"}, "height_unit": {"ft"}})
	has(get("/u/1/settings"), `<option value="st" selected>`, `name="height_ft"`)
	has(get("/u/1/export/profile"), `"weight_unit": "st"`, `"height_unit": "ft"`)

	// Height: typed in feet and inches, stored in cm, and saving what is shown does not move it.
	ft := func(shown, f, i string) (int, string) {
		return profile(url.Values{"height_units": {"ft"}, "height_shown": {shown}, "height_ft": {f}, "height_in": {i}})
	}
	ft("", "5", "11")
	stored, _, _ := me()
	if math.Abs(stored-180.34) > 1e-9 {
		t.Fatalf("5 ft 11 in = %v", stored)
	}
	has(get("/u/1/settings"), `name="height_shown" value="5|11"`)
	ft("5|11", "5", "11")
	post(t, c, ts.URL+"/u/1/units", url.Values{"weight_unit": {"st"}, "height_unit": {"cm"}})
	has(get("/u/1/settings"), `name="height_cm" inputmode="decimal" value="180.3"`)
	profile(url.Values{"height_units": {"cm"}, "height_shown": {"180.3"}, "height_cm": {"180.3"}})
	if again, _, _ := me(); again != stored {
		t.Fatalf("an untouched height moved from %v to %v", stored, again)
	}
	post(t, c, ts.URL+"/u/1/units", url.Values{"weight_unit": {"st"}, "height_unit": {"ft"}})
	for want, in := range map[string][2]string{
		"Height must be between 1 ft 7.7 in and 9 ft 2.2 in.": {"12", "0"},
		"Height: type whole feet":                             {"5.5", "0"},
	} {
		if status, p := ft("5|11", in[0], in[1]); status != 422 || !strings.Contains(p, want) {
			t.Errorf("%v: %d, want %q", in, status, want)
		}
	}
	if now, _, _ := me(); now != stored {
		t.Fatalf("a refused height moved to %v", now)
	}

	// Readings: typed in stones and pounds, stored in kg.
	add := func(v url.Values) (int, string) {
		t.Helper()
		v.Set("measured_at", "2026-03-01T07:30")
		resp, err := c.PostForm(ts.URL+"/u/1/scale", v)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, bodyOf(t, resp)
	}
	has(get("/u/1/add/reading"), `name="units" value="st"`, `name="weight_st"`, `name="weight_lb"`, "Fat mass (lb)")
	if status, _ := add(url.Values{"units": {"st"}, "weight_st": {"12"}, "weight_lb": {"12"}, "fat_mass_kg": {"36"}}); status != 303 {
		t.Fatal(status)
	}
	has(get("/u/1/scale"), "12 st 12.0 lb", "36.00", "<small>lb</small>", "<small>st</small>")
	has(get("/u/1/export/data"), `"weight_kg": 81.6466266`, `"fat_mass_kg": 16.32932532`)
	for want, v := range map[string]url.Values{
		"Weight must be between 0 st 0.3 lb and 157 st 6.6 lb.": {"units": {"st"}, "weight_st": {"200"}},
		"Fat mass must be between 0.0 lb and 2204.6 lb.":        {"units": {"st"}, "fat_mass_kg": {"5000"}},
		"Body fat: type the number without thousands":           {"units": {"st"}, "fat_ratio_pct": {"1.000,5"}},
		"fat_ratio_pct must be between 0 and 100":               {"units": {"st"}, "fat_ratio_pct": {"101"}},
	} {
		if status, p := add(v); status != 422 || !strings.Contains(p, want) {
			t.Errorf("%v: %d, want %q", v, status, want)
		}
	}

	// A DEXA report in other units than the person reads in.
	has(get("/u/1/add/dexa"), `name="units" value="st"`, `href="?units=kg"`)
	has(get("/u/1/add/dexa?units=lb"), `name="units" value="lb"`, "Weight (lb)", "<strong>lb</strong>")
	resp, err := c.PostForm(ts.URL+"/u/1/dexa", url.Values{"measured_at": {"2026-03-01"}, "units": {"kg"}, "weight_kg": {"2000"}})
	if err != nil {
		t.Fatal(err)
	}
	if p := bodyOf(t, resp); resp.StatusCode != 422 || !strings.Contains(p, `name="units" value="kg"`) || !strings.Contains(p, "weight_kg must be between 0.1 and 1000") {
		t.Errorf("a refused report keeps its units: %d", resp.StatusCode)
	}
	if r := post(t, c, ts.URL+"/u/1/dexa", url.Values{"measured_at": {"2026-03-01"}, "units": {"lb"}, "weight_kg": {"182"}, "fat_free_mass_kg": {"150"}, "lean_mass_kg": {"143"}}); r.StatusCode != 303 {
		t.Fatal(r.StatusCode)
	}
	has(get("/u/1/dexa"), "13 st 0.0 lb", "150.00")

	// The estimates, with the smoother's card.
	for _, day := range []string{"2026-03-02", "2026-03-03"} {
		post(t, c, ts.URL+"/u/1/scale", url.Values{"measured_at": {day + "T07:30"}, "units": {"st"}, "weight_st": {"12"}, "weight_lb": {"13"}, "fat_ratio_pct": {"20"}})
	}
	p := get("/u/1/estimates?range=all")
	has(p, "12 st 13.0 lb", "<small>lb</small>", "has the same ± in pounds", "so fat mass")
	if strings.Contains(p, " kg ") || strings.Contains(p, "<small>kg</small>") {
		t.Error("the estimates page still writes kg")
	}
	post(t, c, ts.URL+"/u/1/units", url.Values{"weight_unit": {"lb"}})
	has(get("/u/1/estimates?range=all"), ">181.0<", "<small>lb</small>")
}
