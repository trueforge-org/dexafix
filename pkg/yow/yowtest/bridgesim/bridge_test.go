package bridgesim_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/upstream"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
)

func TestTheSimulatorKnowsEveryCommandOfTheContract(t *testing.T) {
	var list map[string]any
	if err := json.Unmarshal(upstream.Commands(), &list); err != nil {
		t.Fatal(err)
	}
	for _, name := range bridgesim.Commands {
		if list[name] == nil {
			t.Error(name)
		}
	}
	if len(list) != len(bridgesim.Commands) {
		t.Fatal(len(list), len(bridgesim.Commands))
	}
}

// deviceID is what a scan finds.
func (b *broker) scanAndConnect(wire string) {
	b.t.Helper()
	found := b.ok("device.scan.start", map[string]any{"model": wire})["candidates"].([]any)
	if len(found) != 1 {
		b.t.Fatal(found)
	}
	b.deviceID = found[0].(map[string]any)["deviceId"].(string)
	b.ok("device.connect", nil)
}

func TestEveryModelIsSetUpFromStockToAnEnrolledScale(t *testing.T) {
	for _, model := range scalesim.Models() {
		t.Run(string(model), func(t *testing.T) {
			br, sim, scale := connectScale(t, model)
			yow := scale.Firmware
			scan, wire, transport := "WBS06", string(model), "https"
			switch model {
			case scalesim.WS30:
				scan, wire, transport = "WBS03", "WBS03", "http"
			case scalesim.WS50:
				scan, wire, transport = "WBS02", "WBS02", "http"
			case scalesim.WBS04:
				transport = "http" // v100 is the HTTP-only image
			}
			if br.ok("bridge.describe", nil)["state"] != "disconnected" {
				t.Fatal("not disconnected")
			}
			br.scanAndConnect(scan)
			identity := br.ok("device.probe", nil)
			if identity["model"] != wire || identity["secret"] != scale.Secret || identity["firmwareVersion"] == float64(yow) {
				t.Fatal(identity)
			}
			if br.ok("device.read_configuration", nil)["server"].(map[string]any)["supported"] != false {
				t.Fatal("stock firmware has no owner target")
			}
			br.fails("device.set_server", map[string]any{"host": "yow.example", "transport": "http"}, "owner firmware")

			image := br.upload(wire, bridgesim.Image(wire, yow))
			install := map[string]any{"artifactId": image["artifactId"], "sha256": image["sha256"], "confirmation": "FLASH"}
			if br.ok("firmware.inspect", map[string]any{"artifactId": image["artifactId"]})["sha256"] != image["sha256"] {
				t.Fatal("inspect")
			}
			e, before := br.outcome(br.send("firmware.install", install))
			stages := []string{}
			for _, p := range before {
				if p["kind"] == "progress" {
					stages = append(stages, p["progress"].(map[string]any)["stage"].(string))
				}
			}
			if e["kind"] != "result" || len(stages) != 13 || stages[0] != "starting" || stages[12] != "transfer_complete" {
				t.Fatal(e, stages)
			}
			br.fails("device.set_time", map[string]any{"utcSeconds": 1, "goff": 0, "dst": 0, "ngoff": 0}, "Probe")
			if br.ok("device.probe", nil)["firmwareVersion"] != float64(yow) {
				t.Fatal("not flashed")
			}
			br.ok("device.set_server", map[string]any{"host": "YOW.example", "transport": transport})
			br.ok("device.connect_wifi", map[string]any{"ssid": "home", "password": "correct horse"})
			br.ok("device.set_time", map[string]any{"utcSeconds": 1766000000, "goff": 3600, "dst": 0, "ngoff": 3600})
			server := br.ok("device.read_configuration", nil)["server"].(map[string]any)
			if server["host"] != "yow.example" || server["transport"] != transport {
				t.Fatal(server)
			}
			if br.ok("device.reveal_secret", nil)["secret"] != scale.Secret {
				t.Fatal("secret")
			}
			id := br.send("device.enroll", map[string]any{"approved": true, "label": "x", "timeZone": "Europe/Amsterdam"})
			e, _ = br.outcome(id)
			raw, _ := json.Marshal(e)
			event, err := bridgeproto.ParseEvent(raw)
			if err != nil {
				t.Fatal(err)
			}
			enrolled, ok, err := event.Enrolment(scale.Clock())
			if !ok || err != nil {
				t.Fatal(ok, err, string(raw))
			}
			r := enrolled.Record
			if r.Secret != scale.Secret || r.MAC != "24E42F123456" || r.FirmwareVersion != yow || r.OwnerHost != "yow.example" ||
				r.WifiSSID != "home" || enrolled.TimeZone != "Europe/Amsterdam" {
				t.Fatal(r.MAC, r.FirmwareVersion, r.OwnerHost)
			}
			if br.ok("operation.get", map[string]any{"operationId": "o-" + id})["name"] != "device.enroll" {
				t.Fatal("operation.get")
			}
			br.ok("device.complete_setup", nil)
			br.ok("device.disconnect", nil)
			d := sim.Device()
			if !d.SetupComplete || d.Password != "correct horse" || d.UTCSeconds != 1766000000 || d.GOff != 3600 || d.Connected {
				t.Fatalf("%+v", d)
			}
			// the scale the test plays next knows its server and firmware
			if scale.Host != "yow.example" || scale.Transport != transport || scale.Firmware != yow || scale.Validate() != nil {
				t.Fatal(scale.Host, scale.Transport, scale.Validate())
			}
		})
	}
}

