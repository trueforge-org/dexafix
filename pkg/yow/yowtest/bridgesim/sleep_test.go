package bridgesim_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
)

// server sends a command as the server itself builds it, which may be one a browser cannot send.
func (b *broker) server(name string, params map[string]any) map[string]any {
	b.t.Helper()
	b.n++
	raw, _ := json.Marshal(params)
	if params == nil {
		raw = []byte(`{}`)
	}
	if err := bridgeproto.ValidateParameters(name, raw); err != nil {
		b.t.Fatalf("%s: %v", name, err)
	}
	id := fmt.Sprintf("s%d", b.n)
	c := bridgeproto.Command{ID: id, OperationID: "o-" + id, Name: name, Parameters: raw, ReplyTo: "ui-1",
		DeviceID: &b.deviceID}
	generation := int64(b.generation)
	c.ConnectionGeneration = &generation
	b.write(string(c.Encode()))
	e, _ := b.outcome(c.ID)
	return e
}

func TestTheSimulatorKnowsEverySleepCommand(t *testing.T) {
	if !slices.Equal(bridgesim.SleepCommands, bridgeproto.SleepCommands()) {
		t.Fatal(bridgesim.SleepCommands)
	}
}

func TestASleepMatIsSetUpThroughTheSimulator(t *testing.T) {
	br, sim, _ := connectScale(t, "WBS13")
	br.fails("sleep.probe", nil, "Unknown command")
	if br.ok("bridge.describe", nil)["sleep"] != nil {
		t.Fatal("no mat, no capability")
	}
	sim.AddMat(bridgesim.Mat{MAC: "24E42F5A0001", Secret: "0123456789abcdef"})
	if br.ok("bridge.describe", nil)["sleep"] == nil {
		t.Fatal("capability")
	}
	br.ok("sleep.scan.start", nil)
	br.deviceID = "sim-mat"
	br.ok("sleep.connect", nil)
	br.fails("device.probe", nil, "This is a Sleep mat")
	br.fails("sleep.wifi.scan", nil, "Probe")
	br.ok("sleep.probe", nil)
	if br.ok("bridge.describe", nil)["mat"] == nil {
		t.Fatal("no mat in the snapshot")
	}
	br.fails("sleep.set_server", map[string]any{"host": "a.example", "transport": "https"}, "patched")

	image := bridgesim.Image("WSM02", 129)
	begun := br.server("sleep.artifact.begin", map[string]any{"size": len(image), "sha256": hash(string(image)), "filename": "m.bin"})
	transfer := begun["result"].(map[string]any)["transferId"]
	br.ok("artifact.chunk", map[string]any{"transferId": transfer, "offset": 0, "dataBase64": base64.StdEncoding.EncodeToString(image)})
	artifact := br.ok("artifact.finish", map[string]any{"transferId": transfer})
	br.fails("sleep.install", map[string]any{"artifactId": "x", "sha256": artifact["sha256"]}, "not a Sleep mat image")
	br.fails("sleep.install", map[string]any{"artifactId": artifact["artifactId"], "sha256": hash("other")}, "does not match")
	br.ok("sleep.install", map[string]any{"artifactId": artifact["artifactId"], "sha256": artifact["sha256"]})
	br.fails("sleep.probe", nil, "STALE_CONNECTION")

	br.ok("sleep.scan.start", nil)
	br.ok("sleep.connect", nil)
	br.ok("sleep.probe", nil)
	br.ok("sleep.wifi.scan", nil)
	br.fails("sleep.wifi.join", map[string]any{"ssid": "HomeNet", "password": "p"}, "server address")
	br.ok("sleep.set_server", map[string]any{"host": "a.example", "transport": "https"})
	account := map[string]any{"userId": 7, "secret": "0123456789abcdef0123456789abcdef"}
	if br.server("sleep.set_account", account)["kind"] != "error" {
		t.Fatal("before Wi-Fi")
	}
	br.fails("sleep.complete", nil, "account secret")
	br.ok("sleep.wifi.join", map[string]any{"ssid": "HomeNet", "password": "password123"})
	br.server("sleep.set_account", account)
	raw, _ := json.Marshal(func() map[string]any {
		e, _ := br.outcome(br.send("sleep.enroll", map[string]any{"approved": true, "timeZone": "UTC"}))
		return e
	}())
	event, err := bridgeproto.ParseEvent(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, err := event.SleepEnrolment(time.Unix(1766000000, 0)); !ok || err != nil || got.Record.SessionSecret != "0123456789abcdef" {
		t.Fatal(got, ok, err)
	}
	br.ok("sleep.complete", nil)
	if m := sim.Mat(); !m.SetupComplete || m.ServerHost != "a.example" || m.UserID != 7 || m.ImageSHA256 != hash(string(image)) {
		t.Fatalf("%+v", m)
	}
	br.ok("sleep.scan.start", nil)
	br.ok("sleep.connect", nil)
	br.ok("sleep.disconnect", nil)
	br.ok("device.scan.start", map[string]any{"model": "WBS13"})
	br.deviceID = "sim-scale"
	br.ok("device.connect", nil)
	br.fails("sleep.probe", nil, "not a Sleep mat")
	br.fails("sleep.scan.start", nil, "Disconnect the current")
	br.fails("sleep.connect", nil, "from this scan")
}
