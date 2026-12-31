package bridgeagent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/wppsim"
)

func TestTheWholeSetUpRunsOnASimulatedScale(t *testing.T) {
	r := newRig(t, wppsim.Options{Firmware: 127})
	d := r.result("bridge.describe", nil)
	if d["helperVersion"] != ContractVersion || d["simulated"] != false || d["state"] != "disconnected" || d["deviceId"] != nil ||
		d["device"] != nil || d["activeOperation"] != nil || len(d["models"].([]any)) != 9 || len(d["artifacts"].([]any)) != 0 {
		t.Fatal(d)
	}
	scan, id := r.scan("WBS06")
	connect := r.command("device.connect", nil, message{"deviceId": id, "replyTo": "tab"})
	r.accept(connect)
	scanned := r.end(scan)
	if res := scanned["result"].(message); res["stopped"] != true || len(res["candidates"].([]any)) != 1 || scanned["name"] != "device.scan.start" {
		t.Fatal(scanned)
	}
	accepted := r.until("accepted")
	want := message{"operationId": accepted["operationId"], "name": "device.connect", "state": "running", "stage": "accepted"}
	if !reflect.DeepEqual(accepted["progress"], want) || accepted["replyTo"] != "tab" {
		t.Fatal(accepted)
	}
	connected := r.end(connect)
	if res := connected["result"].(message); res["state"] != "identification_required" || res["connectionGeneration"] != 1.0 || res["deviceId"] != id {
		t.Fatal(connected)
	}
	snapshot := r.next()
	if snapshot["kind"] != "snapshot" || snapshot["sequence"].(float64) <= connected["sequence"].(float64) {
		t.Fatal(snapshot)
	}
	op := snapshot["snapshot"].(message)["activeOperation"].(message)
	if op["state"] != "complete" || op["result"].(message)["connectionGeneration"] != 1.0 {
		t.Fatal(op)
	}
	identity := r.result("device.probe", nil)
	if identity["model"] != "WBS06" || identity["supported"] != true {
		t.Fatal(identity)
	}
	if device := r.a.Snapshot().Device; device == nil || device.Model != "WBS06" {
		t.Fatal(device)
	}
	if r.result("device.reveal_secret", nil)["secret"] != "00112233445566aa" {
		t.Fatal("secret")
	}
	if b, _ := json.Marshal(r.a.Snapshot()); !strings.Contains(string(b), "00112233445566aa") {
		t.Fatal("the probed secret is not in the snapshot")
	}
	cfg := r.result("device.read_configuration", nil)
	if cfg["server"].(message)["unset"] != true || cfg["wifi"].(message)["unset"] != true || cfg["observedAt"] == "" {
		t.Fatal(cfg)
	}
	if r.result("device.set_server", message{"host": "scale.example.net", "transport": "https"})["readbackMatches"] != true {
		t.Fatal("server")
	}
	if r.result("device.connect_wifi", message{"ssid": "Home", "password": "password123"})["joinStatus"] != "success" {
		t.Fatal("wifi")
	}
	r.result("device.set_time", message{"utcSeconds": 1793000000, "goff": 3600, "dst": 1800000000, "ngoff": 7200})
	enrolled := r.result("device.enroll", message{"approved": true, "label": "x", "timeZone": "Europe/Berlin"})
	record := enrolled["device"].(message)
	if record["wifi_ssid"] != "Home" || record["owner_host"] != "scale.example.net" || record["owner_transport"] != "https" ||
		record["session_secret"] != "00112233445566aa" || enrolled["timeZone"] != "Europe/Berlin" {
		t.Fatal(enrolled)
	}
	if op := r.a.Snapshot().ActiveOperation; string(op.Result) != `{"available":true}` {
		t.Fatal("a private result is kept")
	}
	if r.result("device.complete_setup", nil)["acknowledged"] != true {
		t.Fatal("complete")
	}
	// The scale leaves set-up mode: the bridge says so, and the generation stays.
	for r.a.Snapshot().State != "disconnected" {
		r.until("snapshot")
	}
	r.fails("STALE_CONNECTION", "device.probe", nil)
}

func TestDisconnectAndReconnect(t *testing.T) {
	r := newRig(t, wppsim.Options{})
	r.connect()
	r.a.Drain()
	c := r.command("device.disconnect", nil)
	r.accept(c)
	r.until("accepted")
	lost := r.next()
	if lost["kind"] != "snapshot" || lost["snapshot"].(message)["state"] != "disconnected" {
		t.Fatal("the lost link comes before the result: ", lost)
	}
	if m := r.end(c); m["result"].(message)["state"] != "disconnected" {
		t.Fatal(m)
	}
	r.settle()
	if s := r.a.Snapshot(); s.ConnectionGeneration != 2 || s.Device != nil {
		t.Fatal(s)
	}
	r.connect()
	if r.a.Snapshot().ConnectionGeneration != 3 {
		t.Fatal("generation")
	}
	// A link that was lost by itself can be replaced without a disconnect.
	r.h.lose()
	r.connect()
}

