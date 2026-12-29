package matproto

import (
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func enc(kv ...string) string {
	var b strings.Builder
	for i := 0; i < len(kv); i += 2 {
		if b.Len() > 0 {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(kv[i]) + "=" + url.QueryEscape(kv[i+1]))
	}
	return b.String()
}

func parse(t *testing.T, path, query, session string, body ...string) *Request {
	t.Helper()
	r, err := Parse("POST", path, query, session, []byte(strings.Join(body, "")))
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return r
}

func TestMatchAndBodyLimit(t *testing.T) {
	for _, p := range []string{PathOnce, PathSession, PathMaint, PathMeasure, PathActivity, PathEvent, PathAssociation, PathDevice} {
		if !Match("POST", p) {
			t.Errorf("POST %s not matched", p)
		}
		if Match("GET", p) {
			t.Errorf("GET %s matched", p)
		}
		if BodyLimit(p) != MaxBody && p != PathMaint {
			t.Errorf("%s limit %d", p, BodyLimit(p))
		}
	}
	if BodyLimit(PathMaint) != MaxCSVBody {
		t.Errorf("/maint limit %d", BodyLimit(PathMaint))
	}
	for _, p := range []string{"/", "/once/", "/ONCE", "/v2/unknown", "/fw/abc"} {
		if Match("POST", p) {
			t.Errorf("%s matched", p)
		}
	}
	for _, method := range []string{"GET", "HEAD"} {
		for _, p := range []string{"/fw/0123456789abcdef", "/fw/0123456789ABCDEF"} {
			if !Match(method, p) || BodyLimit(p) != 0 {
				t.Errorf("%s %s not matched or has a body limit", method, p)
			}
		}
		for _, p := range []string{"/fw/", "/fw/abc", "/fw/0123456789abcdef0", "/fw/0123456789abcdeg", "/fw/0123456789abcdef/x"} {
			if Match(method, p) {
				t.Errorf("%s %s matched", method, p)
			}
		}
	}
	for _, method := range []string{"PUT", "POST", "DELETE"} {
		if Match(method, "/fw/0123456789abcdef") && method == "POST" {
			t.Error("POST /fw matched")
		}
	}
	if Match("PUT", "/once") || Match("PUT", "/fw/0123456789abcdef") {
		t.Error("PUT matched")
	}
}

func TestParseRoutes(t *testing.T) {
	app := "appliver=105&appname=WSM02&apppfm=device"
	mac := "00:24:e4:aa:00:01"
	cases := []struct {
		name, path, query, session, body string
		kind                             Kind
	}{
		{"once get", PathOnce, app, "", enc("action", "get"), KindOnce},
		{"once probe", PathOnce, app, "", enc("action", "probe"), KindProbe},
		{"once action in query", PathOnce, app + "&action=probe", "", "", KindProbe},
		{"session new", PathSession, app, "", enc("action", "new", "auth", mac, "hash", strings.Repeat("a", 64)), KindSessionNew},
		{"session delete", PathSession, "", "", enc("action", "delete", "sessionid", "abc"), KindSessionDelete},
		{"session delete in query", PathSession, "action=delete&sessionid=abc", "", "", KindSessionDelete},
		{"maint summary", PathMaint, app, "", enc("action", "store", "source", "1", "type", "1", "sessionid", "s", "data", "{}"), KindSummary},
		{"maint detail", PathMaint, app, "", enc("action", "store", "source", "1", "type", "4", "sessionid", "s", "data", "x"), KindDetail},
		{"maint other type", PathMaint, app, "", enc("action", "store", "source", "1", "type", "5"), KindOther},
		{"maint other source", PathMaint, app, "", enc("action", "store", "source", "2", "type", "1"), KindOther},
		{"maint other format", PathMaint, app, "", enc("action", "store", "source", "1", "type", "4", "format", "csv"), KindOther},
		{"maint no source", PathMaint, app, "", enc("action", "store", "type", "4"), KindOther},
		{"measure", PathMeasure, app, "", enc("action", "storewamhf", "sessionid", "s", "userid", "42", "measuregrps", "[]"), KindMeasure},
		{"activity store", PathActivity, app, "", enc("action", "store", "sessionid", "s"), KindActivityStore},
		{"activity update", PathActivity, app, "", enc("action", "update", "sessionid", "s", "activityid", "7"), KindActivityUpdate},
		{"event", PathEvent, app, "", enc("action", "fire", "sessionid", "s", "type", "74", "epoch", "1766000000"), KindEvent},
		{"association", PathAssociation, app, "", enc("sessionid", "s"), KindAssociation},
		{"device", PathDevice, app, "", enc("action", "getgatewayinfo", "sessionid", "s"), KindDevice},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, err := Parse("POST", c.path, c.query, c.session, []byte(c.body))
			if err != nil || r.Kind != c.kind {
				t.Fatalf("%v %v", r, err)
			}
			if c.name == "session new" {
				if r.Login == nil || r.Login.Auth != mac || r.Login.MAC != "0024E4AA0001" || r.Login.Hash != strings.Repeat("a", 64) {
					t.Fatalf("login %+v", r.Login)
				}
				if r.Login.Firmware != nil || r.Login.Battery != nil || r.Login.MfgID != nil {
					t.Fatalf("absent fields %+v", r.Login)
				}
			}
			if c.kind == KindMeasure {
				if r.UserID == nil || *r.UserID != 42 || r.Payload != "[]" || r.SessionID != "s" {
					t.Fatalf("measure %+v", r)
				}
			}
			if c.kind == KindSummary || c.kind == KindDetail {
				wantType, wantData := 1, "{}"
				if c.kind == KindDetail {
					wantType, wantData = 4, "x"
				}
				if r.Source != 1 || r.Type != wantType || r.Payload != wantData {
					t.Fatalf("maint %+v", r)
				}
			}
		})
	}
	// session new with all the fields the mat reports about itself
	r := parse(t, PathSession, "", "", enc("action", "new", "auth", "0024e4aa0001", "hash", "h",
		"hashmethod", "sha256", "currentfw", "105", "batterylvl", "87", "mfgid", "1441909"))
	if r.Login.MAC != "0024E4AA0001" || *r.Login.Firmware != 105 || *r.Login.Battery != 87 || *r.Login.MfgID != 1441909 || r.Login.HashMethod != "sha256" {
		t.Fatalf("login %+v", r.Login)
	}
	// unreadable self-reported values are not a reason to refuse the login
	r = parse(t, PathSession, "", "", enc("action", "new", "auth", mac, "hash", "h", "currentfw", "x", "batterylvl", "-"))
	if r.Login.Firmware != nil || r.Login.Battery != nil {
		t.Fatalf("login %+v", r.Login)
	}
	// the mac of a summary is normalised
	r = parse(t, PathMaint, "", "", enc("action", "store", "source", "1", "type", "1", "mac", mac, "data", "{}"))
	if r.MAC != "0024E4AA0001" || r.Type != 1 || r.Payload != "{}" {
		t.Fatalf("maint %+v", r)
	}
	// a binary upload takes its session from the header and keeps the body
	r = parse(t, PathMaint, "action=store&source=1&type=4&format=bin", "sid1", "\x00binary")
	if r.Kind != KindOther || r.SessionID != "sid1" || string(r.Binary) != "\x00binary" || !strings.EqualFold(r.Form.Get("format"), "bin") {
		t.Fatalf("binary %+v", r)
	}
	// the header only counts on a binary upload; a form sessionid also works there
	r = parse(t, PathMaint, "action=store&source=1&type=4&format=BIN&sessionid=q", "")
	if r.Kind != KindOther || r.SessionID != "q" {
		t.Fatalf("binary query session %+v", r)
	}
	r = parse(t, PathMaint, "action=store&source=1&type=4&format=bin", "", "not a form")
	if r.Kind != KindOther || r.SessionID != "" {
		t.Fatalf("binary empty %+v", r)
	}
	r = parse(t, PathMaint, "", "ignored-header", enc("action", "store", "source", "1", "type", "1"))
	if r.Kind != KindSummary || r.SessionID != "" {
		t.Fatalf("header on a form %+v", r)
	}
}

