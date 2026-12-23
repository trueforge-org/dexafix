package frontend

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
)

func formRequest(v url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func TestMeasuresAreReadInTheUnitsOfTheForm(t *testing.T) {
	fields := []field{{"weight_kg", "Weight", "kg"}, {"fat_mass_kg", "Fat mass", "kg"}, {"fat_ratio_pct", "Body fat", "%"}}
	read := func(v url.Values) ([]*float64, error) {
		got := make([]*float64, 3)
		return got, parseMeasures(formRequest(v), fields, []**float64{&got[0], &got[1], &got[2]})
	}
	is := func(p *float64, want float64) bool { return p != nil && *p > want-1e-6 && *p < want+1e-6 }

	got, err := read(url.Values{"weight_kg": {"81,5"}, "fat_ratio_pct": {"20"}})
	if err != nil || !is(got[0], 81.5) || got[1] != nil || !is(got[2], 20) {
		t.Fatalf("no units is kg: %v %v", got, err)
	}
	got, err = read(url.Values{"units": {"lb"}, "weight_kg": {"180"}, "fat_mass_kg": {"36"}, "fat_ratio_pct": {"20"}})
	if err != nil || !is(got[0], 81.6466266) || !is(got[1], 16.32932532) || !is(got[2], 20) {
		t.Fatalf("lb: %v %v %v %v", *got[0], *got[1], *got[2], err)
	}
	got, err = read(url.Values{"units": {"st"}, "weight_st": {"12"}, "weight_lb": {"12"}, "fat_mass_kg": {"36"}})
	if err != nil || !is(got[0], 81.6466266) || !is(got[1], 16.32932532) {
		t.Fatalf("st: %v %v", got, err)
	}
	if got, err = read(url.Values{"units": {"st"}, "weight_st": {"10"}}); err != nil || !is(got[0], units.JoinStone(10, 0)) {
		t.Fatalf("an empty pounds field counts as 0: %v %v", got, err)
	}
	if got, err = read(url.Values{"units": {"st"}, "weight_lb": {"150"}}); err != nil || !is(got[0], units.Pound.ToKg(150)) {
		t.Fatalf("an empty stone field counts as 0: %v %v", got, err)
	}
	if got, err = read(url.Values{"units": {"st"}, "fat_ratio_pct": {"20"}}); err != nil || got[0] != nil {
		t.Fatalf("no weight: %v %v", got, err)
	}
	for name, c := range map[string]struct {
		form url.Values
		want string
	}{
		"nothing":        {url.Values{}, errNoValues.Error()},
		"text":           {url.Values{"weight_kg": {"heavy"}}, "Weight is not a valid number."},
		"too big":        {url.Values{"weight_kg": {"20000"}}, "Weight is not a valid number."},
		"separators":     {url.Values{"weight_kg": {"1,234.5"}}, "Weight: type the number without thousands separators."},
		"stone text":     {url.Values{"units": {"st"}, "weight_st": {"x"}}, "Weight is not a valid number."},
		"pounds text":    {url.Values{"units": {"st"}, "weight_st": {"10"}, "weight_lb": {"x"}}, "Weight is not a valid number."},
		"half a stone":   {url.Values{"units": {"st"}, "weight_st": {"10.5"}}, errStone.Error()},
		"negative stone": {url.Values{"units": {"st"}, "weight_st": {"-1"}}, errStone.Error()},
		"negative pound": {url.Values{"units": {"st"}, "weight_lb": {"-1"}}, errStone.Error()},
	} {
		if _, err := read(c.form); err == nil || err.Error() != c.want {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func TestAHeightNobodyTouchedKeepsItsStoredValue(t *testing.T) {
	cm := 180.0866 // what 5 ft 10.9 in shows, to the last digit
	for _, u := range []models.User{{HeightCm: &cm}, {HeightCm: &cm, HeightUnit: "ft"}} {
		h := heightForm(u)
		v := url.Values{"height_units": {h.Unit}, "height_shown": {h.Shown}, "height_cm": {h.Cm}, "height_ft": {h.Ft}, "height_in": {h.In}}
		if got, err := typedHeight(formRequest(v), u); err != nil || got != "180.0866" {
			t.Errorf("%s: saving what is shown gave %q, %v", h.Unit, got, err)
		}
	}
	if h := heightForm(models.User{HeightUnit: "ft"}); h != (heightInputs{Unit: "ft"}) {
		t.Errorf("no height: %+v", h)
	}
	if h := heightForm(models.User{}); h != (heightInputs{Unit: "cm"}) {
		t.Errorf("no height: %+v", h)
	}

	u := models.User{HeightCm: &cm, HeightUnit: "ft"}
	ft := func(f, i string) (string, error) {
		return typedHeight(formRequest(url.Values{"height_units": {"ft"}, "height_shown": {"5|10.9"}, "height_ft": {f}, "height_in": {i}}), u)
	}
	for _, c := range []struct{ ft, in, want string }{
		{"6", "0", "182.88"}, {"6", "", "182.88"}, {"", "72", "182.88"}, {"5", "11,5", "181.61"}, {"", "", ""},
	} {
		if got, err := ft(c.ft, c.in); err != nil || got != c.want {
			t.Errorf("%q ft %q in: %q %v, want %q", c.ft, c.in, got, err, c.want)
		}
	}
	for _, c := range [][2]string{{"x", ""}, {"5", "x"}, {"5.5", "0"}, {"-5", ""}, {"5", "-1"}} {
		if _, err := ft(c[0], c[1]); err == nil {
			t.Errorf("%q ft %q in was accepted", c[0], c[1])
		}
	}
	// A form from before there were units, or in cm, is taken as typed; an emptied field clears.
	for _, c := range []struct{ raw, shown, want string }{{"172,5", "", "172,5"}, {"", "", ""}, {"", "180.1", ""}, {"tall", "", "tall"}} {
		v := url.Values{"height_cm": {c.raw}, "height_shown": {c.shown}}
		if got, err := typedHeight(formRequest(v), models.User{HeightCm: &cm}); err != nil || got != c.want {
			t.Errorf("%+v: %q %v", c, got, err)
		}
	}
	if _, err := typedHeight(formRequest(url.Values{"height_cm": {"1,800.5"}}), u); err == nil {
		t.Error("thousands separators were accepted")
	}
}

func TestRefusalsNameTheirLimitsInTheTypedUnits(t *testing.T) {
	height := &apiclient.Error{Message: "cm message", MessageID: apiclient.MessageHeightRange, Args: []string{"50", "280"}}
	mass := func(key, lo, hi string) *apiclient.Error {
		return &apiclient.Error{Message: "kg message", MessageID: apiclient.MessageValueRange, Args: []string{key, lo, hi}}
	}
	for _, c := range []struct {
		e    *apiclient.Error
		w    units.Weight
		h    units.Height
		want string
	}{
		{height, units.Kilogram, units.FootInch, "Height must be between 1 ft 7.7 in and 9 ft 2.2 in."},
		{height, units.Pound, units.Centimetre, "cm message"},
		{&apiclient.Error{Message: "m", MessageID: apiclient.MessageHeightRange, Args: []string{"a", "1"}}, units.Kilogram, units.FootInch, "m"},
		{mass("weight_kg", "0.1", "1000"), units.Pound, "", "Weight must be between 0.3 lb and 2204.6 lb."},
		{mass("weight_kg", "0.1", "1000"), units.Stone, "", "Weight must be between 0 st 0.3 lb and 157 st 6.6 lb."},
		{mass("bone_mass_kg", "0", "100"), units.Stone, "", "Bone mass must be between 0.0 lb and 220.4 lb."},
		{mass("weight_kg", "0.1", "1000"), units.Kilogram, "", "kg message"},
		{mass("visceral_fat_index", "0", "1000"), units.Pound, "", "kg message"},
		{mass("weight_kg", "0.1", "x"), units.Pound, "", "kg message"},
		{&apiclient.Error{Message: "other"}, units.Pound, "", "other"},
	} {
		if got := sayLimit(c.e, scaleFields, c.w, c.h); got != c.want {
			t.Errorf("sayLimit(%v, %q, %q) = %q, want %q", c.e.Args, c.w, c.h, got, c.want)
		}
	}
}

func TestSlotReferenceWeightsAreReadInTheUnitsOfTheForm(t *testing.T) {
	v := url.Values{"units": {"st"}, "slot_user": {"ana", "ben"}, "slot_weight_st": {"12", ""}, "slot_weight_lb": {"12", ""}}
	r := formRequest(v)
	_ = r.ParseForm()
	slots, msg := parseSlots(r)
	if msg != "" || len(slots) != 2 || slots[0].ReferenceKg != units.JoinStone(12, 12) || slots[1].ReferenceKg != 0 {
		t.Fatalf("%+v %q", slots, msg)
	}
	for _, c := range []struct {
		w             units.Weight
		value, pounds string
		kg            float64
		msg           string
	}{
		{units.Pound, "180", "", units.Pound.ToKg(180), ""},
		{units.Kilogram, "80,5", "", 80.5, ""},
		{units.Pound, "", "", 0, ""},
		{units.Kilogram, "1", "", 0, "A reference weight is between 2 kg and 500 kg."},
		{units.Pound, "4", "", 0, "A reference weight is between 4.5 lb and 1102.3 lb."},
		{units.Stone, "0", "1", 0, "A reference weight is between 0 st 4.5 lb and 78 st 10.3 lb."},
		{units.Stone, "1.5", "", 0, "A reference weight is between 0 st 4.5 lb and 78 st 10.3 lb."},
		{units.Pound, "x", "", 0, "A reference weight is between 4.5 lb and 1102.3 lb."},
	} {
		kg, msg := referenceKg(c.w, c.value, c.pounds)
		if kg != c.kg || msg != c.msg {
			t.Errorf("%q %q %q: %v %q", c.w, c.value, c.pounds, kg, msg)
		}
	}
}

func TestDetailValuesFollowTheUnits(t *testing.T) {
	values := map[string]float64{"weight_kg": 80, "fat_mass_kg": 16.5, "height_m": 1.8, "heart_pulse_bpm": 60}
	say := func(u models.User) []string {
		var out []string
		for _, v := range sortedValues(values, nil, u) {
			out = append(out, strings.TrimSpace(v.Value+" "+v.Unit))
		}
		return out
	}
	for _, c := range []struct {
		u    models.User
		want []string
	}{
		{models.User{}, []string{"16.5 kg", "60 bpm", "1.8 m", "80 kg"}},
		{models.User{WeightUnit: "lb", HeightUnit: "ft"}, []string{"36.38 lb", "60 bpm", "5 ft 10.9 in", "176.37 lb"}},
		{models.User{WeightUnit: "st"}, []string{"36.38 lb", "60 bpm", "1.8 m", "12 st 8.4 lb"}},
	} {
		if got := say(c.u); !slices.Equal(got, c.want) {
			t.Errorf("%q %q: %q, want %q", c.u.WeightUnit, c.u.HeightUnit, got, c.want)
		}
	}
	if weighInWeight(nil, models.User{WeightUnit: "st"}) != "" {
		t.Error("no weight is nothing")
	}
}

func TestEstimatesAreDrawnInTheChosenUnits(t *testing.T) {
	ds := sdDays(10, 0.5, nil)
	for i := range ds {
		scan, raw := 80.0, 79.0
		ds[i].Values["weight_kg"] = estimate.Value{V: 80 + float64(i)/10, Origin: estimate.OriginMeasured, SD: fp(0.5), Raw: &raw}
		ds[i].Values["fat_mass_kg"] = estimate.Value{V: 16, Origin: estimate.OriginDexa, Scan: &scan}
	}
	res := estimate.Result{Days: ds}
	show := uncertaintyView{Chart: true, Tiles: true, Weight: units.Stone}
	ov := buildOverviewWith(res, 1, []string{"weight_kg", "fat_mass_kg"}, "all", show)
	if ds[0].Values["weight_kg"].V > 81 {
		t.Fatal("the stored estimates were changed")
	}
	tile := ov.Tiles[0]
	if tile.Value != "12 st 8.4 lb" || tile.Unit != "" || tile.PlusMinus != "1.10 lb" || tile.Delta != "" {
		t.Errorf("tile: %+v", tile)
	}
	if ov.Chart.Axes[0].Caption != "lb" || len(ov.Chart.Axes) != 1 {
		t.Errorf("the chart draws one axis in pounds: %+v", ov.Chart.Axes)
	}
	if !strings.Contains(ov.Chart.Summary, "12 st 8.4 lb") || !strings.Contains(ov.Chart.Summary, " lb on ") {
		t.Errorf("summary: %q", ov.Chart.Summary)
	}
	var values []string
	for _, h := range ov.Chart.Hits {
		for _, l := range h.Lines {
			values = append(values, l.Value+" | "+l.Rest)
		}
	}
	all := strings.Join(values, "\n")
	for _, want := range []string{"12 st 8.4 lb ± 1.10 lb | Weight", "12 st 10.4 lb", "35.27 lb | Fat mass · DEXA, scan 176.37"} {
		if !strings.Contains(all, want) {
			t.Errorf("the tooltips lack %q in:\n%s", want, all)
		}
	}
	for _, g := range ov.Graphs {
		if (g.Key == "weight_kg" && g.Unit != "st") || (g.Key == "fat_mass_kg" && g.Unit != "lb") {
			t.Errorf("graph picker: %+v", g)
		}
	}

	show.Weight = units.Pound
	ov = buildOverviewWith(res, 1, []string{"weight_kg"}, "all", show)
	if tile = ov.Tiles[0]; tile.Value != "176.4" || tile.Unit != "lb" {
		t.Errorf("tile in pounds: %+v", tile)
	}
	if got := ov.Chart.Hits[0].Lines[0].Value; got != "178.4 ± 1.10 lb" {
		t.Errorf("tooltip in pounds: %q", got)
	}
}

func TestTheSmootherCardInPoundsAndStones(t *testing.T) {
	fit := &estimate.SmootherFit{Scans: 1, Iterations: 1, Groups: []estimate.SmootherGroup{{Method: "scale", Bias: 0.025, BiasSD: 0.004, Noise: 0.005}}}
	w := 80.0
	for unit, want := range map[units.Weight]string{
		units.Pound: "fat-free mass 4.4 ± 0.7 lb higher at 176.4 lb, so fat mass 4.4 lb",
		units.Stone: "fat-free mass 4.4 ± 0.7 lb higher at 12 st 8.4 lb, so fat mass 4.4 lb",
	} {
		if got := smootherLines(fit, &w, unit)[1]; !strings.Contains(got, want) || !strings.Contains(got, "(0.9 lb)") {
			t.Errorf("%q: %s", unit, got)
		}
	}
}

// The pages whose tables need a YOW rig to fill: the headers and the slot inputs follow the units.
func TestTheScalePagesNameTheUnitTheyShow(t *testing.T) {
	f, err := NewFrontend(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	for _, unit := range []string{"", "lb", "st"} {
		u := &models.User{ID: 1, WeightUnit: unit}
		want := string(weightUnit(*u))
		render := func(page string, data pageData) string {
			data.User = u
			w := httptest.NewRecorder()
			f.render(w, page, http.StatusOK, data)
			return w.Body.String()
		}
		row := weighInRow{Weight: "x"}
		pages := map[string]pageData{
			"devices.html":       {MyScales: &devicesView{Unassigned: []weighInRow{row}, Received: []receivedRow{{}}}},
			"devices_owner.html": {OwnerScale: &ownerScaleView{Readings: []ownerReadingRow{{}}, Unassigned: []weighInRow{row}}},
			"household.html":     {Household: &householdView{Owner: true, Waiting: []householdWeighInRow{{}}}},
		}
		for page, data := range pages {
			if html := render(page, data); !strings.Contains(html, "Weight <small>"+want+"</small>") {
				t.Errorf("%s in %q: no weight header", page, unit)
			}
		}
		html := render("yow_scales.html", pageData{YOWScales: &yowScalesView{Available: true, Scales: []apiclient.YOWScale{{HouseholdID: 1, Slots: []apiclient.YOWSlot{{}}}}}})
		if !strings.Contains(html, `name="units" value="`+want+`"`) {
			t.Errorf("%q: the slot form does not say its units", unit)
		}
		if stone := strings.Contains(html, `name="slot_weight_st"`); stone != (unit == "st") || strings.Contains(html, `name="slot_weight"`) == stone {
			t.Errorf("%q: the slot inputs", unit)
		}
	}
}

// measure.js adds up the two inputs of a weight in stone. The harness runs it against a fake form
// (testdata/measure_harness.js) where Node is installed.
func TestMeasureScriptKnowsStones(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	out, err := exec.Command(node, "testdata/measure_harness.js", "static/measure.js").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "all checks passed") {
		t.Fatalf("%v\n%s", err, out)
	}
}
