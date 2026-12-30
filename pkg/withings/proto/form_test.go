package scaleproto

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseFormMergesQueryAndBodyAndKeepsDuplicates(t *testing.T) {
	f, err := ParseForm("appliver=1311&appname=WBS13&apppfm=device", []byte("action=get&userid=1&userid=2&userid=3&empty=&flag&&=x"))
	if err != nil {
		t.Fatal(err)
	}
	if f.Get("appname") != "WBS13" || f.Get("action") != "get" || !f.Has("flag") || f.Get("flag") != "" || !f.Has("empty") {
		t.Fatalf("%+v", f)
	}
	if got := f.GetAll("userid"); !reflect.DeepEqual(got, []string{"1", "2", "3"}) {
		t.Fatalf("%v", got)
	}
	if f.Get("") != "x" || f.Has("missing") || f.Get("missing") != "" || f.GetAll("missing") != nil && len(f.GetAll("missing")) != 0 {
		t.Fatal("lookup")
	}
	if _, found := f.Lookup("missing"); found {
		t.Fatal("Lookup found a missing key")
	}
	want := []string{"appliver", "appname", "apppfm", "action", "userid", "empty", "flag", ""}
	if got := f.Keys(); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	// the copies do not alias the form
	f.GetAll("userid")[0] = "9"
	f.Keys()[0] = "z"
	if f.Get("userid") != "1" || f.Keys()[0] != "appliver" {
		t.Fatal("aliasing")
	}
}

func TestTheQueryComesBeforeTheBody(t *testing.T) {
	f, _ := ParseForm("a=q", []byte("a=b"))
	if f.Get("a") != "q" || !reflect.DeepEqual(f.GetAll("a"), []string{"q", "b"}) {
		t.Fatalf("%v", f.GetAll("a"))
	}
}

func TestParseFormDecodesLikeAURLSearchParams(t *testing.T) {
	f, _ := ParseForm("", []byte("a=hello+world%21&b=%zz%4&c=%C3%A9&d=%FF%FEx&e%20k=1&f=100%&g=%41%42"))
	for k, want := range map[string]string{"a": "hello world!", "b": "%zz%4", "c": "é", "d": "\uFFFDx", "e k": "1", "f": "100%", "g": "AB"} {
		if got := f.Get(k); got != want {
			t.Errorf("%q: %q, want %q", k, got, want)
		}
	}
	f, _ = ParseForm("", []byte("h=%4g&i=%g4&j=%aF"))
	if f.Get("h") != "%4g" || f.Get("i") != "%g4" || f.Get("j") != "\uFFFD" {
		t.Errorf("%q %q %q", f.Get("h"), f.Get("i"), f.Get("j"))
	}
}

func TestParseFormRefusesABodyOver128KiB(t *testing.T) {
	if _, err := ParseForm("", make([]byte, MaxBody+1)); err != ErrTooLarge {
		t.Fatalf("%v", err)
	}
	body := []byte("a=" + strings.Repeat("x", MaxBody-2))
	f, err := ParseForm("", body)
	if err != nil || len(f.Get("a")) != MaxBody-2 {
		t.Fatalf("%v", err)
	}
}

func TestRouteOnlyAcceptsPostToScalePaths(t *testing.T) {
	for path, want := range map[string]string{
		"/once": EndpointOnce, "/cgi-bin/once": EndpointOnce, "/session": EndpointSession, "/cgi-bin/session": EndpointSession,
		"/measure": EndpointMeasure, "/cgi-bin/measure": EndpointMeasure, "/v2/screen": EndpointScreen,
		"/v2/summary": EndpointSummary, "/v2/weather": EndpointWeather, "/v2/event": EndpointEvent,
		"/v2/measure": EndpointUpdate, "/v2/feature": EndpointFeature, "/v2/signal": EndpointSignal,
	} {
		if got, ok := Route("POST", path); !ok || got != want {
			t.Errorf("%s: %q %v", path, got, ok)
		}
		if _, ok := Route("GET", path); ok {
			t.Errorf("GET %s routed", path)
		}
	}
	for _, path := range []string{"/maint", "/", "/cgi-bin/v2/screen", "/once/", "/ONCE", "/api/v1/users"} {
		if _, ok := Route("POST", path); ok {
			t.Errorf("%s routed", path)
		}
	}
}

