package bridgeproto

import (
	"encoding/json"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/upstream"
)

// schemaOf writes the hand-written rules of one command as YOW writes them.
func schemaOf(rules map[string]param) map[string]any {
	props, required := map[string]any{}, []any{}
	for _, name := range []string{"model", "durationSeconds", "approved", "label", "timeZone", "host", "transport", "ssid", "password",
		"utcSeconds", "goff", "dst", "ngoff", "artifactId", "sha256", "confirmation", "size", "filename", "transferId", "offset", "dataBase64", "operationId"} {
		p, ok := rules[name]
		if !ok {
			continue
		}
		s := map[string]any{}
		switch p.kind {
		case "true":
			s["const"] = true
		case "enum":
			e := []any{}
			for _, v := range p.enum {
				e = append(e, v)
			}
			s["enum"] = e
		default:
			s["type"] = p.kind
			if p.min != nil {
				s["minimum"] = float64(*p.min)
			}
			if p.max != nil {
				s["maximum"] = float64(*p.max)
			}
			if p.pattern != "" {
				s["pattern"] = p.pattern
			}
		}
		props[name] = s
		if p.required {
			required = append(required, name)
		}
	}
	return map[string]any{"type": "object", "additionalProperties": false, "properties": props, "required": required}
}

// normal sorts the required list, whose order means nothing.
func normal(v any) string {
	m := v.(map[string]any)
	set := map[string]bool{}
	for _, r := range m["required"].([]any) {
		set[r.(string)] = true
	}
	m["required"] = set
	return string(marshal(m))
}

func TestTheValidatorIsYOWsSchema(t *testing.T) {
	var list map[string]any
	if err := json.Unmarshal(upstream.Commands(), &list); err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties map[string]struct {
			Enum    []string `json:"enum"`
			Pattern string   `json:"pattern"`
			Const   any      `json:"const"`
		} `json:"properties"`
		Required []string `json:"required"`
		AllOf    []struct {
			If struct {
				Properties struct {
					Name struct {
						Const string `json:"const"`
					} `json:"name"`
				} `json:"properties"`
			} `json:"if"`
			Then struct {
				Properties struct {
					Parameters map[string]any `json:"parameters"`
				} `json:"properties"`
			} `json:"then"`
		} `json:"allOf"`
	}
	if err := json.Unmarshal(upstream.CommandSchema(), &schema); err != nil {
		t.Fatal(err)
	}
	names := Commands()
	if len(names) != len(list) || len(schema.AllOf) != len(list) || len(schema.Properties["name"].Enum) != len(list) {
		t.Fatalf("%d commands, upstream %d", len(names), len(list))
	}
	for _, name := range names {
		if list[name] == nil || !IsCommand(name) {
			t.Fatalf("%s is not YOW's", name)
		}
		if got, want := normal(schemaOf(commands[name])), normal(list[name]); got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
	}
	for _, rule := range schema.AllOf {
		name := rule.If.Properties.Name.Const
		if got, want := normal(schemaOf(commands[name])), normal(rule.Then.Properties.Parameters); got != want {
			t.Errorf("schema of %s:\n got %s\nwant %s", name, got, want)
		}
	}
	p := schema.Properties
	if p["protocol"].Const != Protocol || p["version"].Const != float64(Version) || p["kind"].Const != KindCommand || p["id"].Pattern != idRE.String() {
		t.Error("the envelope differs from the schema")
	}
	want := []string{"protocol", "version", "kind", "id", "operationId", "name", "parameters"}
	if !reflect.DeepEqual(schema.Required, want) || len(p) != 10 {
		t.Errorf("envelope members: %v %d", schema.Required, len(p))
	}
}