func TestAnUploadedImageNeedsTheUnknownConfirmation(t *testing.T) {
	br, sim, _ := connectScale(t, scalesim.WBS13)
	br.probed("WBS06")
	image := make([]byte, 40000)
	sum := hash(string(image))
	begin := map[string]any{"model": "WBS13", "size": len(image), "sha256": sum, "filename": "mine.bin"}
	transfer := br.ok("artifact.begin", begin)["transferId"]
	chunk := func(offset int, data []byte) map[string]any {
		return map[string]any{"transferId": transfer, "offset": offset, "dataBase64": base64.StdEncoding.EncodeToString(data)}
	}
	br.fails("artifact.chunk", chunk(1, image[:10]), "offset")
	br.fails("artifact.chunk", map[string]any{"transferId": transfer, "offset": 0, "dataBase64": "!"}, "bounds")
	br.ok("artifact.chunk", chunk(0, image[:32768]))
	br.ok("artifact.chunk", chunk(32768, image[32768:]))
	br.fails("artifact.finish", map[string]any{"transferId": "no"}, "Unknown upload")
	artifact := br.ok("artifact.finish", map[string]any{"transferId": transfer})
	if artifact["classification"] != "custom" {
		t.Fatal(artifact)
	}
	id := artifact["artifactId"]
	part := br.ok("artifact.read", map[string]any{"artifactId": id})
	if part["done"] != false || part["nextOffset"] != float64(32768) {
		t.Fatal(part["nextOffset"])
	}
	if br.ok("artifact.read", map[string]any{"artifactId": id, "offset": 32768})["done"] != true {
		t.Fatal("not done")
	}
	br.fails("artifact.read", map[string]any{"artifactId": id, "offset": 50000}, "download offset")
	br.fails("firmware.inspect", map[string]any{"artifactId": "none"}, "Unknown artifact")
	install := map[string]any{"artifactId": id, "sha256": sum, "confirmation": "FLASH"}
	br.fails("firmware.install", install, "Type FLASH UNKNOWN")
	br.fails("firmware.install", map[string]any{"artifactId": "none", "sha256": sum, "confirmation": "FLASH"}, "Unknown artifact")
	br.fails("firmware.install", map[string]any{"artifactId": id, "sha256": hash("x"), "confirmation": "FLASH"}, "does not match")
	install["confirmation"] = "FLASH UNKNOWN"
	br.ok("firmware.install", install)
	br.fails("firmware.install", install, "Probe")

	// a wrong digest, and at most four images are kept
	begin["size"], begin["sha256"] = 100, hash("x")
	transfer = br.ok("artifact.begin", begin)["transferId"]
	br.ok("artifact.chunk", chunk(0, image[:100]))
	br.fails("artifact.finish", map[string]any{"transferId": transfer}, "mismatch")
	for range 5 {
		br.upload("WBS13", bridgesim.Image("WBS13", 103))
	}
	list := br.ok("bridge.describe", nil)["artifacts"].([]any)
	if len(list) != 4 {
		t.Fatal(len(list))
	}
	br.ok("artifact.discard", map[string]any{"artifactId": list[0].(map[string]any)["artifactId"]})
	br.ok("artifact.discard", nil)
	if len(br.ok("bridge.describe", nil)["artifacts"].([]any)) != 3 {
		t.Fatal("not discarded")
	}
	if sim.Device().Firmware != 103 {
		t.Fatal(sim.Device().Firmware)
	}
}

