package scaleproto

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func findField(fields []ObservedField, name string) (ObservedField, bool) {
	for _, f := range fields {
		if f.Name == name {
			return f, true
		}
	}
	return ObservedField{}, false
}

func mustField(t *testing.T, fields []ObservedField, name string) ObservedField {
	t.Helper()
	f, ok := findField(fields, name)
	if !ok {
		t.Fatalf("field %q not found in %+v", name, fields)
	}
	return f
}

func findJSONByName(nodes []ObservedJSON, name string) (ObservedJSON, bool) {
	for _, n := range nodes {
		if n.Name == name {
			return n, true
		}
		if child, ok := findJSONByName(n.Fields, name); ok {
			return child, true
		}
	}
	return ObservedJSON{}, false
}

func mustJSONByName(t *testing.T, nodes []ObservedJSON, name string) ObservedJSON {
	t.Helper()
	n, ok := findJSONByName(nodes, name)
	if !ok {
		t.Fatalf("json node %q not found in %+v", name, nodes)
	}
	return n
}

func countJSONNodes(nodes []ObservedJSON) int {
	n := len(nodes)
	for _, node := range nodes {
		n += countJSONNodes(node.Fields)
	}
	return n
}

func maxJSONDepth(nodes []ObservedJSON, depth int) int {
	m := 0
	for _, node := range nodes {
		if depth > m {
			m = depth
		}
		if d := maxJSONDepth(node.Fields, depth+1); d > m {
			m = d
		}
	}
	return m
}

func TestImplementedRoutesAndActionsAreNotObserved(t *testing.T) {
	cases := []struct{ path, action string }{
		{"/once", "get"}, {"/once", "probe"}, {"/cgi-bin/once", "get"},
		{"/session", "new"}, {"/session", "delete"}, {"/cgi-bin/session", "delete"},
		{"/measure", "batchstore"}, {"/cgi-bin/measure", "batchstore"},
		{"/v2/screen", "getbydeviceid"}, {"/v2/screen", "getcontentbydeviceid"},
		{"/v2/summary", "getforscale"}, {"/v2/weather", "getforecast"},
		{"/v2/event", "fire"}, {"/v2/measure", "getlastupdate"}, {"/v2/feature", "getbydevice"},
	}
	for _, c := range cases {
		u, sid, ok := Observe("POST", c.path, "appname=WBS13&objects=devices", []byte("action="+c.action), "", 200, true)
		if ok {
			t.Errorf("%s action %q was observed as unsupported: %+v", c.path, c.action, u)
		}
		if !reflect.DeepEqual(u, UnsupportedRequest{}) || sid != "" {
			t.Errorf("%s action %q: got %+v sid %q", c.path, c.action, u, sid)
		}
	}
	// The query action comes before the body action, so this request is implemented.
	if u, _, ok := Observe("POST", "/once", "action=get", []byte("action=future"), "", 200, false); ok {
		t.Fatalf("query action should win: %+v", u)
	}
}

func TestUnsupportedActionOnKnownPathKeepsStatusAndEndpoint(t *testing.T) {
	u, sid, ok := Observe("POST", "/once", "appname=WBS13", []byte("action=future"), "", 400, false)
	if !ok || sid != "" {
		t.Fatalf("ok=%v sid=%q", ok, sid)
	}
	if u.Method != "POST" || u.Path != "/once" || u.Action != "future" || u.Endpoint != EndpointOnce ||
		u.Reason != reasonUnsupportedAction || u.Status != 400 || u.Transport != "http" || u.Size != len("action=future") {
		t.Fatalf("unexpected record: %+v", u)
	}
	if u.Claims.Model != "WBS13" || u.Truncated || u.Malformed {
		t.Fatalf("unexpected flags/claims: %+v", u)
	}

	u, _, ok = Observe("POST", "/v2/summary", "", []byte("action=other"), "", 418, true)
	if !ok || u.Status != 418 || u.Transport != "https" || u.Endpoint != EndpointSummary || u.Reason != reasonUnsupportedAction {
		t.Fatalf("unexpected status/transport: %+v ok=%v", u, ok)
	}

	u, _, ok = Observe("GET", "/v2/screen", "action=getbydeviceid&type=scale", nil, "", 404, false)
	if !ok || u.Reason != reasonWrongMethod || u.Endpoint != EndpointScreen || u.Action != "getbydeviceid" || u.Status != 404 {
		t.Fatalf("wrong method: %+v ok=%v", u, ok)
	}
	if f, found := findField(u.Query, "type"); !found || !reflect.DeepEqual(f.Values, []string{"scale"}) {
		t.Fatalf("query not recorded on wrong method: %+v", u.Query)
	}

	u, _, ok = Observe("GET", "/session", "action=delete", []byte("whatever"), "", 405, false)
	if !ok || u.Reason != reasonWrongMethod {
		t.Fatalf("GET-like wrong method on session: %+v ok=%v", u, ok)
	}

	// The query endpoints leave the action check to QueryReply, so an unknown action (or a
	// getlastupdate without objects=devices) is still an unsupported action.
	for _, c := range []struct{ path, query string }{
		{"/v2/measure", "action=future"},
		{"/v2/measure", "action=getlastupdate"},
		{"/v2/measure", "action=getlastupdate&objects=users"},
		{"/v2/feature", "action=future"},
		{"/v2/feature", ""},
	} {
		u, _, ok = Observe("POST", c.path, c.query, nil, "", 400, false)
		if !ok || u.Reason != reasonUnsupportedAction {
			t.Fatalf("query action %s %q: %+v ok=%v", c.path, c.query, u, ok)
		}
	}
}

func TestTooLargeBodyIsObservedWithSizeAndTruncation(t *testing.T) {
	prefix := "action=get&"
	body := append([]byte(prefix), bytes.Repeat([]byte("x"), MaxBody+1-len(prefix))...)
	u, _, ok := Observe("POST", "/once", "", body, "", 413, false)
	if !ok {
		t.Fatal("oversized body was not observed")
	}
	if u.Reason != reasonBodyTooLarge || u.Status != 413 || !u.Truncated || u.Size != MaxBody {
		t.Fatalf("unexpected oversized record: %+v", u)
	}
	if u.Action != "get" {
		t.Fatalf("prefix action should still be parsed: %+v", u)
	}

	// A wrong method stays a wrong-method reason even when the body is huge.
	u, _, ok = Observe("GET", "/once", "", body, "", 413, false)
	if !ok || u.Reason != reasonWrongMethod {
		t.Fatalf("wrong method with big body: %+v", u)
	}

	// Unknown scale-shaped path with a huge body is also recorded as body-too-large.
	u, _, ok = Observe("POST", "/v2/future", "", body, "", 413, false)
	if !ok || u.Reason != reasonBodyTooLarge {
		t.Fatalf("unknown path with big body: %+v", u)
	}

	// A query longer than MaxBody is parsed up to the cap and marks the record truncated.
	query := "action=bad&type=" + strings.Repeat("q", MaxBody)
	u, _, ok = Observe("POST", "/v2/future", query, nil, "", 400, false)
	if !ok || !u.Truncated || u.Action != "bad" || u.Reason != reasonUnknownPath {
		t.Fatalf("oversized query: %+v ok=%v", u, ok)
	}
}