func TestADisconnectDoesNotWaitForeverAndReportsFailures(t *testing.T) {
	r := newRig(t, wppsim.Options{}, func(c *Config) { c.CloseWait = time.Millisecond })
	r.h.set(func() { r.h.noLost = true })
	r.connect()
	r.h.set(func() { r.h.close = func() error { return errors.New("cannot close") } })
	r.fails("cannot close", "device.disconnect", nil)
	r.h.set(func() { r.h.close = nil })
	r.result("device.disconnect", nil)
}

func TestWrongScansAndConnects(t *testing.T) {
	r := newRig(t, wppsim.Options{})
	r.fails("Scan duration", "device.scan.start", message{"model": "WBS06", "durationSeconds": 61})
	r.fails("Scan duration", "device.scan.start", message{"model": "WBS06", "durationSeconds": "1"})
	r.fails("Disconnect first", "device.connect", nil, message{"deviceId": "nothing"})
	r.h.set(func() {
		r.h.scan = func(context.Context, func(scale.Candidate)) (bool, error) { return true, errors.New("no radio") }
	})
	r.fails("no radio", "device.scan.start", message{"model": "WBS06"})
	// A candidate of a model the bridge does not know, reported twice.
	r.h.set(func() {
		r.h.scan = func(_ context.Context, found func(scale.Candidate)) (bool, error) {
			found(scale.Candidate{DeviceID: "x", ModelCandidate: "other", Name: "first"})
			found(scale.Candidate{DeviceID: "x", ModelCandidate: "other", Name: "second"})
			return true, nil
		}
	})
	scan, _ := r.scan("WBS06")
	r.until("candidate")
	if got := r.a.Snapshot().Candidates; len(got) != 1 || got[0].Name != "second" {
		t.Fatal(got)
	}
	// While scanning, only a connect to a found device gets in.
	r.fails0("Select a device found by this scan", "device.connect", nil) // no device yet
	r.accept(r.command("artifact.discard", nil))
	if m := r.until("error"); !strings.Contains(m["error"].(message)["message"].(string), "DEVICE_BUSY") {
		t.Fatal(m)
	}
	r.accept(r.command("device.scan.stop", nil))
	r.end(scan)
	r.settle()
	r.fails("Unsupported model", "device.connect", nil, message{"deviceId": "x"})
	r.h.set(func() {
		r.h.scan = nil
		r.h.connect = func(context.Context) error { return errors.New("out of range") }
	})
	_, id := r.scan("WBS06")
	r.fails("out of range", "device.connect", nil, message{"deviceId": id})
	r.h.set(func() { r.h.connect = nil })
	_, id = r.scan("WBS06")
	r.result("device.connect", nil, message{"deviceId": id})
	r.fails("Disconnect the current scale", "device.scan.start", message{"model": "WBS06"})
	r.fails("Disconnect first", "device.connect", nil, message{"deviceId": id})
}