func TestRefusals(t *testing.T) {
	br, sim, _ := connectScale(t, scalesim.WBS13)
	br.fails("device.probe", nil, "STALE_CONNECTION")
	br.fails("device.connect", nil, "select a device")
	br.fails("operation.get", map[string]any{"operationId": "none"}, "Unknown operation")
	br.ok("operation.cancel", map[string]any{"operationId": "none"})
	br.ok("device.scan.stop", nil)
	if len(br.ok("device.scan.start", map[string]any{"model": "WBS03"})["candidates"].([]any)) != 0 {
		t.Fatal("a BLE scale is no classic scale")
	}
	br.probed("WBS06")
	br.fails("device.scan.start", map[string]any{"model": "WBS06"}, "Disconnect the current scale")
	// stock Body Smart: no Wi-Fi, no enrolment
	br.fails("device.connect_wifi", map[string]any{"ssid": "a", "password": "12345678"}, "not enabled")
	br.fails("device.enroll", map[string]any{"approved": true}, "not enabled")
	sim.SetFirmware(103)
	br.fails("device.set_server", map[string]any{"host": "scalews.withings.net", "transport": "http"}, "hostname")
	br.fails("device.set_server", map[string]any{"host": "a b", "transport": "http"}, "hostname")
	br.fails("device.set_server", map[string]any{"host": "é.example", "transport": "http"}, "hostname")
	br.fails("device.connect_wifi", map[string]any{"ssid": "a", "password": "short"}, "WPA2")
	record := br.ok("device.enroll", map[string]any{"approved": true})["device"].(map[string]any)
	if record["owner_host"] != nil {
		t.Fatal(record)
	}
	if br.ok("device.read_configuration", nil)["server"].(map[string]any)["unset"] != true {
		t.Fatal("unset")
	}

	// messages no server of ours would send
	envelope := `{"protocol":"yow.bridge","version":1,"kind":"command","id":"x1","operationId":"o1","name":"%s","parameters":%s,"deviceId":"sim-scale","connectionGeneration":1}`
	raw := func(name, params, want string) {
		t.Helper()
		br.write(strings.Replace(strings.Replace(envelope, "%s", name, 1), "%s", params, 1))
		e := br.next("error")
		if !strings.Contains(e["error"].(map[string]any)["message"].(string), want) {
			t.Fatal(name, params, e)
		}
	}
	br.write(`{"protocol":"other","version":1,"kind":"command","id":"x0","operationId":"o0","name":"device.probe","parameters":{}}`)
	br.next("error")
	raw("device.fly", `{}`, "Unknown command")
	br.write(`{"protocol":"yow.bridge","version":1,"kind":"command","id":"a b","operationId":"o","name":"device.probe","parameters":{}}`)
	br.next("error")
	raw("firmware.generate", `{"model":"X"}`, "Unknown firmware model")
	br.fails("firmware.generate", map[string]any{"model": "WBS06"}, "This bridge does not build firmware: the DexaFix server provides it")
}

func TestOtherBadParameters(t *testing.T) {
	br, sim, _ := connectScale(t, scalesim.WBS05)
	sim.SetFirmware(100)
	br.probed("WBS06")
	n := 0
	bad := func(name, params, want string) {
		t.Helper()
		n++
		id := "bad" + strings.Repeat("x", n)
		br.write(`{"protocol":"yow.bridge","version":1,"kind":"command","id":"` + id + `","operationId":"` + id + `","name":"` + name +
			`","parameters":` + params + `,"deviceId":"sim-scale","connectionGeneration":1}`)
		e, _ := br.outcome(id)
		if e["kind"] != "error" || !strings.Contains(e["error"].(map[string]any)["message"].(string), want) {
			t.Fatal(name, params, e)
		}
	}
	bad("device.set_server", `{"host":"yow.example","transport":"ftp"}`, "transport")
	bad("device.set_time", `{"utcSeconds":1.5,"goff":0,"dst":0,"ngoff":0}`, "clock")
	bad("device.enroll", `{}`, "Confirm")
	bad("artifact.begin", `{"model":"WBS05","size":1}`, "declaration")
	br.ok("device.disconnect", nil)
	bad("device.scan.start", `{"model":"X"}`, "Unsupported model")
	bad("device.scan.start", `{"model":"WBS06","durationSeconds":61}`, "duration")
}