func TestUnknownScaleShapedPathsAcceptedAndScannersRejected(t *testing.T) {
	for _, path := range []string{"/v2/unknown", "/cgi-bin/unknown", "/v2/", "/cgi-bin/extra/path"} {
		u, _, ok := Observe("POST", path, "", nil, "", 404, false)
		if !ok || u.Reason != reasonUnknownPath || u.Endpoint != "" || u.Path != path {
			t.Errorf("%s: %+v ok=%v", path, u, ok)
		}
	}
	for _, marker := range observedScaleMarkers {
		u, _, ok := Observe("POST", "/scanner", marker+"=value", nil, "", 400, false)
		if !ok || u.Reason != reasonUnknownPath || u.Endpoint != "" {
			t.Errorf("marker %s rejected or wrong: %+v ok=%v", marker, u, ok)
		}
	}
	if _, _, ok := Observe("POST", "/scanner", "appname=WBS13", nil, "", 400, false); !ok {
		t.Error("marker in query rejected")
	}
	for _, c := range []struct {
		method, path, query string
		body                []byte
	}{
		{"POST", "/scanner", "action=", nil},
		{"POST", "/scanner", "", []byte("action=")},
		{"GET", "/v2/unknown", "", nil},
		{"POST", "/favicon.ico", "", nil},
		{"POST", "/api/v1/users", "", []byte("user=1")},
		{"POST", "/wp-login.php", "", []byte("log=admin&pwd=x")},
		{"PUT", "/v2/unknown", "", nil},
	} {
		if u, _, ok := Observe(c.method, c.path, c.query, c.body, "", 404, false); ok {
			t.Errorf("%s %s %q %q was accepted: %+v", c.method, c.path, c.query, c.body, u)
		}
	}
	longPath := "/v2/" + strings.Repeat("a", 300)
	u, _, ok := Observe("POST", longPath, "", nil, "", 404, false)
	if !ok || len(u.Path) != 256 || !u.Truncated || u.Reason != reasonUnknownPath {
		t.Fatalf("long path: %+v ok=%v", u, ok)
	}
	if _, _, ok := Observe("POST", "/scanner/"+strings.Repeat("a", 300), "", nil, "", 404, false); ok {
		t.Fatal("long random path accepted")
	}
}

func TestQueryAndFormAreMergedForClassificationButReportedSeparately(t *testing.T) {
	u, _, ok := Observe("POST", "/once", "action=bad&appname=WBS13", []byte("action=other&applver=1311"), "", 400, false)
	if !ok || u.Action != "bad" || u.Reason != reasonUnsupportedAction {
		t.Fatalf("merge: %+v ok=%v", u, ok)
	}
	if _, found := findField(u.Query, "action"); !found {
		t.Fatalf("query action missing: %+v", u.Query)
	}
	if f := mustField(t, u.Form, "action"); !reflect.DeepEqual(f.Values, []string{"other"}) {
		t.Fatalf("form action: %+v", f)
	}
	if f := mustField(t, u.Query, "appname"); !reflect.DeepEqual(f.Values, []string{"WBS13"}) {
		t.Fatalf("query appname: %+v", f)
	}
	if f := mustField(t, u.Form, "applver"); !reflect.DeepEqual(f.Values, []string{"1311"}) {
		t.Fatalf("form applver: %+v", f)
	}
	// Implementation checks the query action first even when the body has another action.
	if _, _, ok := Observe("POST", "/once", "action=get", []byte("action=other"), "", 200, false); ok {
		t.Fatal("merged dispatch should use query action")
	}
	u, _, ok = Observe("POST", "/v2/measure", "", []byte("action=getlastupdate&objects=devices"), "", 200, false)
	if ok {
		t.Fatalf("/v2/measure getlastupdate with objects=devices is implemented: %+v", u)
	}
}

func TestRepeatedFieldsKeepCountAndCapValues(t *testing.T) {
	body := []byte("action=bad&appname=A&appname=B&appname=C&appname=D&appname=E&userid=1&userid=2&batterylvl=10&batterylvl=20&blank=&foo=x")
	u, _, ok := Observe("POST", "/v2/unknown", "", body, "", 400, false)
	if !ok || !u.Truncated {
		t.Fatalf("ok=%v truncated=%v", ok, u.Truncated)
	}
	appname := mustField(t, u.Form, "appname")
	if appname.Count != 5 || !reflect.DeepEqual(appname.Values, []string{"A", "B", "C", "D"}) || appname.Redacted {
		t.Fatalf("appname: %+v", appname)
	}
	userid := mustField(t, u.Form, "userid")
	if userid.Count != 2 || len(userid.Values) != 0 || !userid.Redacted {
		t.Fatalf("userid: %+v", userid)
	}
	battery := mustField(t, u.Form, "batterylvl")
	if battery.Count != 2 || !reflect.DeepEqual(battery.Values, []string{"10", "20"}) || battery.Redacted {
		t.Fatalf("batterylvl: %+v", battery)
	}
	blank := mustField(t, u.Form, "blank")
	if blank.Count != 1 || len(blank.Values) != 0 || blank.Redacted {
		t.Fatalf("blank unknown field should not be redacted: %+v", blank)
	}
	foo := mustField(t, u.Form, "foo")
	if foo.Count != 1 || !foo.Redacted || len(foo.Values) != 0 {
		t.Fatalf("foo: %+v", foo)
	}
}

func TestFieldListCapsAt64AndNotesTruncation(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 70; i++ {
		if i > 0 {
			b.WriteByte('&')
		}
		fmt.Fprintf(&b, "k%02d=%d", i, i)
	}
	u, _, ok := Observe("POST", "/v2/unknown", b.String(), nil, "", 400, false)
	if !ok || len(u.Query) >= 70 || len(u.Query) > maxObservedFields || !u.Truncated {
		t.Fatalf("len=%d truncated=%v ok=%v", len(u.Query), u.Truncated, ok)
	}
	if _, found := findField(u.Query, "k00"); !found {
		t.Fatal("first field should be kept")
	}
	helperFields := make([]ObservedField, 70)
	for i := range helperFields {
		helperFields[i] = ObservedField{Name: "k", Kind: "string"}
	}
	got, cut := sanitizeObservedFields(helperFields)
	if len(got) != maxObservedFields || !cut {
		t.Fatalf("helper cap: len=%d cut=%v", len(got), cut)
	}
}