func TestRepeatedConnectsDuringAScanConnectOnce(t *testing.T) {
	release := make(chan struct{})
	r := newRig(t, wppsim.Options{})
	r.h.set(func() {
		r.h.connect = func(context.Context) error { <-release; return nil }
	})
	scan, id := r.scan("WBS06")
	first := r.command("device.connect", nil, message{"deviceId": id})
	r.accept(first) // ends the scan
	r.end(scan)
	for range 5 {
		again := r.command("device.connect", nil, message{"deviceId": id})
		r.accept(again)
		m := r.end(again)
		if m["kind"] != "error" || !strings.Contains(m["error"].(message)["message"].(string), "DEVICE_BUSY") {
			t.Fatal(m)
		}
	}
	close(release)
	if m := r.end(first); m["kind"] != "result" {
		t.Fatal(m)
	}
	r.settle()
	if s := r.a.Snapshot(); s.State != "connected" || s.ConnectionGeneration != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestConnectGivesUpOnAScanThatDoesNotStop(t *testing.T) {
	release := make(chan struct{})
	r := newRig(t, wppsim.Options{}, func(c *Config) { c.ScanStopWait = time.Millisecond })
	r.h.set(func() {
		r.h.scan = func(_ context.Context, found func(scale.Candidate)) (bool, error) {
			found(scale.Candidate{DeviceID: "x", ModelCandidate: "WBS06"})
			<-release
			return true, nil
		}
	})
	scan, _ := r.scan("WBS06")
	connect := r.command("device.connect", nil, message{"deviceId": "x"})
	r.accept(connect)
	if m := r.end(connect); !strings.Contains(m["error"].(message)["message"].(string), "Scan is still stopping") {
		t.Fatal(m)
	}
	// The connection that asks may end while it waits.
	r.a.cfg.ScanStopWait = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	again := r.command("device.connect", nil, message{"deviceId": "x"})
	r.a.Accept(ctx, again)
	if m := r.end(again); m["kind"] != "error" {
		t.Fatal(m)
	}
	close(release)
	r.end(scan)
}

func TestEnvelopesAreChecked(t *testing.T) {
	r := newRig(t, wppsim.Options{})
	for _, tc := range []struct {
		change message
		want   string
	}{
		{message{"protocol": "other"}, "Unsupported bridge protocol"},
		{message{"version": 2}, "Unsupported bridge protocol"},
		{message{"kind": "ping"}, "Unsupported bridge protocol"},
		{message{"name": "device.erase"}, "Unknown command or invalid parameters"},
		{message{"parameters": []any{}}, "Unknown command or invalid parameters"},
		{message{"id": "no spaces allowed"}, "Invalid id"},
		{message{"operationId": 7}, "Invalid operationId"},
	} {
		r.accept(r.command("bridge.describe", nil, tc.change))
		m := r.next()
		detail := m["error"].(message)
		if m["kind"] != "error" || detail["message"] != tc.want || detail["code"] != "OPERATION_FAILED" || detail["retryable"] != false {
			t.Error(tc.change, m)
		}
	}
}

func TestACommandIsAnsweredAgainButNotRunAgain(t *testing.T) {
	r := newRig(t, wppsim.Options{})
	gate := make(chan struct{})
	r.connect()
	r.a.Drain()
	r.h.set(func() {
		r.h.write = func(context.Context, []byte) error { <-gate; return nil }
	})
	probe := r.command("device.probe", nil)
	r.accept(probe)
	first := r.until("accepted")
	r.accept(probe)
	again := r.next()
	if again["kind"] != "accepted" || again["sequence"].(float64) != first["sequence"].(float64)+1 || again["progress"].(message)["stage"] != "accepted" {
		t.Fatal(again)
	}
	r.accept(r.command("device.probe", nil, message{"id": probe.text("id")}))
	if m := r.next(); !strings.Contains(m["error"].(message)["message"].(string), "reused") {
		t.Fatal(m)
	}
	r.accept(r.command("device.probe", nil))
	if m := r.next(); !strings.Contains(m["error"].(message)["message"].(string), "DEVICE_BUSY") {
		t.Fatal(m)
	}
	r.h.set(func() { r.h.write = nil })
	close(gate)
	done := r.end(probe)
	r.settle()
	r.until("snapshot")
	r.accept(probe)
	replay := r.next()
	if replay["kind"] != "result" || !reflect.DeepEqual(replay["result"], done["result"]) {
		t.Fatal(replay)
	}
	// operation.get hands out the last event of an operation.
	got := r.result("operation.get", message{"operationId": probe.text("operationId")})
	if got["kind"] != "result" || got["name"] != "device.probe" || got["sequence"] != done["sequence"] {
		t.Fatal(got)
	}
	r.fails("Unknown operation", "operation.get", message{"operationId": "none"})
}

func TestStaleCommandsAreRefused(t *testing.T) {
	r := newRig(t, wppsim.Options{})
	r.connect()
	for _, extra := range []message{{"deviceId": "other"}, {"connectionGeneration": 0}, {"deviceId": nil}, {"connectionGeneration": nil}} {
		r.fails("STALE_CONNECTION", "device.probe", nil, extra)
		r.fails("STALE_CONNECTION", "firmware.install", nil, extra)
	}
}

func TestCancelBeforeTheUpdateStarted(t *testing.T) {
	r := newRig(t, wppsim.Options{})
	r.connect()
	blocked := make(chan struct{}, 1)
	r.h.set(func() {
		r.h.write = func(ctx context.Context, _ []byte) error {
			blocked <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}
	})
	probe := r.command("device.probe", nil)
	r.accept(probe)
	<-blocked
	r.fails0("Unknown active operation", "operation.cancel", message{"operationId": "other"})
	cancel := r.command("operation.cancel", message{"operationId": probe.text("operationId")})
	r.accept(cancel)
	// The answer to the cancel comes before the end of what it cancels.
	if m := r.until("result"); m["id"] != cancel.text("id") || m["result"].(message)["stopped"] != true {
		t.Fatal(m)
	}
	m := r.end(probe)
	want := message{"code": "CANCELLED", "message": "Operation cancelled before OTA START", "retryable": true}
	if !reflect.DeepEqual(m["error"], want) {
		t.Fatal(m)
	}
	r.settle()
	if op := r.a.Snapshot().ActiveOperation; op.State != "cancelled" || op.Error != nil {
		t.Fatal(op)
	}
	// Nothing runs: cancel and scan.stop still answer.
	r.h.set(func() { r.h.write = nil })
	r.result("operation.cancel", message{"operationId": "any"})
	r.result("device.scan.stop", nil)
	// A cancelled scan fails; a stopped one does not.
	r.result("device.disconnect", nil)
	scan, _ := r.scan("WBS06")
	r.accept(r.command("operation.cancel", message{"operationId": scan.text("operationId")}))
	if m := r.end(scan); m["error"].(message)["code"] != "CANCELLED" {
		t.Fatal(m)
	}
}

func TestSetUpCommandsFailAsTheyShould(t *testing.T) {
	r := newRig(t, wppsim.Options{})
	r.connect()
	r.fails("Probe & Complete Connection first", "device.reveal_secret", nil)
	r.fails("Probe & Complete Connection first", "device.enroll", message{"approved": true})
	// Unprobed, the configuration is not available: that is a result, as with YOW.
	if got := r.result("device.read_configuration", nil)["server"].(message); got["error"] != "Probe & Complete Connection first" {
		t.Fatal(got)
	}
	r.result("device.probe", nil)
	r.fails("Confirm device import first", "device.enroll", message{"approved": "yes"})
	r.fails("'host'", "device.set_server", nil)
	r.fails("'transport'", "device.set_server", message{"host": "a.example"})
	r.fails("'ssid'", "device.connect_wifi", nil)
	r.fails("'password'", "device.connect_wifi", message{"ssid": "Home"})
	r.fails("Invalid clock fields", "device.set_time", nil)
	r.fails("Invalid clock fields", "device.set_time", message{"utcSeconds": "now", "goff": 0, "dst": 0, "ngoff": 0})
	r.fails("Unknown firmware model", "firmware.generate", message{"model": "other"})
	r.fails("the DexaFix server provides it", "firmware.generate", message{"model": "WBS06"})
}

func TestAScaleThatDoesNotSayWhatItStores(t *testing.T) {
	short := func(c *Config) { c.ScaleTimings.Response = 200 * time.Millisecond }
	for name, tc := range map[string]struct {
		faults wppsim.Faults
		want   func(string) bool
	}{
		"refusal": {wppsim.Faults{ErrorCommand: 0x104}, func(s string) bool { return strings.HasPrefix(s, "Scale rejected command 0x104") }},
		"silence": {wppsim.Faults{WrongReplyCommand: 0x104}, func(s string) bool { return s == "" }},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, wppsim.Options{Faults: tc.faults}, short)
			r.probed()
			wifi := r.result("device.read_configuration", nil)["wifi"].(message)
			if wifi["supported"] != true || wifi["available"] != false || !tc.want(wifi["error"].(string)) {
				t.Fatal(wifi)
			}
		})
	}
	t.Run("lost link", func(t *testing.T) {
		r := newRig(t, wppsim.Options{})
		r.probed()
		r.h.set(func() {
			r.h.write = func(context.Context, []byte) error { return errors.New("link gone") }
		})
		r.fails("link gone", "device.read_configuration", nil)
		r.fails("link gone", "device.enroll", message{"approved": true})
	})
}