func TestACommandIDIsAnsweredOnceAndNotReused(t *testing.T) {
	br, _, _ := connectScale(t, scalesim.WBS06)
	cmd := `{"protocol":"yow.bridge","version":1,"kind":"command","id":"same","operationId":"op","name":"device.scan.start","parameters":{"model":"WBS06"}}`
	br.write(cmd)
	first, _ := br.outcome("same")
	br.write(cmd)
	again, before := br.outcome("same")
	if len(before) > 1 || first["kind"] != "result" || again["kind"] != "result" || again["sequence"] == first["sequence"] {
		t.Fatal(first, again, before)
	}
	br.write(strings.Replace(cmd, "WBS06", "WBS13", 1))
	e, _ := br.outcome("same")
	if e["kind"] != "error" {
		t.Fatal(e)
	}
}

func TestSlowOperations(t *testing.T) {
	br, sim, _ := connectScale(t, scalesim.WBS06)
	slow := func(command string) chan struct{} {
		release := make(chan struct{})
		sim.Inject(command, bridgesim.Fault{Kind: bridgesim.Slow, Release: release})
		return release
	}

	// a scan that is interrupted by Connect still returns its result
	slow("device.scan.start")
	scan := br.send("device.scan.start", map[string]any{"model": "WBS06"})
	br.next("candidate")
	br.fails("firmware.generate", map[string]any{"model": "WBS06"}, "DEVICE_BUSY")
	br.deviceID = "sim-scale"
	connect := br.send("device.connect", nil)
	if e, _ := br.outcome(scan); e["kind"] != "result" {
		t.Fatal(e)
	}
	if e, _ := br.outcome(connect); e["kind"] != "result" {
		t.Fatal(e)
	}
	br.generation = 1
	br.ok("device.probe", nil)

	// scan.stop ends a scan
	br.ok("device.disconnect", nil)
	slow("device.scan.start")
	scan = br.send("device.scan.start", map[string]any{"model": "WBS06"})
	br.next("candidate")
	br.both(br.send("device.scan.stop", nil), scan)

	// a scan can be cancelled too
	slow("device.scan.start")
	scan = br.send("device.scan.start", map[string]any{"model": "WBS06"})
	br.next("candidate")
	if e := br.cancel(scan); e["kind"] != "error" {
		t.Fatal(e)
	}

	// operation.cancel ends the operation it names
	br.connected("WBS06")
	br.generation = 3
	slow("device.probe")
	probe := br.send("device.probe", nil)
	br.next("accepted")
	br.fails("operation.cancel", map[string]any{"operationId": "other"}, "Unknown active operation")
	e := br.cancel(probe)
	if e["error"].(map[string]any)["code"] != "CANCELLED" {
		t.Fatal(e)
	}

	// released, it goes on
	release := slow("device.probe")
	probe = br.send("device.probe", nil)
	br.next("accepted")
	close(release)
	if e, _ := br.outcome(probe); e["kind"] != "result" {
		t.Fatal(e)
	}

	// an update that started cannot be cancelled
	image := br.upload("WBS06", bridgesim.Image("WBS06", sim.Scale.Firmware))
	release = slow("firmware.install")
	install := br.send("firmware.install", map[string]any{"artifactId": image["artifactId"], "sha256": image["sha256"], "confirmation": "FLASH"})
	br.next("progress")
	br.fails("operation.cancel", map[string]any{"operationId": "o-" + install}, "CANNOT_CANCEL_AT_STAGE")
	close(release)
	if e, _ := br.outcome(install); e["kind"] != "result" {
		t.Fatal(e)
	}
}

