package frontend

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

const adminScaleOptionsJSON = `[{
 "id":1,"mac":"020000000001","model":"WBS05","model_label":"Body+ (WBS05)","label":"Bathroom",
 "firmware":1,"transport":"ble","time_zone":"UTC","household_id":7,"household":"Home","enabled":true,
 "can_choose_screens":true,"composition_needs_screen":true,"can_body_type":true,
 "screen_catalogue":[{"id":1,"name":"Body fat"},{"id":14,"name":"Body water"},{"id":8,"name":"Steps"}],
 "new_screen_choice":{"fixed":{"id":2,"name":"Weight + BMI"},"shown":[{"id":1,"name":"Body fat"}],"hidden":[{"id":14,"name":"Body water"}],"use_defaults":true},
 "setup":{"values":{"imt":1,"f":123,"g":98000},"source":"Set here","editable":true,"override":true},
 "slots":[{"yow_user_id":1,"user_id":1,"username":"root","short_name":"RT",
   "screen_choice":{"fixed":{"id":2,"name":"Weight + BMI"},"shown":[{"id":14,"name":"Body water"},{"id":15,"name":"Bone mass"}],"hidden":[{"id":8,"name":"Steps"}],"use_defaults":false,"stored":"2,14,15"},
   "body_type":"athlete"}]
}]`

const adminScaleNoOptionsJSON = `[{
 "id":2,"mac":"020000000002","model":"WS-50","model_label":"WS-50","label":"Gym",
 "time_zone":"UTC","household_id":7,"household":"Home",
 "slots":[{"yow_user_id":1,"user_id":1,"username":"root","short_name":"RT"}]
}]`

const adminWBS08OptionsJSON = `[{
 "id":3,"mac":"020000000003","model":"WBS08","model_label":"Body Scan (WBS08)","label":"Hall",
 "time_zone":"UTC","household_id":7,"household":"Home",
 "can_choose_screens":true,"can_body_type":true,"can_pacemaker":true,
 "screen_catalogue":[{"id":1,"name":"Body fat"},{"id":20,"name":"ECG"},{"id":22,"name":"Visceral fat"},{"id":19,"name":"Nerve health (19)"},{"id":23,"name":"Nerve health (23)"}],
 "new_screen_choice":{"fixed":{"id":2,"name":"Weight + BMI"},"shown":[{"id":1,"name":"Body fat"}],"hidden":[{"id":20,"name":"ECG"},{"id":22,"name":"Visceral fat"},{"id":19,"name":"Nerve health (19)"},{"id":23,"name":"Nerve health (23)"}],"use_defaults":true},
 "slots":[{"yow_user_id":1,"user_id":1,"username":"root","short_name":"RT",
   "screen_choice":{"fixed":{"id":2,"name":"Weight + BMI"},"shown":[{"id":1,"name":"Body fat"},{"id":20,"name":"ECG"}],"hidden":[{"id":22,"name":"Visceral fat"}],"use_defaults":false,"stored":"2,1,20"},
   "body_type":"athlete","pacemaker":true,
   "features":[{"id":4,"name":"ECG"},{"id":30,"name":"Nerve response (EDA)"},{"id":67,"name":"Athlete"},{"id":50,"name":"Pacemaker"}]}]
}]`

const adminLockedScaleOptionsJSON = `[{
 "id":4,"mac":"020000000004","model":"WBS13","model_label":"Body Smart (WBS13)","label":"Locked",
 "time_zone":"UTC","household_id":7,"household":"Home",
 "can_choose_screens":true,"composition_needs_screen":true,
 "slots":[{"yow_user_id":1,"user_id":1,"username":"root","short_name":"RT",
   "screen_choice":{"fixed":{"id":2,"name":"Weight + BMI"},"shown":[],"hidden":[{"id":1,"name":"Body fat"}],"locked":true,"stored":"2,1"}}]
}]`