func TestParseRefusesUnknownRoutesActionsAndDuplicates(t *testing.T) {
	for _, c := range []struct {
		method, path, query, session, body string
		want                               error
	}{
		{"GET", PathOnce, "", "", "", ErrRoute},
		{"POST", "/nope", "", "", "", ErrRoute},
		{"POST", PathOnce, "", "", enc("action", "x"), ErrAction},
		{"POST", PathSession, "", "", enc("action", "x"), ErrAction},
		{"POST", PathMaint, "", "", enc("action", "x", "source", "1", "type", "1"), ErrAction},
		{"POST", PathMeasure, "", "", enc("action", "store"), ErrAction},
		{"POST", PathActivity, "", "", enc("action", "x"), ErrAction},
		{"POST", PathEvent, "", "", enc("action", "x"), ErrAction},
		{"POST", PathOnce, "action=get", "", enc("action", "get"), ErrDuplicate},
		{"POST", PathOnce, "action=get&action=probe", "", "", ErrDuplicate},
		{"POST", PathOnce, "", "", enc("action", "get", "action", "get"), ErrDuplicate},
		{"POST", PathOnce, "sessionid=a", "", enc("action", "get", "sessionid", "b"), ErrDuplicate},
		{"POST", PathSession, "", "", enc("action", "new", "auth", "a", "hash", "b", "auth", "a"), ErrDuplicate},
		{"POST", PathSession, "hash=h", "", enc("action", "new", "auth", "00:24:e4:aa:00:01", "hash", "h"), ErrDuplicate},
		{"POST", PathSession, "", "", enc("action", "new", "auth", "bad"), ErrInvalid},
		{"POST", PathSession, "", "", enc("action", "new", "auth", "00:24:e4:aa:00:01"), ErrInvalid},
		{"POST", PathSession, "", "", enc("action", "new", "auth", "00:24:e4:aa:00:01", "hash", " "), ErrInvalid},
		{"POST", PathMaint, "", "", enc("action", "store", "source", "1", "type", "1", "mac", "bad", "data", "{}"), ErrInvalid},
		{"POST", PathMaint, "", "", enc("action", "store", "source", "x", "type", "1"), ErrInvalid},
		{"POST", PathMaint, "", "", enc("action", "store", "source", "1", "type", "x"), ErrInvalid},
		{"POST", PathMeasure, "", "", enc("action", "storewamhf", "userid", "x"), ErrInvalid},
		{"POST", PathMaint, "action=store&source=1&type=4&format=bin&sessionid=q", "h", "", ErrDuplicate},
	} {
		_, err := Parse(c.method, c.path, c.query, c.session, []byte(c.body))
		if !errors.Is(err, c.want) {
			t.Errorf("%s %s %q %q: %v, want %v", c.method, c.path, c.query, c.body, err, c.want)
		}
	}
	// Other repeated fields are left to the form parser.
	r := parse(t, PathOnce, "x=1&x=2", "", enc("action", "get", "userid", "1", "userid", "2"))
	if r.Form.GetAll("x")[0] != "1" || len(r.Form.GetAll("userid")) != 2 {
		t.Fatalf("form %v", r.Form.Keys())
	}
	if r.Form.Get("missing") != "" || r.Form.Has("missing") {
		t.Fatal("missing key")
	}
}