func TestFaults(t *testing.T) {
	br, sim, _ := connectScale(t, scalesim.WBS13)
	for kind, retryable := range map[bridgesim.FaultKind]bool{bridgesim.Fail: false, bridgesim.FailRetryable: true} {
		sim.Inject("bridge.describe", bridgesim.Fault{Kind: kind})
		e, _ := br.outcome(br.send("bridge.describe", nil))
		if e["kind"] != "error" || e["error"].(map[string]any)["retryable"] != retryable {
			t.Fatal(e)
		}
	}
	for kind, want := range map[bridgesim.FaultKind]string{bridgesim.Oversize: "oversize", bridgesim.Malformed: "malformed", bridgesim.UnknownKind: "gossip"} {
		sim.Inject("bridge.describe", bridgesim.Fault{Kind: kind})
		e, before := br.outcome(br.send("bridge.describe", nil))
		if e["kind"] != "result" || len(before) != 1 || before[0]["kind"] != want {
			t.Fatal(kind, before)
		}
	}
	sim.Inject("bridge.describe", bridgesim.Fault{Kind: bridgesim.Silent})
	br.send("bridge.describe", nil)
	br.send("bridge.describe", nil) // nothing is answered any more
	select {
	case e := <-br.events:
		t.Fatal(e)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestADroppedSocket(t *testing.T) {
	br, sim, _ := connectScale(t, scalesim.WBS13)
	br.closeSocket(websocket.StatusNormalClosure)
	ended := serve(t, br, sim)
	sim.Inject("bridge.describe", bridgesim.Fault{Kind: bridgesim.Drop})
	br.send("bridge.describe", nil)
	if err := <-ended; err == nil {
		t.Fatal("still open")
	}
}

func TestAServerThatSendsNonsenseEndsTheSocket(t *testing.T) {
	br, sim, _ := connectScale(t, scalesim.WBS13)
	br.closeSocket(websocket.StatusNormalClosure)
	ended := serve(t, br, sim)
	br.write("nonsense")
	if err := <-ended; err == nil || !strings.Contains(err.Error(), "not JSON") {
		t.Fatal(err)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}

func TestPingsAreSentAndPongsCounted(t *testing.T) {
	scale, _ := scalesim.New(scalesim.WBS13, "24:E4:2F:12:34:56", "0123456789abcdef")
	br := newBroker(t)
	sim := bridgesim.New(scale)
	sim.PingInterval = time.Millisecond
	sim.HTTP = br.srv.Client()
	if err := sim.Pair(context.Background(), br.invitation()); err != nil || sim.HelperID != "helper-1" || sim.ExpiresAt == 0 {
		t.Fatal(err)
	}
	serve(t, br, sim)
	br.next("ping")
	waitFor(t, func() bool { return sim.Pongs() > 0 })
}

func status(t *testing.T, err error) int {
	t.Helper()
	var s *bridgesim.StatusError
	if !errors.As(err, &s) || s.Error() == "" {
		t.Fatal(err)
	}
	return s.Code
}

func TestPairingIsRefused(t *testing.T) {
	scale, _ := scalesim.New(scalesim.WBS13, "24:E4:2F:12:34:56", "0123456789abcdef")
	ctx := context.Background()
	br := newBroker(t)
	for _, invitation := range []string{
		`x`, `{"version":2,"type":"dexafix","server":"https://a.example","token":"t"}`, `{"version":1,"type":"dexafix","server":"https://a.example"}`,
		`{"version":1,"server":"https://a.example","token":"t"}`, `{"version":1,"type":"yow","server":"https://a.example","token":"t"}`,
		`{"version":1,"type":"dexafix","server":"http://a.example","token":"t"}`, `{"version":1,"type":"dexafix","server":"https://a.example/path","token":"t"}`,
		`{"version":1,"type":"dexafix","server":"https://u@a.example","token":"t"}`, `{"version":1,"type":"dexafix","server":"ftp://localhost","token":"t"}`,
		`{"version":1,"type":"dexafix","server":"http://127.0.0.1:1","token":"t"}`,
	} {
		if err := bridgesim.New(scale).Pair(ctx, []byte(invitation)); err == nil {
			t.Error(invitation)
		}
	}
	var nilCtx context.Context
	if err := bridgesim.New(scale).Pair(nilCtx, br.invitation()); err == nil {
		t.Fatal("no context")
	}

	// the same attempt recovers a lost reply; another one is refused
	first, second := bridgesim.New(scale), bridgesim.New(scale)
	first.AttemptID = "attempt-1"
	if err := first.Pair(ctx, br.invitation()); err != nil {
		t.Fatal(err)
	}
	cred := first.Credential
	if err := first.Pair(ctx, br.invitation()); err != nil || first.Credential != cred || cred != bridgeproto.DeriveCredential(testToken, "attempt-1") {
		t.Fatal(err)
	}
	if code := status(t, second.Pair(ctx, br.invitation())); code != http.StatusUnauthorized {
		t.Fatal(code)
	}
	br.exchangeStatus, br.exchangeBody = http.StatusOK, `{}`
	if err := second.Pair(ctx, br.invitation()); err == nil || !strings.Contains(err.Error(), "credential") {
		t.Fatal(err)
	}

	// a second run of the same bridge gets 409, a revoked credential 401
	serve(t, br, first)
	second.Server, second.Credential = first.Server, cred
	_, err := second.Dial(ctx)
	if code := status(t, err); code != http.StatusConflict {
		t.Fatal(code)
	}
	second.Credential = "revoked"
	_, err = second.Dial(ctx)
	if code := status(t, err); code != http.StatusUnauthorized {
		t.Fatal(code)
	}
	second.Server = "ftp://x"
	if _, err := second.Dial(ctx); err == nil {
		t.Fatal("bad server")
	}
	second.Server = "http://127.0.0.1:1"
	if _, err := second.Dial(ctx); err == nil || errors.As(err, new(*bridgesim.StatusError)) {
		t.Fatal(err)
	}
}

func TestAShortExchangeReplyIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("{"))
	}))
	defer srv.Close()
	scale, _ := scalesim.New(scalesim.WBS13, "24:E4:2F:12:34:56", "0123456789abcdef")
	if err := bridgesim.New(scale).Pair(context.Background(), []byte(`{"version":1,"type":"dexafix","server":"`+srv.URL+`","token":"t"}`)); err == nil {
		t.Fatal("short reply")
	}
}