func TestAllowlistedMetadataIsKeptAndEverythingElseIsRedacted(t *testing.T) {
	var b strings.Builder
	allowValues := map[string]string{}
	for _, key := range []string{
		"action", "appname", "applver", "apppfm", "mfgid", "currentfw", "batterylvl",
		"hashmethod", "devtype", "category", "type", "epoch", "unit", "position",
		"feature_mask", "httpslink", "withaccids", "trigger", "enrich", "trademark",
		"network", "duration", "wstarget", "zreboot",
	} {
		value := "ok_" + key
		allowValues[key] = value
		fmt.Fprintf(&b, "%s=%s&", key, value)
	}
	sensitiveValues := map[string]string{
		"sessionid": "sec_session", "auth": "sec_auth", "hash": "sec_hash",
		"secret": "sec_secret", "mac": "sec_mac", "macaddress": "sec_macaddress",
		"password": "sec_password", "token": "sec_token", "email": "sec_email",
		"name": "sec_name", "userid": "sec_userid",
	}
	for key, value := range sensitiveValues {
		fmt.Fprintf(&b, "%s=%s&", key, value)
	}
	b.WriteString("measuregrps=%5B%5D&data=%5B%5D&foo=sec_foo&Token=sec_upper")

	u, _, ok := Observe("POST", "/v2/unknown", "type=querytype&action=bad", []byte(b.String()), "", 400, false)
	if !ok || u.Malformed {
		t.Fatalf("ok=%v malformed=%v", ok, u.Malformed)
	}
	for key, want := range allowValues {
		f := mustField(t, u.Form, key)
		if !reflect.DeepEqual(f.Values, []string{want}) || f.Redacted {
			t.Errorf("allowlisted %s: %+v", key, f)
		}
	}
	for key := range sensitiveValues {
		f := mustField(t, u.Form, key)
		if len(f.Values) != 0 || !f.Redacted || f.Count != 1 {
			t.Errorf("sensitive %s: %+v", key, f)
		}
	}
	if f := mustField(t, u.Form, "measuregrps"); f.Kind != "json" || len(f.Values) != 0 || !f.Redacted {
		t.Fatalf("measuregrps: %+v", f)
	}
	if f := mustField(t, u.Form, "data"); f.Kind != "json" || len(f.Values) != 0 || !f.Redacted {
		t.Fatalf("data: %+v", f)
	}
	if f := mustField(t, u.Form, "foo"); !f.Redacted || len(f.Values) != 0 {
		t.Fatalf("unknown foo: %+v", f)
	}
	if f := mustField(t, u.Form, "Token"); !f.Redacted || len(f.Values) != 0 {
		t.Fatalf("uppercase sensitive key: %+v", f)
	}
	if f := mustField(t, u.Query, "type"); !reflect.DeepEqual(f.Values, []string{"querytype"}) {
		t.Fatalf("query type: %+v", f)
	}
	if f := mustField(t, u.Query, "action"); !reflect.DeepEqual(f.Values, []string{"bad"}) {
		t.Fatalf("query action default: %+v", f)
	}

	encoded, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	for key, secret := range sensitiveValues {
		if bytes.Contains(encoded, []byte(secret)) {
			t.Errorf("secret value for %s leaked into JSON", key)
		}
	}
	if bytes.Contains(encoded, []byte("sec_foo")) || bytes.Contains(encoded, []byte("sec_upper")) {
		t.Error("unknown value leaked into JSON")
	}

	// An empty value under a sensitive key is not redacted.
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte("action=bad&password="), "", 400, false)
	if f := mustField(t, u.Form, "password"); f.Redacted || len(f.Values) != 0 {
		t.Fatalf("empty password: %+v", f)
	}
}

func TestSessionIDIsReturnedSeparatelyAndNeverStored(t *testing.T) {
	body := []byte("sessionid=body-secret&action=bad")
	u, sid, ok := Observe("POST", "/scanner", "", body, "", 400, false)
	if !ok || sid != "body-secret" {
		t.Fatalf("ok=%v sid=%q", ok, sid)
	}
	f := mustField(t, u.Form, "sessionid")
	if !f.Redacted || len(f.Values) != 0 || f.Count != 1 {
		t.Fatalf("form sessionid: %+v", f)
	}
	encoded, _ := json.Marshal(u)
	if bytes.Contains(encoded, []byte("body-secret")) {
		t.Fatal("session id leaked into struct JSON")
	}

	u, sid, ok = Observe("POST", "/scanner", "sessionid=query-secret", []byte("sessionid=body-secret"), "", 400, false)
	if !ok || sid != "query-secret" {
		t.Fatalf("query wins: sid=%q ok=%v", sid, ok)
	}
	encoded, _ = json.Marshal(u)
	if bytes.Contains(encoded, []byte("query-secret")) || bytes.Contains(encoded, []byte("body-secret")) {
		t.Fatal("session id leaked from query/body")
	}
	if qf := mustField(t, u.Query, "sessionid"); !qf.Redacted || len(qf.Values) != 0 {
		t.Fatalf("query sessionid: %+v", qf)
	}

	// Direct JSON sessionid is returned raw but redacted in the JSON detail.
	u, sid, ok = Observe("POST", "/v2/unknown", "", []byte(`{"sessionid":"json-secret","type":1,"appname":"JW"}`), "application/json", 400, false)
	if !ok || sid != "json-secret" || u.Claims.Model != "JW" {
		t.Fatalf("json session: sid=%q claims=%+v ok=%v", sid, u.Claims, ok)
	}
	sess := mustJSONByName(t, u.JSON, "sessionid")
	if !sess.Redacted || len(sess.Values) != 0 {
		t.Fatalf("json sessionid: %+v", sess)
	}
	encoded, _ = json.Marshal(u)
	if bytes.Contains(encoded, []byte("json-secret")) {
		t.Fatal("json session id leaked into struct JSON")
	}

	// A session id too long for VerifySession is not forwarded, so a single request cannot bloat
	// the internal report; the long raw value is still redacted from the stored evidence.
	_, sid, ok = Observe("POST", "/scanner", "sessionid="+strings.Repeat("s", 257)+"&action=bad", nil, "", 400, false)
	if !ok || sid != "" {
		t.Fatalf("long session: sid length=%d ok=%v", len(sid), ok)
	}

	// Implemented requests return neither record nor session id.
	u, sid, ok = Observe("POST", "/once", "", []byte("action=get&sessionid=implemented"), "", 200, false)
	if ok || sid != "" || !reflect.DeepEqual(u, UnsupportedRequest{}) {
		t.Fatalf("implemented: u=%+v sid=%q ok=%v", u, sid, ok)
	}
}

func TestClaimsComeFromBoundedFormOrDirectJSON(t *testing.T) {
	u, _, _ := Observe("POST", "/v2/unknown", "appname=WBS13&model=OTHER&currentfw=FW1&firmware=FW2", nil, "", 400, false)
	if u.Claims.Model != "WBS13" || u.Claims.Firmware != "FW1" {
		t.Fatalf("first claim keys: %+v", u.Claims)
	}
	u, _, _ = Observe("POST", "/v2/unknown", "appname=&model=ALT&currentfw=&firmware=FW3", nil, "", 400, false)
	if u.Claims.Model != "ALT" || u.Claims.Firmware != "FW3" {
		t.Fatalf("fallback claim keys: %+v", u.Claims)
	}
	long := strings.Repeat("m", 80)
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte("action=bad&appname="+long+"&currentfw=a%00b"), "", 400, false)
	if len(u.Claims.Model) != maxObservedValue || u.Claims.Firmware != "ab" || !u.Truncated {
		t.Fatalf("bounded claims: %+v truncated=%v", u.Claims, u.Truncated)
	}

	u, _, _ = Observe("POST", "/v2/unknown", "", []byte(`{"appname":"JW1","currentfw":"FJ1"}`), "application/json", 400, false)
	if u.Claims.Model != "JW1" || u.Claims.Firmware != "FJ1" {
		t.Fatalf("json first keys: %+v", u.Claims)
	}
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte(`{"appname":"","model":"JM","currentfw":"","firmware":"JF"}`), "application/json", 400, false)
	if u.Claims.Model != "JM" || u.Claims.Firmware != "JF" {
		t.Fatalf("json fallback keys: %+v", u.Claims)
	}
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte(`[ "array" ]`), "application/json", 400, false)
	if u.Claims.Model != "" || u.Claims.Firmware != "" {
		t.Fatalf("json array has no root object claims: %+v", u.Claims)
	}
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte(`{"model":123}`), "application/json", 400, false)
	if u.Claims.Model != "" {
		t.Fatalf("non-string json model: %+v", u.Claims)
	}
	// Form claims win over JSON claims.
	u, _, _ = Observe("POST", "/v2/unknown", "model=FROMMODEL", []byte(`{"model":"FROMJSON"}`), "application/json", 400, false)
	if u.Claims.Model != "FROMMODEL" {
		t.Fatalf("form should win: %+v", u.Claims)
	}
}