const adminReadOnlySetupJSON = `[{
 "id":5,"mac":"020000000005","model":"WBS05","model_label":"Body+ (WBS05)","label":"Nook",
 "time_zone":"UTC","household_id":7,"household":"Home",
 "setup":{"values":{"imt":0,"f":0,"g":97600},"source":"Model default","editable":false}
}]`

const ownerScaleOptionsJSON = `{
 "device_id":1,"household_id":7,"label":"Bathroom",
 "can_choose_screens":true,"composition_needs_screen":true,"can_body_type":true,"can_pacemaker":true,
 "new_screen_choice":{"fixed":{"id":2,"name":"Weight + BMI"},"shown":[{"id":1,"name":"Body fat"}],"hidden":[{"id":14,"name":"Body water"}],"use_defaults":true},
 "setup":{"values":{"imt":0,"f":456,"g":97800},"source":"Captured from Withings","editable":true,"override":true},
 "members":[
   {"user_id":1,"name":"root","short_name":"RT","owner":true,
    "screen_choice":{"fixed":{"id":2,"name":"Weight + BMI"},"shown":[{"id":14,"name":"Body water"}],"hidden":[{"id":1,"name":"Body fat"}],"use_defaults":false,"stored":"2,14"},
    "body_type":"athlete","pacemaker":true,"features":[{"id":4,"name":"ECG"},{"id":67,"name":"Athlete"}]},
   {"user_id":2,"name":"Sam","owner":false,
    "screen_choice":{"fixed":{"id":2,"name":"Weight + BMI"},"shown":[],"hidden":[{"id":1,"name":"Body fat"}],"locked":true,"stored":"2,1"}}
 ],
 "readings":[],"unassigned":[]
}`

const ownerScaleNoOptionsJSON = `{"device_id":2,"household_id":8,"label":"Gym",
 "members":[{"user_id":1,"name":"root","owner":true,"screens":"2,1"}],
 "readings":[],"unassigned":[]}`

const memberScaleOptionsJSON = `{"devices":[{
 "device_id":1,"household_id":7,"label":"Bathroom","short_name":"RT","owner":true,
 "screens":"2,14,20",
 "screen_names":[{"id":2,"name":"Weight + BMI"},{"id":14,"name":"Body water"},{"id":20,"name":"ECG"}],
 "body_type":"athlete","pacemaker":true,
 "features":[{"id":4,"name":"ECG"},{"id":30,"name":"Nerve response (EDA)"}]
}]}`

const memberScaleOffJSON = `{"devices":[{
 "device_id":2,"label":"Gym","short_name":"GY","pacemaker":false,"features":[]
}]}`

func setupFormRequest(t *testing.T, form url.Values) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/setup", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := req.ParseForm(); err != nil {
		t.Fatal(err)
	}
	return req
}

func TestParseScaleSetupReadsValuesResetAndRefusesBadNumbers(t *testing.T) {
	t.Run("values", func(t *testing.T) {
		f, ok := parseScaleSetup(setupFormRequest(t, v("imt", "1", "f", " 123 ", "g", "98000")))
		if !ok || f.Reset || f.Values == nil || *f.Values.IMT != 1 || *f.Values.F != 123 || *f.Values.G != 98000 {
			t.Fatalf("%+v, ok=%v", f, ok)
		}
	})
	t.Run("reset ignores the values", func(t *testing.T) {
		f, ok := parseScaleSetup(setupFormRequest(t, v("reset", "1", "imt", "not a number")))
		if !ok || !f.Reset || f.Values != nil {
			t.Fatalf("%+v, ok=%v", f, ok)
		}
	})
	for _, c := range []struct {
		name string
		form url.Values
	}{
		{"missing imt", v("f", "1", "g", "98000")},
		{"missing f", v("imt", "1", "g", "98000")},
		{"missing g", v("imt", "1", "f", "1")},
		{"bad imt", v("imt", "x", "f", "1", "g", "98000")},
		{"bad f", v("imt", "1", "f", "x", "g", "98000")},
		{"bad g", v("imt", "1", "f", "1", "g", "x")},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, ok := parseScaleSetup(setupFormRequest(t, c.form)); ok {
				t.Fatal("a form with a bad setting was accepted")
			}
		})
	}
}