func TestUploadsInOrderAndWithinBounds(t *testing.T) {
	r := newRig(t, wppsim.Options{})
	img := image('c', 100)
	for _, p := range []message{
		{"size": 99}, {"size": 2<<20 + 1}, {"size": "100"}, {"model": "other"}, {"sha256": "xyz"}, {"sha256": nil},
	} {
		declaration := message{"model": "WBS06", "size": 100, "sha256": digest(img)}
		for k, v := range p {
			declaration[k] = v
		}
		r.fails("Invalid firmware upload declaration", "artifact.begin", declaration)
	}
	r.fails("Upload offset", "artifact.chunk", message{"transferId": "x", "offset": 0, "dataBase64": "AA=="})
	r.fails("Unknown upload", "artifact.finish", message{"transferId": "x"})
	id := r.result("artifact.begin", message{"model": "WBS06", "size": 100, "sha256": digest(img), "filename": strings.Repeat("é", 200)})["transferId"]
	chunk := func(offset int, data any) message {
		return message{"transferId": id, "offset": offset, "dataBase64": data}
	}
	r.fails("Upload offset", "artifact.chunk", chunk(1, "AA=="))
	r.fails("Upload offset", "artifact.chunk", message{"transferId": "other", "offset": 0, "dataBase64": "AA=="})
	r.fails("'dataBase64'", "artifact.chunk", message{"transferId": id, "offset": 0})
	r.fails("Only base64", "artifact.chunk", chunk(0, "AA\n=="))
	r.fails("Incorrect padding", "artifact.chunk", chunk(0, "A"))
	r.fails("Upload chunk exceeds", "artifact.chunk", chunk(0, ""))
	r.fails("Upload chunk exceeds", "artifact.chunk", chunk(0, base64.StdEncoding.EncodeToString(make([]byte, 101))))
	r.fails("length/hash mismatch", "artifact.finish", message{"transferId": id})
	r.fails("Unknown upload", "artifact.finish", message{"transferId": id})
	// The hash must be right too, and the image sound.
	whole := func(declared, sent []byte) any {
		t.Helper()
		id := r.result("artifact.begin", message{"model": "WBS06", "size": 100, "sha256": digest(declared)})["transferId"]
		r.result("artifact.chunk", message{"transferId": id, "offset": 0, "dataBase64": base64.StdEncoding.EncodeToString(sent)})
		return id
	}
	r.fails("length/hash mismatch", "artifact.finish", message{"transferId": whole(img, make([]byte, 100))})
	junk := make([]byte, 100)
	r.fails("Invalid container header", "artifact.finish", message{"transferId": whole(junk, junk)})
}