func TestJSONIsParsedOnlyForKnownKeysAndDirectApplicationJSON(t *testing.T) {
	body := []byte(`action=bad&measuregrps=[{"type":1,"unit":"kg","position":"x","value":80,"algo":"m"}]&data={"type":2}&sp=null&users=true&screen=false&summary="hello"&other={"type":9}`)
	u, _, ok := Observe("POST", "/v2/unknown", "", body, "", 400, false)
	if !ok || u.Malformed {
		t.Fatalf("ok=%v malformed=%v", ok, u.Malformed)
	}
	for key, kind := range map[string]string{
		"measuregrps": "array", "data": "object", "sp": "null", "users": "bool", "screen": "bool", "summary": "string",
	} {
		root, found := findJSONByName(u.JSON, key)
		if !found || root.Kind != kind {
			t.Errorf("json root %s: %+v found=%v", key, root, found)
		}
		f := mustField(t, u.Form, key)
		if f.Kind != "json" || !f.Redacted || len(f.Values) != 0 {
			t.Errorf("form json key %s: %+v", key, f)
		}
	}
	if _, found := findJSONByName(u.JSON, "other"); found {
		t.Fatal("unknown form key was parsed as JSON")
	}
	if f := mustField(t, u.Form, "other"); f.Kind != "string" || !f.Redacted {
		t.Fatalf("other field: %+v", f)
	}

	grp := mustJSONByName(t, u.JSON, "measuregrps")
	if grp.Count != 1 || len(grp.Fields) != 1 {
		t.Fatalf("measuregrps array: %+v", grp)
	}
	sample := grp.Fields[0]
	if sample.Name != "[]" || sample.Kind != "object" {
		t.Fatalf("sample wrapper: %+v", sample)
	}
	for name, want := range map[string]string{"type": "1", "unit": "kg", "position": "x", "algo": "m"} {
		n, found := findJSONByName(sample.Fields, name)
		if !found || !reflect.DeepEqual(n.Values, []string{want}) || n.Redacted {
			t.Errorf("allowed json scalar %s: %+v found=%v", name, n, found)
		}
	}
	value, found := findJSONByName(sample.Fields, "value")
	if !found || !value.Redacted || len(value.Values) != 0 || value.Kind != "number" {
		t.Fatalf("measurement value: %+v found=%v", value, found)
	}

	// Everything after `value` is a direct JSON body.
	body = []byte(`{"z":1,"a":2,"type":3}`)
	u, _, ok = Observe("POST", "/v2/unknown", "", body, "application/json; charset=UTF-8", 400, false)
	if !ok || len(u.JSON) != 1 || u.JSON[0].Kind != "object" {
		t.Fatalf("direct json: %+v ok=%v", u, ok)
	}
	names := make([]string, 0, len(u.JSON[0].Fields))
	for _, child := range u.JSON[0].Fields {
		names = append(names, child.Name)
	}
	if !reflect.DeepEqual(names, []string{"a", "type", "z"}) {
		t.Fatalf("json keys not sorted: %v", names)
	}
	if n := mustJSONByName(t, u.JSON, "type"); !reflect.DeepEqual(n.Values, []string{"3"}) {
		t.Fatalf("json type: %+v", n)
	}

	// A JSON body with another content type is form data, not JSON.
	u, _, ok = Observe("POST", "/v2/unknown", "", []byte(`{"type":1}`), "text/plain", 400, false)
	if !ok || len(u.JSON) != 0 || len(u.Form) != 1 {
		t.Fatalf("non-json body: %+v ok=%v", u, ok)
	}
	// Semicolon in media type at position zero and other media types.
	for ct, want := range map[string]bool{
		"application/json": true, " Application/JSON ; charset=x": true,
		";charset=utf-8": false, "text/plain": false, "application/jsonx": false,
	} {
		if got := isJSONContentType(ct); got != want {
			t.Errorf("isJSONContentType(%q)=%v want %v", ct, got, want)
		}
	}

	// Empty/whitespace JSON bodies and values are skipped silently.
	u, _, _ = Observe("POST", "/v2/unknown", "action=bad", []byte("  \n"), "application/json", 400, false)
	if len(u.JSON) != 0 || u.Malformed {
		t.Fatalf("empty json body: %+v", u)
	}
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte("action=bad&measuregrps=  "), "", 400, false)
	if len(u.JSON) != 0 || u.Malformed {
		t.Fatalf("empty form json value: %+v", u)
	}

	// Malformed and trailing JSON are flagged without a JSON tree.
	for _, raw := range []string{"{bad", "{} {}", `{"a":`} {
		u, _, _ = Observe("POST", "/v2/unknown", "action=bad", []byte("measuregrps="+raw), "", 400, false)
		if !u.Malformed || len(u.JSON) != 0 {
			t.Errorf("%q: malformed=%v json=%+v", raw, u.Malformed, u.JSON)
		}
	}
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte("{bad"), "application/json", 400, false)
	if !u.Malformed {
		t.Fatal("malformed direct json not marked")
	}
	// One valid JSON key alongside a malformed one keeps the valid tree.
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte("action=bad&data=%7B%22type%22%3A1%7D&measuregrps=%7Bbad"), "", 400, false)
	if !u.Malformed || len(u.JSON) != 1 || u.JSON[0].Name != "data" {
		t.Fatalf("mixed json: malformed=%v json=%+v", u.Malformed, u.JSON)
	}

	// Repeated JSON form values become separate roots in order.
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte("action=bad&measuregrps=%7B%22type%22%3A1%7D&measuregrps=%7B%22type%22%3A2%7D"), "", 400, false)
	if len(u.JSON) != 2 || u.JSON[0].Name != "measuregrps" || u.JSON[1].Name != "measuregrps" {
		t.Fatalf("repeated json roots: %+v", u.JSON)
	}
	if n := mustJSONByName(t, u.JSON[0].Fields, "type"); !reflect.DeepEqual(n.Values, []string{"1"}) {
		t.Fatalf("first root type: %+v", n)
	}
	if n := mustJSONByName(t, u.JSON[1].Fields, "type"); !reflect.DeepEqual(n.Values, []string{"2"}) {
		t.Fatalf("second root type: %+v", n)
	}
}