func TestRunReconnectsUntilThePairingIsRefused(t *testing.T) {
	scale, _ := scalesim.New(scalesim.WBS13, "24:E4:2F:12:34:56", "0123456789abcdef")
	br := newBroker(t)
	sim := bridgesim.New(scale)
	logs := make(chan string, 100)
	sim.Logf = func(format string, _ ...any) { logs <- format }
	waits := 0
	sim.Wait = func(context.Context) error {
		if waits++; waits == 2 {
			br.mu.Lock()
			br.credential = "" // revoked
			br.mu.Unlock()
		}
		return nil
	}
	if err := sim.Pair(context.Background(), br.invitation()); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- sim.Run(context.Background()) }()
	br.next("hello")
	br.send("bridge.describe", nil)
	br.next("result")
	br.closeSocket(websocket.StatusInternalError)
	br.next("hello")
	br.closeSocket(websocket.StatusPolicyViolation)
	if code := status(t, <-ended); code != http.StatusUnauthorized || len(br.runs) != 2 || br.runs[0] != br.runs[1] {
		t.Fatal(code, br.runs)
	}
	if len(logs) < 4 {
		t.Fatal(len(logs))
	}
}

func TestRunStopsOnAProtocolRefusalAndWhenTheContextEnds(t *testing.T) {
	scale, _ := scalesim.New(scalesim.WBS13, "24:E4:2F:12:34:56", "0123456789abcdef")
	br := newBroker(t)
	sim := bridgesim.New(scale)
	if err := sim.Pair(context.Background(), br.invitation()); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- sim.Run(context.Background()) }()
	br.next("hello")
	br.closeSocket(websocket.StatusProtocolError)
	if err := <-ended; websocket.CloseStatus(err) != websocket.StatusProtocolError {
		t.Fatal(err)
	}
	// the default wait: one retry after a second, then the context ends
	sim.Server = "http://127.0.0.1:1"
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	if err := sim.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