func TestArtifactsAreDescribedReadAndDiscarded(t *testing.T) {
	r := newRig(t, wppsim.Options{})
	img := image('r', chunkSize+100)
	a := r.upload("WBS06", img)
	want := message{"model": "WBS06", "version": 101.0, "size": float64(len(img)), "sha256": digest(img), "bootloader": 4.0,
		"classification": "known_release", "releaseId": "WBS06-101", "releaseStatus": "released",
		"artifactId": a["artifactId"], "filename": "fw.bin", "compatible": false}
	if !reflect.DeepEqual(a, want) {
		t.Fatal(a)
	}
	if got := r.result("firmware.inspect", message{"artifactId": a["artifactId"]}); !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	// A custom image has null release members, a WBS13 none for the status.
	custom := r.upload("WBS06", image('c', 100))
	if v, has := custom["releaseStatus"]; !has || v != nil || custom["releaseId"] != nil {
		t.Fatal(custom)
	}
	if _, has := r.upload("WBS13", image('r', 100))["releaseStatus"]; has {
		t.Fatal("WBS13 has a release status")
	}
	first := r.result("artifact.read", message{"artifactId": a["artifactId"]})
	rest := r.result("artifact.read", message{"artifactId": a["artifactId"], "offset": first["nextOffset"]})
	one, _ := base64.StdEncoding.DecodeString(first["dataBase64"].(string))
	two, _ := base64.StdEncoding.DecodeString(rest["dataBase64"].(string))
	if first["done"] != false || rest["done"] != true || digest(append(one, two...)) != digest(img) {
		t.Fatal(first["done"], rest["done"])
	}
	if op := r.a.Snapshot().ActiveOperation; string(op.Result) != `{"available":true}` {
		t.Fatal(string(op.Result))
	}
	for _, offset := range []any{-1, len(img) + 1, "0"} {
		r.fails("Invalid firmware download offset", "artifact.read", message{"artifactId": a["artifactId"], "offset": offset})
	}
	r.fails("'artifactId'", "artifact.read", nil)
	r.fails("'none'", "artifact.read", message{"artifactId": "none"})
	// Four are kept: the oldest goes.
	r.upload("WBS06", image('c', 100))
	r.upload("WBS06", image('c', 100))
	if got := r.a.Snapshot().Artifacts; len(got) != 4 || got[0].ArtifactID != custom["artifactId"] {
		t.Fatal(got)
	}
	r.result("artifact.discard", message{"artifactId": custom["artifactId"]})
	r.result("artifact.discard", nil)
	if got := r.a.Snapshot().Artifacts; len(got) != 3 {
		t.Fatal(got)
	}
}

func TestTheDefaultInspectionIsYOWs(t *testing.T) {
	r := newRig(t, wppsim.Options{}, func(c *Config) { c.Inspect = nil })
	junk := make([]byte, 0x200)
	id := r.result("artifact.begin", message{"model": "WBS06", "size": len(junk), "sha256": digest(junk)})["transferId"]
	r.result("artifact.chunk", message{"transferId": id, "offset": 0, "dataBase64": base64.StdEncoding.EncodeToString(junk)})
	r.fails("Invalid container header", "artifact.finish", message{"transferId": id})
}