func TestJSONScalarKindsArraysAndSensitiveKeys(t *testing.T) {
	// All scalar root kinds are represented; non-allowlisted scalar values are redacted.
	for _, c := range []struct {
		raw       string
		kind      string
		redacted  bool
		valueKept bool
	}{
		{"true", "bool", true, false}, {"false", "bool", true, false},
		{"null", "null", false, false}, {`"text"`, "string", true, false},
		{"12", "number", true, false},
	} {
		u, _, ok := Observe("POST", "/v2/unknown", "action=bad", []byte("measuregrps="+c.raw), "", 400, false)
		if !ok || u.Malformed || len(u.JSON) != 1 {
			t.Fatalf("%s: %+v ok=%v", c.raw, u, ok)
		}
		root := u.JSON[0]
		if root.Kind != c.kind || root.Redacted != c.redacted || len(root.Values) != 0 {
			t.Errorf("%s: %+v", c.raw, root)
		}
	}
	// An allowlisted scalar value is kept, with control characters stripped.
	u, _, _ := Observe("POST", "/v2/unknown", "", []byte(`{"type":"o\u0000t","unit":"kg","position":"p","algo":"a","name":"bob","sessionid":"s"}`), "application/json", 400, false)
	for name, want := range map[string]string{"type": "ot", "unit": "kg", "position": "p", "algo": "a"} {
		n := mustJSONByName(t, u.JSON, name)
		if !reflect.DeepEqual(n.Values, []string{want}) || n.Redacted {
			t.Errorf("%s: %+v", name, n)
		}
	}
	for _, name := range []string{"name", "sessionid"} {
		n := mustJSONByName(t, u.JSON, name)
		if !n.Redacted || len(n.Values) != 0 {
			t.Errorf("%s should be redacted: %+v", name, n)
		}
	}
	// An empty string scalar is not marked redacted.
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte(`{"data":""}`), "application/json", 400, false)
	if n := mustJSONByName(t, u.JSON, "data"); n.Redacted || len(n.Values) != 0 || n.Kind != "string" {
		t.Fatalf("empty scalar: %+v", n)
	}

	// Arrays count every element and sample the first only.
	body := []byte(`{"measuregrps":[{"type":1,"value":80},{"type":9,"value":90}]}`)
	u, _, _ = Observe("POST", "/v2/unknown", "", body, "application/json", 400, false)
	root := mustJSONByName(t, u.JSON, "measuregrps")
	if root.Kind != "array" || root.Count != 2 || len(root.Fields) != 1 {
		t.Fatalf("array root: %+v", root)
	}
	if root.Fields[0].Name != "[]" || root.Fields[0].Kind != "object" {
		t.Fatalf("array sample: %+v", root.Fields[0])
	}
	encoded, _ := json.Marshal(u)
	if bytes.Contains(encoded, []byte(`"9"`)) || bytes.Contains(encoded, []byte("90")) {
		t.Fatalf("second array element leaked: %s", encoded)
	}
	if n := mustJSONByName(t, root.Fields[0].Fields, "type"); !reflect.DeepEqual(n.Values, []string{"1"}) {
		t.Fatalf("array sample type: %+v", n)
	}

	// Empty object and array roots are valid and not truncated.
	for _, c := range []struct {
		body string
		kind string
	}{
		{`{"data":{}}`, "object"}, {`{"data":[]}`, "array"},
	} {
		u, _, _ = Observe("POST", "/v2/unknown", "", []byte(c.body), "application/json", 400, false)
		n := mustJSONByName(t, u.JSON, "data")
		if n.Kind != c.kind || len(n.Fields) != 0 || u.Truncated || u.Malformed {
			t.Errorf("%s: %+v truncated=%v malformed=%v", c.body, n, u.Truncated, u.Malformed)
		}
	}
}