func TestAdminScalePageShowsNamedScreensWarningsAndSetupOnlyWhereSupported(t *testing.T) {
	fs := newScalesStack(t)
	fs.fail(answering(http.StatusOK, adminScaleOptionsJSON), "GET", "/admin/yow/scales")
	res := fs.get("/admin/scales/1")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body,
		`<th scope="col">Screens</th>`,
		`data-screen-picker`,
		`data-screen-fixed="2"> Weight &#43; BMI (always first)`,
		`name="slot_screens"`, `value="2,14,15"`,
		"Body water", "Bone mass", "Steps", "Available screens",
		"Screen choices can affect which measurements the scale attempts. Saving a choice does not mean the scale has applied it yet.",
		"Keep at least one body composition screen selected to keep taking body composition measurements.",
		`id="scale-settings"`, `<h3>Scale settings</h3>`, "Source: Set here.",
		`action="/admin/scales/1/setup"`,
		`name="imt"`, `<option value="1" selected>On</option>`,
		`name="f"`, `value="123"`, `name="g"`, `value="98000"`,
		`name="reset" value="1"`, "Save settings",
		`name="slot_body_type"`, `<option value="athlete" selected>`,
	)
	src := regexp.MustCompile(`src="(/static/slot-options\.js\?v=[0-9a-f]+)"`).FindStringSubmatch(res.body)
	if src == nil {
		t.Fatal("the page does not load the slot options script")
	}
	if js := fs.get(src[1]); js.code != http.StatusOK || !strings.Contains(js.body, "data-screen-picker") {
		t.Errorf("slot options script: %d %s", js.code, js.body)
	}
}

func TestAdminScalePageHidesScreenControlsForAModelWithoutAChoice(t *testing.T) {
	fs := newScalesStack(t)
	fs.fail(answering(http.StatusOK, adminScaleNoOptionsJSON), "GET", "/admin/yow/scales")
	res := fs.get("/admin/scales/2")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body, "Gym", "People on this scale")
	for _, absent := range []string{
		"slot-options.js", `<th scope="col">Screens</th>`, "slot_screens", "data-screen-picker",
		"Screen choices can affect", "Keep at least one body composition screen",
		`id="scale-settings"`, "slot_body_type", "slot_pacemaker",
	} {
		if strings.Contains(res.body, absent) {
			t.Errorf("a scale without the option shows %q", absent)
		}
	}
}

func TestAdminWBS08PageShowsBodyTypePacemakerAndFeaturesWithoutSetupSettings(t *testing.T) {
	fs := newScalesStack(t)
	fs.fail(answering(http.StatusOK, adminWBS08OptionsJSON), "GET", "/admin/yow/scales")
	res := fs.get("/admin/scales/3")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body,
		`<th scope="col">Screens</th>`, "Visceral fat", "Nerve health (19)", "Nerve health (23)",
		`<th scope="col">Body type</th>`, `name="slot_body_type"`, `<option value="athlete" selected>`,
		`<th scope="col">Pacemaker setting</th>`, `name="slot_pacemaker"`, `<option value="1" selected>On</option>`,
		"Features sent (unverified on hardware): ECG, Nerve response (EDA), Athlete, Pacemaker.",
		"The effect of the pacemaker setting on the scale is unverified. It does not establish medical safety.",
	)
	for _, absent := range []string{
		`id="scale-settings"`, `name="imt"`, "Keep at least one body composition screen",
	} {
		if strings.Contains(res.body, absent) {
			t.Errorf("the WBS08 page shows %q", absent)
		}
	}
}