func journal(t *testing.T, dir string) message {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "last-ota.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m message
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestInstallNeedsTheRightConsentAndTransfersOnce(t *testing.T) {
	r := newRig(t, wppsim.Options{}, func(c *Config) {
		// Each reading of the clock is a tenth of a second later.
		var ticks atomic.Int64
		start := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
		c.Now = func() time.Time { return start.Add(time.Duration(ticks.Add(1)) * 100 * time.Millisecond) }
	})
	id := r.connect()
	img := image('c', 20000)
	a := r.upload("WBS06", img)
	r.fails("Probe & Complete Connection first", "firmware.install", install(a, "FLASH UNKNOWN"))
	r.result("device.probe", nil)
	a = r.upload("WBS06", img)
	if a["compatible"] != true {
		t.Fatal("not compatible")
	}
	for _, phrase := range []string{"FLASH", "", "flash unknown"} {
		r.fails("Type FLASH UNKNOWN to confirm", "firmware.install", install(a, phrase))
	}
	wrong := install(a, "FLASH UNKNOWN")
	wrong["sha256"] = digest(nil)
	r.fails("does not match", "firmware.install", wrong)
	r.fails("does not match", "firmware.install", install(r.upload("WBS04", image('r', 200)), "FLASH"))
	r.fails("Type FLASH to confirm", "firmware.install", install(r.upload("WBS06", image('s', 200)), "FLASH UNKNOWN"))
	if r.a.Flashing() {
		t.Fatal("flashing")
	}
	r.a.WaitFlash()

	gate, waiting := make(chan struct{}), make(chan struct{})
	var chunks atomic.Int64
	r.h.set(func() {
		r.h.write = func(_ context.Context, data []byte) error {
			if !isCommand(data, 0x401) && chunks.Add(1) == 1 {
				close(waiting)
				<-gate
			}
			return nil
		}
	})
	r.a.Drain()
	update := r.command("firmware.install", install(a, "FLASH UNKNOWN"))
	r.accept(update)
	<-waiting
	if !r.a.Flashing() || journal(t, r.dir)["stage"] != "starting" || journal(t, r.dir)["deviceId"] != id {
		t.Fatal(journal(t, r.dir))
	}
	// Nothing interrupts it.
	var progress []message
	var end message
	read := func(until string) {
		for {
			m := r.next()
			switch m["kind"] {
			case "progress":
				progress = append(progress, m["progress"].(message))
			case "result", "error":
				if m["id"] == update.text("id") {
					end = m
				}
			}
			if m["id"] == until {
				if m["kind"] == "result" || m["kind"] == "error" {
					return
				}
			}
		}
	}
	for _, tc := range []struct{ name, want string }{
		{"operation.cancel", "CANNOT_CANCEL_AT_STAGE"}, {"device.scan.stop", "CANNOT_CANCEL_AT_STAGE"}, {"device.disconnect", "DEVICE_BUSY"},
	} {
		c := r.command(tc.name, message{"operationId": update.text("operationId")})
		r.accept(c)
		read(c.text("id"))
	}
	if op := r.a.Snapshot().ActiveOperation; op.Stage != "transferring" && op.Stage != "starting" {
		t.Fatal(op)
	}
	waited := make(chan struct{})
	go func() { r.a.WaitFlash(); close(waited) }()
	r.h.set(func() { r.h.write = nil })
	close(gate)
	read(update.text("id"))
	<-waited
	if end["kind"] != "result" || end["result"].(message)["transferred"] != true || end["result"].(message)["runningFirmwareConfirmed"] != false {
		t.Fatal(end)
	}
	first, last := progress[0], progress[len(progress)-1]
	if first["stage"] != "starting" || first["bytesDone"] != 0.0 || first["bytesTotal"] != 20000.0 || last["stage"] != "transfer_complete" || len(progress) > 50 /* 82 chunks */ {
		t.Fatal(first, last, len(progress))
	}
	if state := r.scale.State(); state.ImageSHA256 != digest(img) {
		t.Fatal(state)
	}
	r.settle()
	if journal(t, r.dir)["state"] != "complete" || !r.logged("firmware.install: transfer_complete (20000/20000, 100.0%)") {
		t.Fatal(journal(t, r.dir))
	}
	// The identity is gone with the old firmware.
	if r.a.Snapshot().Device != nil {
		t.Fatal("identity kept")
	}
}

func TestAnUpdateThatBreaksAfterStartHasAnUnknownOutcome(t *testing.T) {
	r := newRig(t, wppsim.Options{Faults: wppsim.Faults{DisconnectAfter: 1000}})
	r.probed()
	a := r.upload("WBS06", image('c', 20000))
	m := r.fails("OTA outcome is unknown", "firmware.install", install(a, "FLASH UNKNOWN"))
	if m["code"] != "OTA_OUTCOME_UNKNOWN" || m["retryable"] != false || !r.logged("firmware.install failed: ") {
		t.Fatal(m)
	}
	if j := journal(t, r.dir); j["state"] != "failed" || j["error"].(message)["code"] != "OTA_OUTCOME_UNKNOWN" {
		t.Fatal(j)
	}
}

func TestAnImageThatNoLongerPassesAndAJournalThatCannotBeWritten(t *testing.T) {
	var broken atomic.Bool
	r := newRig(t, wppsim.Options{}, func(c *Config) {
		c.Inspect = func(data []byte, model string) (patch.Report, error) {
			if broken.Load() {
				return patch.Report{}, errors.New("Image went bad")
			}
			return inspect(data, model)
		}
	})
	r.probed()
	a := r.upload("WBS06", image('c', 20000))
	broken.Store(true)
	r.fails("Image went bad", "firmware.install", install(a, "FLASH UNKNOWN"))
	broken.Store(false)
	path := filepath.Join(r.dir, "last-ota.json")
	block := func() {
		if err := os.RemoveAll(path); err != nil {
			t.Error(err)
		}
		if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
			t.Error(err)
		}
	}
	block()
	r.fails("last-ota.json", "firmware.install", install(a, "FLASH UNKNOWN"))
	if !r.logged("Could not write the firmware-operation journal") {
		t.Fatal("not logged")
	}
	// It breaks after START: the transfer goes on.
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	r.h.set(func() {
		r.h.write = func(_ context.Context, data []byte) error {
			if isCommand(data, 0x401) {
				block()
			}
			return nil
		}
	})
	r.result("firmware.install", install(a, "FLASH UNKNOWN"))
}