func TestJSONDepthNodeAndArrayCountCaps(t *testing.T) {
	// A scalar at depth 6 is accepted.
	v := "1"
	for i := 0; i < 5; i++ {
		v = `{"a":` + v + `}`
	}
	u, _, _ := Observe("POST", "/v2/unknown", "", []byte(v), "application/json", 400, false)
	if u.Truncated || maxJSONDepth(u.JSON, 1) != 6 {
		t.Fatalf("depth 6: truncated=%v depth=%d", u.Truncated, maxJSONDepth(u.JSON, 1))
	}
	// Descending beyond depth 6 is truncated without children.
	v = "1"
	for i := 0; i < 8; i++ {
		v = `{"a":` + v + `}`
	}
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte(v), "application/json", 400, false)
	if !u.Truncated || maxJSONDepth(u.JSON, 1) != 6 {
		t.Fatalf("deep object: truncated=%v depth=%d", u.Truncated, maxJSONDepth(u.JSON, 1))
	}
	// An array at depth 6 with elements is truncated too.
	v = "[1]"
	for i := 0; i < 5; i++ {
		v = `{"a":` + v + `}`
	}
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte(v), "application/json", 400, false)
	if !u.Truncated {
		t.Fatal("deep array was not truncated")
	}

	// Node cap: a wide object materializes at most 64 nodes.
	var b strings.Builder
	b.WriteByte('{')
	for i := 0; i < 100; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"k%03d":1`, i)
	}
	b.WriteByte('}')
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte(b.String()), "application/json", 400, false)
	if !u.Truncated || countJSONNodes(u.JSON) > maxObservedJSONNode || len(u.JSON) != 1 {
		t.Fatalf("node cap: truncated=%v nodes=%d", u.Truncated, countJSONNodes(u.JSON))
	}
	if len(u.JSON[0].Fields) == 0 || len(u.JSON[0].Fields) > maxObservedJSONNode-1 {
		t.Fatalf("root children: %d", len(u.JSON[0].Fields))
	}

	// Multiple form JSON roots stop at the node budget.
	b.Reset()
	b.WriteString("action=bad")
	for i := 0; i < 70; i++ {
		b.WriteString("&measuregrps=[]")
	}
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte(b.String()), "", 400, false)
	if !u.Truncated || len(u.JSON) == 0 || len(u.JSON) >= 70 || countJSONNodes(u.JSON) > maxObservedJSONNode {
		t.Fatalf("root node cap: truncated=%v roots=%d nodes=%d", u.Truncated, len(u.JSON), countJSONNodes(u.JSON))
	}

	// Array count is capped and the value is long enough to be real.
	var arr strings.Builder
	arr.WriteByte('[')
	for i := 0; i < maxObservedCount+10; i++ {
		if i > 0 {
			arr.WriteByte(',')
		}
		arr.WriteByte('0')
	}
	arr.WriteByte(']')
	u, _, _ = Observe("POST", "/v2/unknown", "", []byte("action=bad&measuregrps="+arr.String()), "", 400, false)
	if !u.Truncated || len(u.JSON) != 1 || u.JSON[0].Count != maxObservedCount {
		t.Fatalf("array count cap: truncated=%v json=%+v", u.Truncated, u.JSON)
	}
}

func TestDetailBudgetIsEnforcedAndMarkedTruncated(t *testing.T) {
	keys := []string{
		"action", "appname", "applver", "apppfm", "mfgid", "currentfw", "batterylvl",
		"hashmethod", "devtype", "category", "type", "epoch", "unit", "position",
		"feature_mask", "httpslink", "withaccids", "trigger", "enrich", "trademark",
		"network", "duration", "wstarget", "zreboot",
	}
	full := strings.Repeat("x", maxObservedValue)
	var form strings.Builder
	for _, key := range keys {
		for i := 0; i < maxObservedValues; i++ {
			if form.Len() > 0 {
				form.WriteByte('&')
			}
			form.WriteString(key + "=" + full)
		}
	}
	u, _, ok := Observe("POST", "/v2/unknown", "", []byte(form.String()), "", 400, false)
	if !ok || !u.Truncated {
		t.Fatalf("form detail: ok=%v truncated=%v", ok, u.Truncated)
	}
	encoded, _ := json.Marshal(u)
	if len(encoded) > maxObservedDetail {
		t.Fatalf("form detail size %d > %d", len(encoded), maxObservedDetail)
	}
	if len(u.Form) == 0 {
		t.Fatal("some form fields should remain")
	}

	// The same bulk in the query exercises the query trimming branch.
	u, _, ok = Observe("POST", "/v2/unknown", form.String(), nil, "", 400, false)
	if !ok || !u.Truncated {
		t.Fatalf("query detail: ok=%v truncated=%v", ok, u.Truncated)
	}
	encoded, _ = json.Marshal(u)
	if len(encoded) > maxObservedDetail || len(u.Query) == 0 {
		t.Fatalf("query detail size=%d fields=%d", len(encoded), len(u.Query))
	}

	// A large object JSON tree is trimmed node by node, keeping type structure.
	var obj strings.Builder
	obj.WriteByte('{')
	for i := 0; i < 70; i++ {
		if i > 0 {
			obj.WriteByte(',')
		}
		fmt.Fprintf(&obj, `"k%03d%s":1`, i, strings.Repeat("z", 50))
	}
	obj.WriteByte('}')
	u, _, ok = Observe("POST", "/v2/unknown", "", []byte("action=bad&measuregrps="+obj.String()), "", 400, false)
	if !ok || !u.Truncated {
		t.Fatalf("json detail: ok=%v truncated=%v", ok, u.Truncated)
	}
	encoded, _ = json.Marshal(u)
	if len(encoded) > maxObservedDetail {
		t.Fatalf("json detail size %d > %d", len(encoded), maxObservedDetail)
	}
	if len(u.JSON) != 1 || len(u.JSON[0].Fields) == 0 || len(u.JSON[0].Fields) >= 63 {
		t.Fatalf("json should be trimmed but not emptied: %+v", u.JSON)
	}

	// Scalar roots at the top level are trimmed by dropping whole roots.
	var scalars strings.Builder
	scalars.WriteString("action=bad")
	for i := 0; i < 60; i++ {
		scalars.WriteString("&measuregrps=true")
	}
	u, _, ok = Observe("POST", "/v2/unknown", "", []byte(scalars.String()), "", 400, false)
	if !ok || !u.Truncated {
		t.Fatalf("scalar roots: ok=%v truncated=%v", ok, u.Truncated)
	}
	encoded, _ = json.Marshal(u)
	if len(encoded) > maxObservedDetail || len(u.JSON) == 0 || len(u.JSON) >= 60 {
		t.Fatalf("scalar root trim: size=%d roots=%d", len(encoded), len(u.JSON))
	}
}

func TestControlCharactersAndInvalidUTF8AreSanitized(t *testing.T) {
	path := "/v2/a\x00b\xff"
	query := "action=%00b%FFad%0A&type=kg%00g&appname=W%FFB"
	body := []byte("applver=1%002&foo=se%00cret")
	u, _, ok := Observe("POST", path, query, body, "", 400, false)
	if !ok || u.Reason != reasonUnknownPath {
		t.Fatalf("ok=%v u=%+v", ok, u)
	}
	if u.Path != "/v2/ab\uFFFD" {
		t.Fatalf("path %q", u.Path)
	}
	if u.Action != "b\uFFFDad" {
		t.Fatalf("action %q", u.Action)
	}
	if f := mustField(t, u.Query, "type"); !reflect.DeepEqual(f.Values, []string{"kgg"}) {
		t.Fatalf("type %+v", f)
	}
	if f := mustField(t, u.Query, "appname"); !reflect.DeepEqual(f.Values, []string{"W\uFFFDB"}) || f.Redacted {
		t.Fatalf("appname %+v", f)
	}
	if u.Claims.Model != "W\uFFFDB" {
		t.Fatalf("claims %q", u.Claims.Model)
	}
	if f := mustField(t, u.Form, "applver"); !reflect.DeepEqual(f.Values, []string{"12"}) {
		t.Fatalf("applver %+v", f)
	}
	if f := mustField(t, u.Form, "foo"); !f.Redacted || len(f.Values) != 0 {
		t.Fatalf("foo %+v", f)
	}

	// Wrong method with control characters is cleaned in the record.
	u, _, ok = Observe("GET\x00", "/once", "", nil, "", 404, false)
	if !ok || u.Reason != reasonWrongMethod || u.Method != "GET" {
		t.Fatalf("method cleaning: %+v ok=%v", u, ok)
	}

	// cleanText handles invalid bytes, valid replacement runes, controls and the cap.
	if got, cut := cleanText("a\xff\x00b", 10); got != "a\uFFFDb" || cut {
		t.Fatalf("invalid utf8: %q cut=%v", got, cut)
	}
	if got, cut := cleanText("a\uFFFDb", 10); got != "a\uFFFDb" || cut {
		t.Fatalf("valid replacement: %q cut=%v", got, cut)
	}
	if got, cut := cleanText("ab\x00", 10); got != "ab" || cut {
		t.Fatalf("trailing control: %q cut=%v", got, cut)
	}
	if got, cut := cleanText("abcdef", 3); got != "abc" || !cut {
		t.Fatalf("truncate: %q cut=%v", got, cut)
	}
	if got, cut := cleanText("abc\x00def", 3); got != "abc" || !cut {
		t.Fatalf("truncate after control: %q cut=%v", got, cut)
	}
	if got, cut := cleanText("", 3); got != "" || cut {
		t.Fatalf("empty: %q cut=%v", got, cut)
	}
}

func TestEncodeAndDecodeRoundTripAndDeterminism(t *testing.T) {
	body := []byte(`action=bad&appname=WBS13&type=1&type=2&data={"type":1,"value":80}&measuregrps=[{"type":1,"unit":"kg"}]`)
	u, _, ok := Observe("POST", "/v2/unknown", "currentfw=FW1", body, "", 400, true)
	if !ok {
		t.Fatal("not observed")
	}
	enc1, err := EncodeUnsupportedRequest(u)
	if err != nil {
		t.Fatal(err)
	}
	enc2, err := EncodeUnsupportedRequest(u)
	if err != nil || !bytes.Equal(enc1, enc2) {
		t.Fatalf("not deterministic: %v", err)
	}
	if len(enc1) > maxDecodeBytes {
		t.Fatalf("encoded too large: %d", len(enc1))
	}
	dec, err := DecodeUnsupportedRequest(enc1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(dec, u) {
		t.Fatalf("roundtrip mismatch:\n got %+v\nwant %+v", dec, u)
	}
	// Encode applies redaction to a record built by hand.
	raw := UnsupportedRequest{
		Query: []ObservedField{{Name: "sessionid", Values: []string{"hand-secret"}}, {Name: "appname", Values: []string{"WBS13"}}},
		Path:  strings.Repeat("p", 300),
	}
	enc, err := EncodeUnsupportedRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(enc, []byte("hand-secret")) {
		t.Fatal("Encode left a sensitive value")
	}
	dec, err = DecodeUnsupportedRequest(enc)
	if err != nil || !dec.Truncated || len(dec.Path) != 256 {
		t.Fatalf("Encode sanitization: %+v err=%v", dec, err)
	}
}

func TestDecodeRejectsOversizedAndMalformedInput(t *testing.T) {
	base := []byte(`{"method":"POST","path":"/v2/x"}`)
	padded := append(bytes.Repeat([]byte(" "), maxDecodeBytes-len(base)), base...)
	if len(padded) != maxDecodeBytes {
		t.Fatal("bad padding")
	}
	if _, err := DecodeUnsupportedRequest(padded); err != nil {
		t.Fatalf("16 KiB input should be accepted: %v", err)
	}
	over := append([]byte(" "), padded...)
	if _, err := DecodeUnsupportedRequest(over); err != errUnsupportedTooLarge {
		t.Fatalf("oversized input error: %v", err)
	}
	for _, raw := range []string{"", "{", "{} {}", `{"status":"x"}`, `{"path":`} {
		if _, err := DecodeUnsupportedRequest([]byte(raw)); err == nil {
			t.Errorf("%q accepted", raw)
		}
	}
	if _, err := DecodeUnsupportedRequest([]byte("null")); err != nil {
		// null decodes to a zero record; it is safe either way, and this documents the choice.
		t.Fatalf("null: %v", err)
	}
}

func TestDecodeReboundsScalarsFieldsAndCounts(t *testing.T) {
	raw := UnsupportedRequest{
		Method:    strings.Repeat("m", 100),
		Path:      strings.Repeat("p", 300),
		Action:    strings.Repeat("a", 100),
		Endpoint:  strings.Repeat("e", 100),
		Reason:    strings.Repeat("r", 100),
		Status:    418,
		Transport: strings.Repeat("t", 100),
		Size:      -5,
		Claims:    Claims{Model: strings.Repeat("c", 100), Firmware: strings.Repeat("d", 100)},
		Query:     make([]ObservedField, 0, 66),
	}
	for i := 0; i < 66; i++ {
		raw.Query = append(raw.Query, ObservedField{Name: fmt.Sprintf("q%02d", i), Count: -1, Values: []string{""}})
	}
	raw.Query[0] = ObservedField{
		Name:   strings.Repeat("n", 100),
		Kind:   strings.Repeat("k", 100),
		Count:  2000,
		Values: []string{"secret", "two"},
	}
	raw.Query[1] = ObservedField{Name: "sessionid", Kind: "string", Count: 1, Values: []string{"decode-secret"}}
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	u, err := DecodeUnsupportedRequest(data)
	if err != nil {
		t.Fatal(err)
	}
	if !u.Truncated || u.Status != 418 {
		t.Fatalf("flags/status: truncated=%v status=%d", u.Truncated, u.Status)
	}
	if len(u.Method) != maxObservedMethod || len(u.Path) != maxObservedPathLen || len(u.Action) != maxObservedAction ||
		len(u.Endpoint) != maxObservedName || len(u.Reason) != maxObservedName || len(u.Transport) != maxObservedTrans ||
		len(u.Claims.Model) != maxObservedValue || len(u.Claims.Firmware) != maxObservedValue {
		t.Fatalf("scalar bounds: %+v", u)
	}
	for _, status := range []int{-1, 1000} {
		bad, err := DecodeUnsupportedRequest([]byte(fmt.Sprintf(`{"status":%d}`, status)))
		if err != nil || bad.Status != 0 || !bad.Truncated {
			t.Fatalf("status %d not bounded: %+v err=%v", status, bad, err)
		}
	}
	if u.Size != 0 {
		t.Fatalf("negative size not clamped: %d", u.Size)
	}
	if len(u.Query) > maxObservedFields || len(u.Query) < 2 {
		t.Fatalf("query fields: %d", len(u.Query))
	}
	if u.Query[0].Name != strings.Repeat("n", maxObservedName) || u.Query[0].Kind != strings.Repeat("k", maxObservedName) ||
		u.Query[0].Count != maxObservedCount || len(u.Query[0].Values) != 0 || !u.Query[0].Redacted {
		t.Fatalf("query[0]: %+v", u.Query[0])
	}
	if u.Query[1].Redacted != true || len(u.Query[1].Values) != 0 {
		t.Fatalf("decoded sessionid leaked: %+v", u.Query[1])
	}
	for i := 2; i < len(u.Query); i++ {
		if u.Query[i].Count != 0 || u.Query[i].Redacted {
			t.Fatalf("query[%d] negative count/empty value: %+v", i, u.Query[i])
		}
	}
	// Form fields are clamped with the same rules.
	rawForm := UnsupportedRequest{Form: []ObservedField{{
		Name:   "type",
		Kind:   "string",
		Count:  9999,
		Values: []string{strings.Repeat("x", 80), "b", "c", "d", "e"},
	}}}
	data, _ = json.Marshal(rawForm)
	u, err = DecodeUnsupportedRequest(data)
	if err != nil {
		t.Fatal(err)
	}
	f := mustField(t, u.Form, "type")
	if !u.Truncated || f.Count != maxObservedCount || len(f.Values) != maxObservedValues ||
		len(f.Values[0]) != maxObservedValue || f.Values[0] != strings.Repeat("x", maxObservedValue) {
		t.Fatalf("form field clamping: %+v truncated=%v", f, u.Truncated)
	}

	// A huge size is clamped to MaxBody.
	raw = UnsupportedRequest{Size: MaxBody + 100}
	data, _ = json.Marshal(raw)
	u, err = DecodeUnsupportedRequest(data)
	if err != nil || u.Size != MaxBody || !u.Truncated {
		t.Fatalf("size clamp: %+v err=%v", u, err)
	}
}

func TestDecodeReboundsJSONAndRedaction(t *testing.T) {
	deep := ObservedJSON{Name: "root", Kind: "object"}
	cur := &deep
	for i := 0; i < 8; i++ {
		cur.Fields = []ObservedJSON{{Name: fmt.Sprintf("d%d", i), Kind: "object"}}
		cur = &cur.Fields[0]
	}
	raw := UnsupportedRequest{
		JSON: []ObservedJSON{
			{
				Name:   strings.Repeat("n", 70),
				Kind:   "weird",
				Count:  -2,
				Values: []string{"oops"},
				Fields: []ObservedJSON{
					{Name: "type", Kind: "string", Count: 1, Values: []string{strings.Repeat("q", 80), "b", "c", "d", "e"}},
					{Name: "value", Kind: "number", Values: []string{"80"}},
					{Name: "empty", Kind: "string", Values: []string{""}},
				},
			},
			{Name: "arr", Kind: "array", Count: 99999, Fields: []ObservedJSON{{Name: "[]", Kind: "number", Values: []string{"1"}}, {Name: "[]", Kind: "number", Values: []string{"2"}}}},
			{Name: "bad", Kind: strings.Repeat("k", 70), Fields: []ObservedJSON{{Name: "x", Kind: "null"}}},
			{Name: "sess", Kind: "string", Values: []string{"json-decode-secret"}},
			deep,
		},
	}
	// Sessionid naming is what redacts the JSON scalar value.
	raw.JSON = append(raw.JSON, ObservedJSON{Name: "sessionid", Kind: "string", Values: []string{"json-session-secret"}})
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > maxDecodeBytes {
		t.Fatalf("test input too big: %d", len(data))
	}
	u, err := DecodeUnsupportedRequest(data)
	if err != nil {
		t.Fatal(err)
	}
	if !u.Truncated || len(u.JSON) == 0 {
		t.Fatalf("json bounds: truncated=%v json=%+v", u.Truncated, u.JSON)
	}
	if maxJSONDepth(u.JSON, 1) > maxObservedJSONDeep {
		t.Fatalf("depth not clamped: %d", maxJSONDepth(u.JSON, 1))
	}
	root := u.JSON[0]
	if root.Name != strings.Repeat("n", maxObservedName) || root.Kind != "unknown" || root.Count != 0 ||
		len(root.Values) != 0 || !root.Redacted || len(root.Fields) != 3 {
		t.Fatalf("root clamping: %+v", root)
	}
	typeNode := mustJSONByName(t, root.Fields, "type")
	if len(typeNode.Values) != maxObservedValues || typeNode.Values[0] != strings.Repeat("q", maxObservedValue) {
		t.Fatalf("type values: %+v", typeNode)
	}
	valueNode := mustJSONByName(t, root.Fields, "value")
	if !valueNode.Redacted || len(valueNode.Values) != 0 {
		t.Fatalf("value node: %+v", valueNode)
	}
	emptyNode := mustJSONByName(t, root.Fields, "empty")
	if emptyNode.Redacted || len(emptyNode.Values) != 0 {
		t.Fatalf("empty node: %+v", emptyNode)
	}
	arr := mustJSONByName(t, u.JSON, "arr")
	if arr.Count != maxObservedCount || len(arr.Fields) != 1 {
		t.Fatalf("array clamping: %+v", arr)
	}
	sess := mustJSONByName(t, u.JSON, "sessionid")
	if !sess.Redacted || len(sess.Values) != 0 {
		t.Fatalf("json sessionid: %+v", sess)
	}
	encoded, _ := json.Marshal(u)
	if bytes.Contains(encoded, []byte("json-session-secret")) || bytes.Contains(encoded, []byte("json-decode-secret")) {
		t.Fatalf("decoded JSON leaked secret: %s", encoded)
	}
	// Non-scalar with empty Values is not marked redacted or truncated by values.
	raw = UnsupportedRequest{JSON: []ObservedJSON{{Name: "obj", Kind: "object", Fields: []ObservedJSON{{Name: "type", Kind: "string", Values: []string{"1"}}}}}}
	data, _ = json.Marshal(raw)
	u, err = DecodeUnsupportedRequest(data)
	if err != nil || u.Truncated || len(u.JSON) != 1 || len(u.JSON[0].Fields) != 1 {
		t.Fatalf("plain object: %+v err=%v", u, err)
	}
	// Non-scalar Values are dropped and marked redacted/truncated.
	raw = UnsupportedRequest{JSON: []ObservedJSON{{Name: "obj", Kind: "object", Values: []string{"x", ""}}}}
	data, _ = json.Marshal(raw)
	u, err = DecodeUnsupportedRequest(data)
	if err != nil || !u.Truncated || !u.JSON[0].Redacted || len(u.JSON[0].Values) != 0 {
		t.Fatalf("object values: %+v err=%v", u, err)
	}
}

func TestDecodeClampsJSONNodeCountAndDetail(t *testing.T) {
	fields := make([]ObservedJSON, 0, 80)
	for i := 0; i < 80; i++ {
		fields = append(fields, ObservedJSON{Name: fmt.Sprintf("f%03d%s", i, strings.Repeat("z", 40)), Kind: "string", Values: []string{strings.Repeat("v", 50)}})
	}
	raw := UnsupportedRequest{JSON: []ObservedJSON{{Name: "root", Kind: "object", Fields: fields}}}
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > maxDecodeBytes {
		t.Fatalf("test input too big: %d", len(data))
	}
	u, err := DecodeUnsupportedRequest(data)
	if err != nil {
		t.Fatal(err)
	}
	if !u.Truncated || len(u.JSON) != 1 || len(u.JSON[0].Fields) > maxObservedJSONNode-1 {
		t.Fatalf("node count: truncated=%v children=%d", u.Truncated, len(u.JSON[0].Fields))
	}
	encoded, _ := json.Marshal(u)
	if len(encoded) > maxObservedDetail {
		t.Fatalf("detail size %d > %d", len(encoded), maxObservedDetail)
	}
}

func FuzzObserveUnsupportedRequests(f *testing.F) {
	f.Add("POST", "/once", "appname=WBS13", []byte("action=future"), "", 400, false)
	f.Add("GET", "/v2/screen", "action=getbydeviceid", []byte(nil), "", 404, true)
	f.Add("POST", "/v2/unknown", "", []byte(`{"measuregrps":[{"type":1,"value":80}]}`), "application/json", 400, false)
	f.Add("POST", "/scanner", "sessionid=abc", []byte("action=bad&foo=%FF"), "", 400, false)
	f.Fuzz(func(t *testing.T, method, path, query string, body []byte, contentType string, status int, secure bool) {
		u, sid, ok := Observe(method, path, query, body, contentType, status, secure)
		if !ok {
			if !reflect.DeepEqual(u, UnsupportedRequest{}) || sid != "" {
				t.Fatalf("implemented returned data: %+v sid=%q", u, sid)
			}
			return
		}
		u2, sid2, ok2 := Observe(method, path, query, body, contentType, status, secure)
		if !ok2 || sid != sid2 || !reflect.DeepEqual(u, u2) {
			t.Fatal("Observe is not deterministic")
		}
		encoded, err := json.Marshal(u)
		if err != nil || len(encoded) > maxObservedDetail {
			t.Fatalf("encoded len=%d err=%v", len(encoded), err)
		}
		if len(u.Method) > maxObservedMethod || len(u.Path) > maxObservedPathLen || len(u.Action) > maxObservedAction ||
			u.Status < 0 || u.Status > 999 ||
			len(u.Query) > maxObservedFields || len(u.Form) > maxObservedFields ||
			countJSONNodes(u.JSON) > maxObservedJSONNode {
			t.Fatalf("bounds exceeded: %+v", u)
		}
		for _, fields := range [][]ObservedField{u.Query, u.Form} {
			for _, field := range fields {
				if len(field.Name) > maxObservedName || len(field.Kind) > maxObservedName || len(field.Values) > maxObservedValues {
					t.Fatalf("field bounds exceeded: %+v", field)
				}
				for _, v := range field.Values {
					if len(v) > maxObservedValue {
						t.Fatalf("value too long: %q", v)
					}
				}
			}
		}
		reencoded, err := EncodeUnsupportedRequest(u)
		if err != nil {
			t.Fatal(err)
		}
		dec, err := DecodeUnsupportedRequest(reencoded)
		if err != nil || !reflect.DeepEqual(dec, u) {
			t.Fatalf("roundtrip mismatch err=%v", err)
		}
	})
}

func FuzzDecodeUnsupportedRequest(f *testing.F) {
	seed, _ := json.Marshal(ObservedFixtureForFuzz())
	f.Add(seed)
	f.Add([]byte(`{"path":"/v2/x","query":[{"name":"sessionid","values":["secret"]}]}`))
	f.Add([]byte(`{"json":[{"name":"type","kind":"string","values":["abc"]}]}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		u, err := DecodeUnsupportedRequest(data)
		if err != nil {
			if len(data) <= maxDecodeBytes && err == errUnsupportedTooLarge {
				t.Fatal("small input rejected as too large")
			}
			return
		}
		if len(data) > maxDecodeBytes {
			t.Fatal("oversized input accepted")
		}
		encoded, err := json.Marshal(u)
		if err != nil || len(encoded) > maxObservedDetail {
			t.Fatalf("decoded output len=%d err=%v", len(encoded), err)
		}
		reencoded, err := EncodeUnsupportedRequest(u)
		if err != nil {
			t.Fatal(err)
		}
		again, err := DecodeUnsupportedRequest(reencoded)
		if err != nil || !reflect.DeepEqual(again, u) {
			t.Fatalf("not idempotent: err=%v", err)
		}
	})
}

func ObservedFixtureForFuzz() UnsupportedRequest {
	return UnsupportedRequest{
		Method: "POST", Path: "/v2/future", Action: "future", Reason: reasonUnknownPath, Status: 404,
		Transport: "https", Size: 12, Claims: Claims{Model: "WBS13"},
		Query: []ObservedField{{Name: "appname", Kind: "string", Count: 1, Values: []string{"WBS13"}}},
		JSON:  []ObservedJSON{{Name: "data", Kind: "object", Fields: []ObservedJSON{{Name: "type", Kind: "number", Values: []string{"1"}}}}},
	}
}