func TestParameterRulesRefuse(t *testing.T) {
	ok := map[string]string{
		CmdDescribe: `{}`, CmdScanStart: `{"model":"WBS13","durationSeconds":60}`, CmdEnroll: `{"approved":true}`,
		CmdArtifactDiscard: `{}`, CmdFirmwareInstall: `{"artifactId":"a","sha256":"` + strings.Repeat("a", 64) + `","confirmation":"FLASH UNKNOWN"}`,
		CmdSetTime:          `{"utcSeconds":1766000000,"goff":-3600,"dst":0,"ngoff":0}`,
		CmdFirmwareGenerate: `{"model":"WBS13","recipe":"1311/yow103"}`,
	}
	for name, p := range ok {
		if err := ValidateParameters(name, []byte(p)); err != nil {
			t.Errorf("%s %s: %v", name, p, err)
		}
	}
	bad := [][2]string{
		{"device.fly", `{}`}, {CmdDescribe, `[]`}, {CmdDescribe, `null`}, {CmdDescribe, `{"x":1}`}, {CmdScanStart, `{}`},
		{CmdScanStart, `{"model":"WBS99"}`}, {CmdScanStart, `{"model":1}`}, {CmdScanStart, `{"model":"WBS13","durationSeconds":0}`},
		{CmdScanStart, `{"model":"WBS13","durationSeconds":61}`}, {CmdScanStart, `{"model":"WBS13","durationSeconds":1.5}`},
		{CmdEnroll, `{"approved":false}`}, {CmdEnroll, `{"approved":true,"label":null}`},
		{CmdFirmwareInstall, `{"artifactId":"a","sha256":"xx","confirmation":"FLASH"}`},
		{CmdFirmwareInstall, `{"artifactId":"a","sha256":"` + strings.Repeat("a", 64) + `","confirmation":"flash"}`},
		{CmdFirmwareGenerate, `{"model":"WBS13","recipe":1}`}, {CmdFirmwareGenerate, `{"model":"WBS13","recipe":"yow103"}`},
		{CmdFirmwareGenerate, `{"model":"WBS13","recipe":"0/yow103"}`}, {CmdFirmwareGenerate, `{"model":"WBS13","recipe":"1311/Bad"}`},
		{CmdFirmwareGenerate, `{"model":"WBS13","recipe":""}`}, {CmdProbe, `{"recipe":"1311/yow103"}`},
	}
	for _, c := range bad {
		if err := ValidateParameters(c[0], []byte(c[1])); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s %s: %v", c[0], c[1], err)
		}
	}
}

// DexaFix's recipe parameter is optional on firmware.generate and stays apart from YOW's table.
func TestTheRecipeParameterOfFirmwareGenerateIsDexaFixes(t *testing.T) {
	if _, ok := commands[CmdFirmwareGenerate]["recipe"]; ok {
		t.Error("YOW's table holds DexaFix's recipe")
	}
	for _, raw := range []string{`{"model":"WBS13"}`, `{"model":"WBS13","recipe":"1181/my-logo"}`,
		`{"model":"WBS08"}`, `{"model":"WBS08","recipe":"3201/df1"}`} {
		if err := ValidateParameters(CmdFirmwareGenerate, []byte(raw)); err != nil {
			t.Error(raw, err)
		}
	}
	if err := ValidateParameters(CmdArtifactBegin, []byte(`{"model":"WBS08","size":1000,"sha256":"`+strings.Repeat("a", 64)+`","filename":"firmware.bin"}`)); err != nil {
		t.Error("artifact.begin of a Body Scan:", err)
	}
	c, err := ParseBrowserCommand([]byte(`{"id":"c1","operationId":"o1","name":"firmware.generate","parameters":{"model":"WBS13","recipe":"1311/yow103"}}`))
	if err != nil || !strings.Contains(string(c.Parameters), `"recipe":"1311/yow103"`) {
		t.Fatal(c, err)
	}
	for _, raw := range []string{`{"id":"c1","operationId":"o1","name":"device.probe","parameters":{"recipe":"1311/yow103"}}`,
		`{"id":"c1","operationId":"o1","name":"firmware.generate","parameters":{"model":"WBS13","recipe":"x"}}`} {
		if _, err := ParseBrowserCommand([]byte(raw)); !errors.Is(err, ErrInvalid) {
			t.Error(raw, err)
		}
	}
}

func TestPrivateReplies(t *testing.T) {
	n := 0
	for _, name := range Commands() {
		if Private(name) {
			n++
		}
	}
	if n != 4 || !Private(CmdEnroll) || Private(CmdProbe) {
		t.Fatal(n)
	}
}