func TestAdminScreenPickerExplainsALockedChoice(t *testing.T) {
	fs := newScalesStack(t)
	fs.fail(answering(http.StatusOK, adminLockedScaleOptionsJSON), "GET", "/admin/yow/scales")
	res := fs.get("/admin/scales/4")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body,
		"Screens are locked to Weight &#43; BMI until this person qualifies for body composition. Their saved choice is kept.",
		`<input type="hidden" name="slot_screens" value="2,1">`,
	)
	if strings.Contains(res.body, "data-screen-picker") {
		t.Error("a locked choice still shows the editable picker")
	}
}

func TestAdminSetupCardIsReadOnlyWithoutEditableSettings(t *testing.T) {
	fs := newScalesStack(t)
	fs.fail(answering(http.StatusOK, adminReadOnlySetupJSON), "GET", "/admin/yow/scales")
	res := fs.get("/admin/scales/5")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body, `id="scale-settings"`, "Source: Model default.")
	if strings.Contains(res.body, `action="/admin/scales/5/setup"`) || strings.Contains(res.body, "Save settings") {
		t.Error("read-only setup settings show a form")
	}
}

func TestOwnerScalePageShowsNamedScreensWarningsSetupAndFeatures(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(http.StatusOK, ownerScaleOptionsJSON), "GET", "/users/1/devices/scales/1")
	res := fs.get("/u/1/scales/1")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body,
		"slot-options.js",
		`action="/u/1/scales/1/slots"`, `<th scope="col">Screens</th>`,
		`data-screen-picker`, `name="screens"`, `form="slot-1"`, `value="2,14"`,
		"Weight &#43; BMI (always first)", "Body water", "Body fat", "Available screens",
		"Screen choices can affect which measurements the scale attempts. Saving a choice does not mean the scale has applied it yet.",
		"Keep at least one body composition screen selected to keep taking body composition measurements.",
		"Screens are locked to Weight &#43; BMI until this person qualifies for body composition. Their saved choice is kept.",
		`aria-label="Body type of root"`, `<option value="athlete" selected>`,
		`aria-label="Pacemaker setting of root" checked`,
		"Features sent (unverified on hardware): ECG, Athlete.",
		`id="scale-settings"`, `action="/u/1/scales/1/setup"`,
		`name="household" value="7"`,
		"Source: Captured from Withings.",
		`name="imt"`, `<option value="0" selected>Off</option>`,
		`name="f"`, `value="456"`, `name="g"`, `value="97800"`,
		`name="reset" value="1"`, "Save settings",
	)
}

func TestOwnerScalePageHidesScreenControlsForAModelWithoutAChoice(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(http.StatusOK, ownerScaleNoOptionsJSON), "GET", "/users/1/devices/scales/2")
	res := fs.get("/u/1/scales/2")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body, "Gym", "Save slot")
	for _, absent := range []string{
		"slot-options.js", `<th scope="col">Screens</th>`, `name="screens"`, "data-screen-picker",
		"Screen choices can affect", "Keep at least one body composition screen",
		`id="scale-settings"`, "body_type", "pacemaker",
	} {
		if strings.Contains(res.body, absent) {
			t.Errorf("a scale without the option shows %q", absent)
		}
	}
}

func TestMyDevicesShowsTheMembersOwnScreensAndFeaturesReadOnly(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(http.StatusOK, memberScaleOptionsJSON), "GET", "/users/1/devices")
	res := fs.get("/u/1/scales")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body,
		`<ol><li>Weight &#43; BMI</li><li>Body water</li><li>ECG</li></ol>`,
		"body type: athlete",
		"Pacemaker setting: On",
		"Features sent (unverified on hardware): ECG, Nerve response (EDA).",
	)
	for _, editing := range []string{"slot-options.js", `name="screens"`, `action="/u/1/scales/1/slots"`} {
		if strings.Contains(res.body, editing) {
			t.Errorf("the member summary shows editing control %q", editing)
		}
	}

	fs.heal()
	fs.fail(answering(http.StatusOK, memberScaleOffJSON), "GET", "/users/1/devices")
	res = fs.get("/u/1/scales")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body, "Pacemaker setting: Off", "Features sent (unverified on hardware): none.")
	if strings.Contains(res.body, "<ol>") {
		t.Error("a member without screen names shows an ordered screen list")
	}
}