func TestCloseEndsTheOperationAndTheLink(t *testing.T) {
	r := newRig(t, wppsim.Options{})
	r.connect()
	blocked := make(chan struct{}, 1)
	r.h.set(func() {
		r.h.write = func(ctx context.Context, _ []byte) error { blocked <- struct{}{}; <-ctx.Done(); return ctx.Err() }
	})
	r.accept(r.command("device.probe", nil))
	<-blocked
	r.a.Close()
	if r.a.Snapshot().ActiveOperation.State != "cancelled" {
		t.Fatal(r.a.Snapshot())
	}
	for r.a.Snapshot().State != "disconnected" {
		r.until("snapshot")
	}
}

func TestOldCommandsAndEventsAreForgotten(t *testing.T) {
	r := newRig(t, wppsim.Options{})
	first := r.command("artifact.discard", nil)
	r.accept(first)
	r.settle()
	for range maxHistory {
		r.accept(r.command("artifact.discard", nil))
		r.settle()
	}
	r.a.mu.Lock()
	history, queued := len(r.a.history), len(r.a.queue)
	r.a.mu.Unlock()
	if history != maxHistory || queued != maxQueue {
		t.Fatal(history, queued)
	}
	r.a.Drain()
	if r.a.Unsent() != 0 {
		t.Fatal(r.a.Unsent())
	}
	r.accept(r.command("bridge.describe", nil))
	r.next()
	if r.a.Unsent() != 1 {
		t.Fatal(r.a.Unsent())
	}
	r.a.Sent()
	if r.a.Unsent() != 0 {
		t.Fatal(r.a.Unsent())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.a.Next(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	r.fails("Unknown operation", "operation.get", message{"operationId": first.text("operationId")})
}

func TestNewReadsTheJournal(t *testing.T) {
	for name, tc := range map[string]struct {
		journal, warning string
	}{
		"running":  {`{"state":"running"}`, "did not finish"},
		"prepared": {`{"state":"prepared"}`, "did not finish"},
		"complete": {`{"state":"complete"}`, ""},
		"broken":   {`{`, "Could not read"},
		"folder":   {"", "Could not read"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "last-ota.json")
			var err error
			if tc.journal == "" {
				err = os.Mkdir(path, 0o700)
			} else {
				err = os.WriteFile(path, []byte(tc.journal), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			var logs []string
			if _, err := New(Config{StateDir: dir, Logf: func(f string, _ ...any) { logs = append(logs, f) }}); err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(logs, " "); (tc.warning == "") != (got == "") || !strings.Contains(got, tc.warning) {
				t.Fatal(got)
			}
		})
	}
}

func TestDefaultsFollowYOW(t *testing.T) {
	a, err := New(Config{StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.Logf("nothing listens")
	a.cfg.OnChange()
	s := a.Snapshot()
	if s.OS != systemName(runtime.GOOS) || s.HelperVersion != "0.6.0" || a.cfg.Inspect == nil || a.cfg.ScanStopWait != 5*time.Second || a.cfg.CloseWait != time.Second {
		t.Fatal(s)
	}
	for goos, want := range map[string]string{"linux": "Linux", "darwin": "Darwin", "windows": "Windows", "plan9": "plan9"} {
		if systemName(goos) != want {
			t.Error(goos)
		}
	}
	for system, want := range map[string][]string{"Darwin": {"CoreBluetooth", "IOBluetooth"}, "Linux": {"BlueZ GATT", "BlueZ RFCOMM"}, "Windows": {}} {
		if !reflect.DeepEqual(systemBackends(system), want) {
			t.Error(system)
		}
	}
	for in, want := range map[string]string{"a/b/fw.bin": "fw.bin", "fw.bin/": "fw.bin", "": "", ".": "", "..": ".."} {
		if baseName(in) != want {
			t.Error(in, baseName(in))
		}
	}
	if _, err := New(Config{StateDir: filepath.Join(os.DevNull, "x")}); err == nil {
		t.Fatal("a state directory inside a file")
	}
}

func TestWriteFileReplacesTheWholeFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "file")
	for _, content := range []string{"one", "two"} {
		if err := WriteFile(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	info, err2 := os.Stat(path)
	if err != nil || err2 != nil || string(b) != "two" || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatal(string(b), err, err2, info.Mode())
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "sub")); len(entries) != 1 {
		t.Fatal("a temporary file is left")
	}
	if WriteFile(filepath.Join(path, "inside", "file"), nil) == nil {
		t.Fatal("a directory inside a file")
	}
	if WriteFile(filepath.Join(dir, "sub"), nil) == nil {
		t.Fatal("over a directory")
	}
	if runtime.GOOS == "linux" && WriteFile("/proc/dexafix-test", nil) == nil {
		t.Fatal("where nothing can be made")
	}
}

func TestAScanKeepsTheStrongestScales(t *testing.T) {
	r := newRig(t, wppsim.Options{Model: "WBS06"})
	r.h.set(func() {
		r.h.scan = func(_ context.Context, found func(scale.Candidate)) (bool, error) {
			found(scale.Candidate{DeviceID: "no-signal"})
			for i := range maxCandidates + 10 {
				rssi := -100 + i
				found(scale.Candidate{DeviceID: fmt.Sprint(i), RSSI: &rssi})
			}
			weak := -120
			found(scale.Candidate{DeviceID: "too-weak", RSSI: &weak})
			return true, nil
		}
	})
	scan := r.command("device.scan.start", message{"model": "WBS06", "durationSeconds": 1})
	r.accept(scan)
	got := r.end(scan)["result"].(message)["candidates"].([]any)
	ids := map[string]bool{}
	for _, c := range got {
		ids[c.(message)["deviceId"].(string)] = true
	}
	// The one without a signal and the ten weakest made room.
	if len(got) != maxCandidates || ids["no-signal"] || ids["too-weak"] || ids["9"] || !ids["10"] || !ids[fmt.Sprint(maxCandidates+9)] {
		t.Fatal(len(got), ids)
	}
}

func TestTheComputerIsKeptAwakeForAnUpdate(t *testing.T) {
	for name, refused := range map[string]error{"held": nil, "refused": errors.New("no inhibitor")} {
		t.Run(name, func(t *testing.T) {
			var held, released, during atomic.Int64
			r := newRig(t, wppsim.Options{}, func(c *Config) {
				c.KeepAwake = func() (func(), error) {
					if refused != nil {
						return nil, refused
					}
					held.Add(1)
					return func() { released.Add(1) }, nil
				}
			})
			r.probed()
			a := r.upload("WBS06", image('c', 2000))
			r.h.set(func() {
				r.h.write = func(context.Context, []byte) error {
					during.Store(held.Load() - released.Load())
					return nil
				}
			})
			r.result("firmware.install", install(a, "FLASH UNKNOWN"))
			want := int64(1)
			if refused != nil {
				want = 0
				if !r.logged("Could not keep the computer awake") {
					t.Fatal("not logged")
				}
			}
			if during.Load() != want || held.Load() != want || released.Load() != want {
				t.Fatal(during.Load(), held.Load(), released.Load())
			}
		})
	}
}