func TestDispatchFollowsTheActionTable(t *testing.T) {
	cases := []struct {
		endpoint, action string
		call             Call
		ok               bool
	}{
		{EndpointOnce, "get", CallOnce, true}, {EndpointOnce, "probe", CallProbe, true}, {EndpointOnce, "", "", false},
		{EndpointSession, "new", CallNewSession, true}, {EndpointSession, "delete", CallDeleteSession, true}, {EndpointSession, "x", "", false},
		{EndpointMeasure, "batchstore", CallMeasure, true}, {EndpointMeasure, "get", "", false},
		{EndpointScreen, "getbydeviceid", CallScreen, true}, {EndpointScreen, "getcontentbydeviceid", CallQuery, true}, {EndpointScreen, "x", "", false},
		{EndpointSummary, "getforscale", CallSummary, true}, {EndpointSummary, "", "", false},
		{EndpointWeather, "getforecast", CallWeather, true}, {EndpointWeather, "", "", false},
		{EndpointEvent, "fire", CallEvent, true}, {EndpointEvent, "", "", false},
		{EndpointSignal, "store", CallSignalStore, true}, {EndpointSignal, "", "", false},
		{EndpointUpdate, "whatever", CallQuery, true}, {EndpointFeature, "", CallQuery, true},
	}
	for _, c := range cases {
		f, _ := ParseForm("action="+c.action, nil)
		call, ok := Dispatch(c.endpoint, f)
		if ok != c.ok || (ok && call != c.call) {
			t.Errorf("%s %q: %q %v", c.endpoint, c.action, call, ok)
		}
	}
}

func TestBatteryLevelIsOneWholeNumberFrom0To100(t *testing.T) {
	for in, want := range map[string]int{"batterylvl=0": 0, "batterylvl=100": 100, "batterylvl=57": 57, "batterylvl=007": 7} {
		f, _ := ParseForm(in, nil)
		if got, ok := BatteryLevel(f); !ok || got != want {
			t.Errorf("%s: %d %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "batterylvl=", "batterylvl=101", "batterylvl=-1", "batterylvl=5.5", "batterylvl=abc", "batterylvl=1000", "batterylvl=5&batterylvl=6", "batterylvl=+5"} {
		f, _ := ParseForm(in, nil)
		if got, ok := BatteryLevel(f); ok {
			t.Errorf("%q accepted as %d", in, got)
		}
	}
}

func TestReportedInt(t *testing.T) {
	for s, want := range map[string]int64{"0": 0, "123": 123, "2147483647": 2147483647, "0000000001": 1} {
		if got, ok := ReportedInt(s); !ok || got != want {
			t.Errorf("%q: %d %v", s, got, ok)
		}
	}
	for _, s := range []string{"", "2147483648", "12345678901", "-1", "1a", " 1"} {
		if _, ok := ReportedInt(s); ok {
			t.Errorf("%q accepted", s)
		}
	}
}

func FuzzParseForm(f *testing.F) {
	f.Add("appliver=1311&appname=WBS13", []byte("action=get"))
	f.Add("", []byte("a=%zz&b=%C3%A9&c=+&&=&d"))
	f.Add("a=1", []byte("a=2&a=3&%00=%ff"))
	f.Fuzz(func(t *testing.T, query string, body []byte) {
		form, err := ParseForm(query, body)
		if err != nil {
			t.Fatalf("a small body failed: %v", err)
		}
		for _, k := range form.Keys() {
			all := form.GetAll(k)
			if len(all) == 0 || form.Get(k) != all[0] || !form.Has(k) {
				t.Fatalf("key %q: %q", k, all)
			}
			for _, v := range all {
				if strings.ToValidUTF8(v, "") != v {
					t.Fatalf("invalid UTF-8 in a value: %q", v)
				}
			}
		}
		// parsing is a function of its input
		again, _ := ParseForm(query, body)
		if !reflect.DeepEqual(form.Keys(), again.Keys()) {
			t.Fatal("not deterministic")
		}
	})
}