func TestAdminSetupSavesResetsAndReportsErrors(t *testing.T) {
	fs := newScalesStack(t)
	const backend = "/admin/yow/scales/1/setup"
	for _, c := range []struct {
		name, body string
		form       url.Values
	}{
		{"save", `{"values":{"imt":1,"f":123,"g":98000}}`, v("imt", "1", "f", "123", "g", "98000")},
		{"reset", `{"reset":true}`, v("reset", "1")},
	} {
		t.Run(c.name, func(t *testing.T) {
			fs.heal()
			var sent []string
			fs.fail(recording(&sent, http.StatusOK, `{"message":"Done it."}`), "POST", backend)
			res := fs.post("/admin/scales/1/setup", c.form)
			if res.code != http.StatusSeeOther || !strings.HasPrefix(res.header.Get("Location"), "/admin/scales/1?") {
				t.Fatalf("%d %q %s", res.code, res.header.Get("Location"), res.body)
			}
			loc, _ := url.Parse(res.header.Get("Location"))
			if loc.Query().Get("msg") != "Done it." {
				t.Errorf("message: %q", loc.Query().Get("msg"))
			}
			want := "/internal/v1" + backend + " " + c.body
			if len(sent) != 1 || sent[0] != want {
				t.Fatalf("sent %q, want %q", sent, want)
			}
		})
	}

	t.Run("invalid settings never reach the backend", func(t *testing.T) {
		fs.heal()
		fs.failAll(serverError, guards...)
		res := fs.post("/admin/scales/1/setup", v("imt", "1", "f", "abc", "g", "98000"))
		if res.code != http.StatusSeeOther {
			t.Fatalf("%d %s", res.code, res.body)
		}
		loc, _ := url.Parse(res.header.Get("Location"))
		if msg := loc.Query().Get("msg"); msg != setupWholeNumbers {
			t.Errorf("message: %q", msg)
		}
	})

	t.Run("a refusal is shown on the page", func(t *testing.T) {
		fs.heal()
		fs.fail(answering(http.StatusOK, `{"refused":true,"message":"This scale has no editable setup settings."}`), "POST", backend)
		res := fs.post("/admin/scales/1/setup", v("imt", "1", "f", "123", "g", "98000"))
		if res.code != http.StatusSeeOther {
			t.Fatalf("%d %s", res.code, res.body)
		}
		loc, _ := url.Parse(res.header.Get("Location"))
		if msg := loc.Query().Get("msg"); msg != "This scale has no editable setup settings." {
			t.Errorf("message: %q", msg)
		}
	})

	t.Run("bad scale ids are not found", func(t *testing.T) {
		fs.heal()
		if res := fs.post("/admin/scales/abc/setup", v("imt", "1", "f", "1", "g", "98000")); res.code != http.StatusNotFound {
			t.Errorf("bad id: %d", res.code)
		}
	})
}