func TestParseLimits(t *testing.T) {
	big := strings.Repeat("x", MaxBody+1)
	if _, err := Parse("POST", PathMeasure, "", "", []byte(big)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("%v", err)
	}
	// a non-CSV /maint body is limited like every other request
	for _, body := range []string{
		enc("action", "store", "source", "1", "type", "1", "data", big),
		enc("action", "store", "source", "1", "type", "2", "data", big),
		enc("action", "store", "source", "1", "type", "4", "format", "csv", "data", big),
	} {
		if _, err := Parse("POST", PathMaint, "", "", []byte(body)); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%v", err)
		}
	}
	// a binary upload is an "other": 128 KiB too
	if _, err := Parse("POST", PathMaint, "action=store&source=1&type=4&format=bin", "", make([]byte, MaxBody+1)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("%v", err)
	}
	if _, err := Parse("POST", PathMaint, "action=store&source=1&type=4&format=bin", "", make([]byte, MaxBody)); err != nil {
		t.Fatal(err)
	}
	// the CSV upload may be 512 KiB
	prefix := "action=store&source=1&type=4&data="
	csv := prefix + strings.Repeat("x", MaxCSVBody-len(prefix))
	if len(csv) != MaxCSVBody {
		t.Fatal(len(csv))
	}
	if _, err := Parse("POST", PathMaint, "", "", []byte(csv)); err != nil {
		t.Fatal(err)
	}
	if _, err := Parse("POST", PathMaint, "", "", []byte(csv+"x")); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("%v", err)
	}
}

func TestParseKeepsTheFormAndMergedQuery(t *testing.T) {
	r := parse(t, PathSession, "appliver=105&appname=WSM02&apppfm=device", "",
		enc("action", "new", "auth", "00:24:e4:aa:00:01", "hash", "h", "extra", "v"))
	keys := []string{"appliver", "appname", "apppfm", "action", "auth", "hash", "extra"}
	if !reflect.DeepEqual(r.Form.Keys(), keys) || r.Form.Get("appname") != "WSM02" || r.Form.Get("extra") != "v" {
		t.Fatalf("form %v", r.Form.Keys())
	}
}

func FuzzParse(f *testing.F) {
	f.Add(PathOnce, "appliver=105&appname=WSM02&apppfm=device", "", []byte("action=get"))
	f.Add(PathSession, "", "", []byte("action=new&auth=00:24:e4:aa:00:01&hash=x"))
	f.Add(PathMaint, "action=store&source=1&type=4&format=bin", "sid", []byte("\x00\x01"))
	f.Add(PathActivity, "action=store&sessionid=s&sessionid=t", "", []byte("%zz=\xff"))
	f.Add("/nope", "", "", []byte("action=x"))
	f.Fuzz(func(t *testing.T, path, query, session string, body []byte) {
		r, err := Parse("POST", path, query, session, body)
		if err != nil {
			if errors.Is(err, ErrTooLarge) {
				return
			}
			if r != nil {
				t.Fatalf("request beside an error: %+v", r)
			}
			return
		}
		if r == nil || r.Kind == "" {
			t.Fatalf("a parsed request without a kind: %+v", r)
		}
		again, err := Parse("POST", path, query, session, body)
		if err != nil || !reflect.DeepEqual(r, again) {
			t.Fatal("parsing is not deterministic")
		}
	})
}