func TestCommandEnvelopes(t *testing.T) {
	full := `{"protocol":"yow.bridge","version":1,"kind":"command","id":"c1","operationId":"o1","name":"device.set_time","parameters":{"utcSeconds":9007199254740993,"goff":0,"dst":0,"ngoff":0},"deviceId":"d","connectionGeneration":2,"replyTo":"ui"}`
	c, err := ParseCommand([]byte(full))
	if err != nil {
		t.Fatal(err)
	}
	if *c.DeviceID != "d" || *c.ConnectionGeneration != 2 || c.ReplyTo != "ui" || !strings.Contains(string(c.Parameters), "9007199254740993") {
		t.Fatalf("%+v", c)
	}
	again, err := ParseCommand(c.Encode())
	if err != nil || again.Fingerprint() != c.Fingerprint() {
		t.Fatal(err)
	}
	again.ReplyTo = "other"
	if again.Fingerprint() == c.Fingerprint() {
		t.Fatal("same fingerprint")
	}
	b, err := ParseBrowserCommand([]byte(`{"kind":"command","id":"c1","operationId":"o1","name":"device.probe","parameters":{},"deviceId":null,"connectionGeneration":null}`))
	if err != nil || b.DeviceID != nil || b.ConnectionGeneration != nil || strings.Contains(string(b.Encode()), "deviceId") {
		t.Fatal(b, err)
	}
	head := `{"id":"c1","operationId":"o1","name":"device.probe","parameters":{}`
	browser := map[string]error{
		`[1]`: ErrNotJSON, head + `,"protocol":"yow.bridge"}`: ErrInvalid, head + `,"version":1}`: ErrInvalid,
		head + `,"kind":"ping"}`: ErrUnknownKind, head + `,"extra":1}`: ErrInvalid, head + `,"deviceId":1}`: ErrInvalid,
		head + `,"connectionGeneration":"1"}`: ErrInvalid, head + `,"replyTo":1}`: ErrInvalid,
		`{"id":"c 1","operationId":"o1","name":"device.probe","parameters":{}}`: ErrInvalid,
		`{"id":"c1","operationId":1,"name":"device.probe","parameters":{}}`:     ErrInvalid,
		`{"id":"c1","operationId":"o1","name":"device.probe"}`:                  ErrInvalid,
	}
	for raw, want := range browser {
		if _, err := ParseBrowserCommand([]byte(raw)); !errors.Is(err, want) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	for raw, want := range map[string]error{
		`x`: ErrNotJSON, `{"protocol":"other","version":1}`: ErrProtocol, `{"protocol":"yow.bridge","version":2}`: ErrProtocol,
		`{"protocol":"yow.bridge","version":1,"kind":"result"}`: ErrUnknownKind,
	} {
		if _, err := ParseCommand([]byte(raw)); !errors.Is(err, want) {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestLimits(t *testing.T) {
	deep := `{"a":` + strings.Repeat("[", MaxDepth) + strings.Repeat("]", MaxDepth) + `}`
	quoted := `{"a":"\"` + strings.Repeat("[", 2*MaxDepth) + `"}`
	for raw, want := range map[string]error{deep: ErrTooDeep, strings.Repeat(" ", MaxMessageBytes+1): ErrTooLarge} {
		if _, err := ParseEvent([]byte(raw)); !errors.Is(err, want) {
			t.Error(err)
		}
	}
	if _, err := decodeObject([]byte(quoted)); err != nil {
		t.Error("brackets in a string do not nest", err)
	}
}

func event(t *testing.T, members string) Event {
	t.Helper()
	e, err := ParseEvent([]byte(`{"protocol":"yow.bridge","version":1,` + members + `}`))
	if err != nil {
		t.Fatal(members, err)
	}
	return e
}

const ids = `"id":"c1","operationId":"o1",`

const secret = "0123456789abcdef"

func record(extra string) string {
	return `{"format":"YOW-BLE-device-v1","model":"WBS13","name":"Body Smart","mac":"02:00:00:00:00:01","session_secret":"` + secret +
		`","hardware_version":16777215,"bootloader_version":2,"firmware_version":103,"rescue_version":1,"captured_at":1766000000,` +
		`"wifi_ssid":"home","owner_host":null,"owner_transport":null,"probe_identifier":"` + secret + `"` + extra + `}`
}

func TestEventsAreChecked(t *testing.T) {
	head := `{"protocol":"yow.bridge","version":1,`
	for raw, want := range map[string]error{
		`1`: ErrNotJSON, `{"protocol":"yow.bridge","version":"1"}`: ErrProtocol, head + `"kind":"gossip"}`: ErrUnknownKind,
		head + `"kind":"command"}`: ErrUnknownKind, head + `"kind":"hello"}`: ErrInvalid, head + `"kind":"result","result":{}}`: ErrInvalid,
		head + `"kind":"result",` + ids + `"name":"device.fly","result":{}}`:  ErrInvalid,
		head + `"kind":"result",` + ids + `"name":"device.probe","result":1}`: ErrInvalid,
		head + `"kind":"error",` + ids + `"name":"device.probe"}`:             ErrInvalid,
	} {
		if _, err := ParseEvent([]byte(raw)); !errors.Is(err, want) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	e := event(t, `"kind":"ping"`)
	if _, ok := e.Browser(); ok || e.Final() {
		t.Fatal("ping is not relayed")
	}
	if p, err := ParseEvent(Pong()); !errors.Is(err, ErrUnknownKind) {
		t.Fatal(p, err) // a pong is for the bridge only
	}
}

func TestNoSecretReachesTheBrowser(t *testing.T) {
	const password = "hunter2hunter2"
	poison := `"secret":"` + secret + `","session_secret":"` + secret + `","password":"` + password + `","surprise":{"a":1}`
	identity := `{"model":"WBS13","mac":"02","supported":true,"capabilities":{"ota":true,"serverTransports":["http",{` + poison + `}],` + poison + `},` + poison + `}`
	snapshot := `{"state":"connected","models":["WBS13"],"device":` + identity + `,"candidates":[{"deviceId":"d","rssi":-40,` + poison + `},1],"artifacts":"none",` +
		`"activeOperation":{"operationId":"o","name":"device.enroll","state":"complete","result":{"device":` + record("") + `,` + poison + `}},` + poison + `}`
	enroll := `{"device":` + record("") + `,"timeZone":"Europe/Amsterdam","configuration":{"server":{"host":"h",` + poison + `},"wifi":{"ssid":"s",` + poison + `}},` + poison + `}`
	results := map[string]string{
		CmdDescribe: snapshot, CmdProbe: identity, CmdEnroll: enroll, CmdRevealSecret: `{` + poison + `}`,
		CmdOperationGet: `{"kind":"result",` + ids + `"name":"device.enroll","result":` + enroll + `,` + poison + `}`,
	}
	for _, name := range Commands() {
		if results[name] == "" {
			results[name] = `{` + poison + `}`
		}
	}
	for name, result := range results {
		b, ok := event(t, `"kind":"result",`+ids+`"name":"`+name+`","replyTo":"ui-7","deviceId":"d","connectionGeneration":3,"sequence":4,`+poison+`,"result":`+result).Browser()
		out := string(marshal(b))
		// The probe identity deliberately shows its secret during probe, so CmdProbe and the
		// snapshot device of CmdDescribe (which shares identityShape) pass it through; nothing
		// else may.
		if name == CmdProbe || name == CmdDescribe {
			if !ok || !strings.Contains(out, secret) {
				t.Errorf("%s: expected the probe secret to pass: %s", name, out)
			}
			continue
		}
		if !ok || strings.Contains(out, secret) || strings.Contains(out, password) || strings.Contains(out, "surprise") || strings.Contains(out, "ui-7") {
			t.Errorf("%s: %s", name, out)
		}
	}
	for kind, member := range map[string]string{"accepted": "progress", "progress": "progress", "candidate": "candidate", "error": "error"} {
		b, ok := event(t, `"kind":"`+kind+`",`+ids+`"name":"device.connect_wifi",`+poison+`,"`+member+`":{`+poison+`,"stage":"x","code":"C","message":"m","name":"device.probe","result":{`+poison+`}}`).Browser()
		out := string(marshal(b))
		// The progress of an operation is filtered by its inner command: a probe's result shows
		// its secret. Candidate and error do not.
		if kind == "accepted" || kind == "progress" {
			if !ok || !strings.Contains(out, secret) {
				t.Errorf("%s: expected the probe secret to pass: %s", kind, out)
			}
			continue
		}
		if !ok || strings.Contains(out, secret) || strings.Contains(out, password) {
			t.Errorf("%s: %s", kind, out)
		}
	}
	s, ok := event(t, `"kind":"hello","snapshot":`+snapshot).Snapshot()
	if !ok || strings.Contains(string(s), password) || !strings.Contains(string(s), `"serverTransports":["http"]`) {
		t.Fatal(string(s))
	}
}

func TestWhatPasses(t *testing.T) {
	long := strings.Repeat("é", 300)
	b, _ := event(t, `"kind":"error",`+ids+`"name":"device.probe","error":{"code":"TIMEOUT","message":"`+long+`","retryable":true}`).Browser()
	if string(b.Error) != `{"code":"TIMEOUT","message":"`+strings.Repeat("é", MaxErrorMessage)+`","retryable":true}` {
		t.Fatal(string(b.Error))
	}
	b, _ = event(t, `"kind":"error",`+ids+`"name":"device.probe","error":{"message":5}`).Browser()
	if string(b.Error) != `{}` {
		t.Fatal(string(b.Error))
	}
	// big numbers are not rounded, a nested operation.get is not followed
	b, _ = event(t, `"kind":"result",`+ids+`"name":"artifact.begin","result":{"nextOffset":9007199254740993,"transferId":null}`).Browser()
	if string(b.Result) != `{"nextOffset":9007199254740993,"transferId":null}` {
		t.Fatal(string(b.Result))
	}
	b, _ = event(t, `"kind":"result",`+ids+`"name":"operation.get","result":{"name":"operation.get","result":{"a":1}}`).Browser()
	if string(b.Result) != `{"name":"operation.get"}` {
		t.Fatal(string(b.Result))
	}
	if s := filtered([]byte(`1`), resultShape("device.fly")); s != nil {
		t.Fatal(string(s))
	}
	if s := filtered([]byte(``), scalar); s != nil {
		t.Fatal(string(s))
	}
	if s := filtered([]byte(`{"candidates":null}`), resultShape(CmdScanStart)); string(s) != `{}` {
		t.Fatal(string(s))
	}
}

func TestSnapshotsAndOperations(t *testing.T) {
	d := event(t, `"kind":"result",`+ids+`"name":"bridge.describe","result":{"state":"disconnected"}`)
	if s, ok := d.Snapshot(); !ok || string(s) != `{"state":"disconnected"}` || !d.Final() {
		t.Fatal(string(s))
	}
	if _, ok := event(t, `"kind":"result",`+ids+`"name":"device.probe","result":{}`).Snapshot(); ok {
		t.Fatal("probe is no snapshot")
	}
	if _, ok := event(t, `"kind":"snapshot","snapshot":{}`).Browser(); ok {
		t.Fatal("snapshots are not relayed as events")
	}
	for members, want := range map[string]string{
		`"kind":"accepted","progress":{"state":"running"}`:            `{"state":"running"}`,
		`"kind":"progress","progress":{"bytesDone":5}`:                `{"bytesDone":5}`,
		`"kind":"result","result":{"transferred":true,"x":1}`:         `{"name":"firmware.install","operationId":"o1","result":{"transferred":true},"state":"complete"}`,
		`"kind":"error","error":{"code":"X","password":"hunter2222"}`: `{"error":{"code":"X"},"name":"firmware.install","operationId":"o1","state":"failed"}`,
	} {
		op, ok := event(t, members+`,`+ids+`"name":"firmware.install"`).Operation()
		if !ok || string(op) != want {
			t.Errorf("%s: %s", members, op)
		}
	}
	for _, members := range []string{`"kind":"candidate","candidate":{},` + ids + `"name":"firmware.install"`, `"kind":"result","result":{},` + ids + `"name":"device.probe"`} {
		if _, ok := event(t, members).Operation(); ok {
			t.Error(members)
		}
	}
}

func TestTheEnrolmentAndSecretAreTakenFromTheBridge(t *testing.T) {
	now := time.Unix(1766000100, 0)
	enroll := `{"device":` + record("") + `,"timeZone":"Europe/Amsterdam"}`
	for _, e := range []Event{
		event(t, `"kind":"result",`+ids+`"name":"device.enroll","result":`+enroll),
		event(t, `"kind":"result",`+ids+`"name":"operation.get","result":{"kind":"result","name":"device.enroll","result":`+enroll+`}`),
	} {
		got, ok, err := e.Enrolment(now)
		if !ok || err != nil || got.Record.Secret != secret || got.Record.MAC != "020000000001" || got.TimeZone != "Europe/Amsterdam" || got.Record.WifiSSID != "home" {
			t.Fatal(got, ok, err)
		}
		if _, ok := e.Secret(); ok {
			t.Fatal("no reveal")
		}
	}
	got, ok, err := event(t, `"kind":"result",`+ids+`"name":"device.enroll","result":{"device":`+record("")+`}`).Enrolment(now)
	if !ok || err != nil || got.TimeZone != "" {
		t.Fatal(got, err)
	}
	for _, result := range []string{`{}`, `{"device":{"format":"x"}}`, `{"device":1,"timeZone":2}`} {
		if _, ok, err := event(t, `"kind":"result",`+ids+`"name":"device.enroll","result":`+result).Enrolment(now); !ok || err == nil {
			t.Error(result, err)
		}
	}
	for _, members := range []string{
		`"kind":"error",` + ids + `"name":"device.enroll","error":{}`,
		`"kind":"result",` + ids + `"name":"operation.get","result":{"kind":"error","name":"device.enroll"}`,
		`"kind":"result",` + ids + `"name":"operation.get","result":{"kind":1}`,
	} {
		if _, ok, err := event(t, members).Enrolment(now); ok || err != nil {
			t.Error(members)
		}
	}
	s, ok := event(t, `"kind":"result",`+ids+`"name":"device.reveal_secret","result":{"secret":"`+secret+`"}`).Secret()
	if !ok || s != secret {
		t.Fatal(s)
	}
	for _, result := range []string{`{"secret":""}`, `{"secret":1}`} {
		if _, ok := event(t, `"kind":"result",`+ids+`"name":"device.reveal_secret","result":`+result).Secret(); ok {
			t.Error(result)
		}
	}
}

func TestPairingMessages(t *testing.T) {
	token := NewToken()
	if !ValidToken(token) || token == NewToken() || len(Hash(token)) != 64 || Hash(token) == token {
		t.Fatal(token)
	}
	cred := DeriveCredential(token, "a1")
	if cred != Hash("yow-bridge-v1:"+token+":a1") || cred == DeriveCredential(token, "a2") {
		t.Fatal(cred)
	}
	r, err := ParseExchangeRequest([]byte(`{"token":"` + token + `","attemptId":"a1","extra":1}`))
	if err != nil || r.Token != token || r.AttemptID != "a1" {
		t.Fatal(r, err)
	}
	for _, raw := range []string{`x`, `{}`, `{"token":"` + token + `","attemptId":"a b"}`, strings.Repeat(" ", MaxExchangeBytes+1)} {
		if _, err := ParseExchangeRequest([]byte(raw)); !errors.Is(err, ErrInvalid) {
			t.Error(err)
		}
	}
	if got, ok := BearerCredential("Bearer " + cred); !ok || got != cred {
		t.Fatal(got)
	}
	for _, h := range []string{cred, "Bearer x", ""} {
		if _, ok := BearerCredential(h); ok {
			t.Error(h)
		}
	}
	if id, ok := RunID("run-1"); !ok || id != "run-1" {
		t.Fatal(id)
	}
	if _, ok := RunID(""); ok {
		t.Fatal("empty run")
	}
}

func TestTheProtocolPackageImportsOnlyPurePackages(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range strings.Fields(string(out)) {
		first, _, _ := strings.Cut(d, "/")
		switch {
		case !strings.Contains(first, "."):
		case strings.HasPrefix(d, "github.com/trueforge-org/dexafix/pkg/yow/"):
			rest := strings.TrimPrefix(d, "github.com/trueforge-org/dexafix/pkg/yow/")
			if rest != "profile" && rest != "upstream" && rest != "bridge/proto" {
				t.Error(d)
			}
		default:
			t.Error(d)
		}
	}
}

func TestAMessageOfTheBridgeRepeatsTheCommand(t *testing.T) {
	command := map[string]json.RawMessage{"id": json.RawMessage(`"c"`), "deviceId": json.RawMessage(`null`), "parameters": json.RawMessage(`{}`)}
	got := string(BridgeMessage(KindResult, command, map[string]any{"sequence": 3}))
	if want := `{"deviceId":null,"id":"c","kind":"result","protocol":"yow.bridge","sequence":3,"version":1}`; got != want {
		t.Fatal(got)
	}
	if got := string(BridgeMessage(KindPing, nil, nil)); got != `{"kind":"ping","protocol":"yow.bridge","version":1}` {
		t.Fatal(got)
	}
}