func TestOwnerSetupSavesResetsAndReportsErrors(t *testing.T) {
	fs := newFaultStack(t)
	const backend = "/users/1/households/7/devices/1/setup"
	for _, c := range []struct {
		name, body string
		form       url.Values
	}{
		{"save", `{"values":{"imt":0,"f":456,"g":97800}}`, v("household", "7", "imt", "0", "f", "456", "g", "97800")},
		{"reset", `{"reset":true}`, v("household", "7", "reset", "1")},
	} {
		t.Run(c.name, func(t *testing.T) {
			fs.heal()
			var sent []string
			fs.fail(recording(&sent, http.StatusOK, `{"message":"Saved."}`), "POST", backend)
			res := fs.post("/u/1/scales/1/setup", c.form)
			if res.code != http.StatusSeeOther || !strings.HasPrefix(res.header.Get("Location"), "/u/1/scales/1?") {
				t.Fatalf("%d %q %s", res.code, res.header.Get("Location"), res.body)
			}
			loc, _ := url.Parse(res.header.Get("Location"))
			if loc.Query().Get("msg") != "Saved." {
				t.Errorf("message: %q", loc.Query().Get("msg"))
			}
			want := "/internal/v1" + backend + " " + c.body
			if len(sent) != 1 || sent[0] != want {
				t.Fatalf("sent %q, want %q", sent, want)
			}
		})
	}

	t.Run("invalid settings never reach the backend", func(t *testing.T) {
		fs.heal()
		fs.failAll(serverError, guards...)
		res := fs.post("/u/1/scales/1/setup", v("household", "7", "imt", "1", "f", "x", "g", "98000"))
		if res.code != http.StatusSeeOther {
			t.Fatalf("%d %s", res.code, res.body)
		}
		loc, _ := url.Parse(res.header.Get("Location"))
		if msg := loc.Query().Get("msg"); msg != setupWholeNumbers {
			t.Errorf("message: %q", msg)
		}
	})

	t.Run("a missing or bad household is not found", func(t *testing.T) {
		fs.heal()
		for _, form := range []url.Values{
			v("imt", "1", "f", "123", "g", "98000"),
			v("household", "0", "imt", "1", "f", "123", "g", "98000"),
			v("household", "abc", "imt", "1", "f", "123", "g", "98000"),
		} {
			if res := fs.post("/u/1/scales/1/setup", form); res.code != http.StatusNotFound {
				t.Errorf("%v: %d", form, res.code)
			}
		}
		if res := fs.post("/u/1/scales/abc/setup", v("household", "7", "reset", "1")); res.code != http.StatusNotFound {
			t.Errorf("bad scale id: %d", res.code)
		}
	})

	t.Run("a backend refusal is shown on the page", func(t *testing.T) {
		fs.heal()
		fs.fail(answering(http.StatusUnprocessableEntity, `{"code":"invalid","message":"Enter all three setup settings."}`), "POST", backend)
		res := fs.post("/u/1/scales/1/setup", v("household", "7", "imt", "1", "f", "123", "g", "98000"))
		if res.code != http.StatusSeeOther {
			t.Fatalf("%d %s", res.code, res.body)
		}
		loc, _ := url.Parse(res.header.Get("Location"))
		if msg := loc.Query().Get("msg"); msg != "Enter all three setup settings." {
			t.Errorf("message: %q", msg)
		}
	})
}

func TestSetupPagesSayTheBackendIsUnavailableWhenItFails(t *testing.T) {
	fs := newFaultStack(t)
	for _, c := range []struct {
		name, path string
		form       url.Values
	}{
		{"admin save", "/admin/scales/1/setup", v("imt", "1", "f", "123", "g", "98000")},
		{"admin reset", "/admin/scales/1/setup", v("reset", "1")},
		{"owner save", "/u/1/scales/1/setup", v("household", "7", "imt", "1", "f", "123", "g", "98000")},
		{"owner reset", "/u/1/scales/1/setup", v("household", "7", "reset", "1")},
	} {
		t.Run(c.name, func(t *testing.T) {
			fs.heal()
			fs.failAll(serverError, guards...)
			if res := fs.post(c.path, c.form); res.code != http.StatusServiceUnavailable {
				t.Fatalf("%d %s", res.code, res.body)
			}
		})
	}
}

func TestTheAdminSlotFormPassesTheScreenChoiceOrderToTheBackend(t *testing.T) {
	fs := newScalesStack(t)
	var sent []string
	fs.fail(recording(&sent, http.StatusOK, `{"message":"Saved."}`), "POST", "/admin/yow/scales/1/slots")
	res := fs.post("/admin/scales/1/slots", url.Values{
		"slot_user": {"root"}, "slot_id": {"1"}, "slot_short": {"RT"}, "slot_screens": {"2,14,15"},
	})
	if res.code != http.StatusSeeOther {
		t.Fatalf("%d %s", res.code, res.body)
	}
	if len(sent) != 1 || !strings.Contains(sent[0], `"screens":"2,14,15"`) {
		t.Fatalf("sent %q", sent)
	}
}
