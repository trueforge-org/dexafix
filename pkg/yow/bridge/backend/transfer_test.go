package bridgebackend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
)

// shelf is a firmware store of one model.
type shelf struct {
	mu    sync.Mutex
	pin   yowprofile.Image
	image []byte // the stored patched image
	sent  int
	refs  []string // what each call was asked for, as "want=ref" and so on
	// unreadable: Load fails
	unreadable        bool
	wantErr, stateErr error
	stuck             bool // Want does not answer
	states            []FirmwareState
}

func (s *shelf) note(what, ref string) { s.refs = append(s.refs, what+"="+ref) }

func pinOf(data []byte, version int) yowprofile.Image {
	sum := sha256.Sum256(data)
	return yowprofile.Image{Version: version, Size: len(data), SHA256: hex.EncodeToString(sum[:])}
}

// Want and State are what a firmware.generate asks: wanted, then the states of State, the last of
// them again and again.
func (s *shelf) Want(ctx context.Context, _ Actor, model, ref string) (FirmwarePlan, error) {
	if s.stuck {
		<-ctx.Done()
		return FirmwarePlan{}, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.note("want "+model, ref)
	return FirmwarePlan{Pin: s.pin}, s.wantErr
}

func (s *shelf) State(ctx context.Context, model, ref string) (FirmwareState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.note("state "+model, ref)
	if s.stateErr != nil {
		return FirmwareState{}, s.stateErr
	}
	st := FirmwareState{Stored: s.image != nil, Stock: s.image != nil}
	if len(s.states) > 0 {
		st = s.states[0]
		if len(s.states) > 1 {
			s.states = s.states[1:]
		}
	}
	return st, ctx.Err()
}

func (s *shelf) set(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func (s *shelf) Load(_ context.Context, model, ref string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.note("load "+model, ref)
	if s.unreadable {
		return nil, errors.New("no image")
	}
	return s.image, nil
}

func (s *shelf) Sent(_ context.Context, _ Actor, model, ref string, _ yowprofile.Image) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.note("sent "+model, ref)
	s.sent++
}

func (s *shelf) counts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sent
}

// a firmware of 2.5 chunks
var testImage = bytes.Repeat([]byte("yow-firmware-bytes."), 4300)

type flow struct {
	t      *testing.T
	r      *rig
	shelf  *shelf
	bridge *peer // a bridge written by the test; nil with a simulator
	panel  *peer
	client string
}

var patient = Timings{Fast: 2 * time.Millisecond, Medium: 2 * time.Millisecond, Idle: 2 * time.Millisecond, Sync: 2 * time.Millisecond, Busy: time.Millisecond}

func newFlow(t *testing.T, tm Timings, stored bool, states ...FirmwareState) *flow {
	t.Helper()
	tm.Fast, tm.Medium, tm.Idle, tm.Sync = patient.Fast, patient.Medium, patient.Idle, patient.Sync
	if tm.Poll == 0 {
		tm.Poll = time.Millisecond
	}
	f := &flow{t: t, r: newRig(t, tm), shelf: &shelf{pin: pinOf(testImage, 103), states: states}}
	if stored {
		f.shelf.image = testImage
	}
	f.r.b.cfg.Firmware = f.shelf
	f.bridge = f.r.bridge("a")
	f.panel, f.client = f.r.panel()
	return f
}

func (f *flow) command(id, name, params string) error {
	f.t.Helper()
	return f.r.b.Command(context.Background(), admin, command(f.t, f.client, id, name, params))
}

func (f *flow) generate() {
	f.t.Helper()
	if err := f.command("g", "firmware.generate", `{"model":"WBS13"}`); err != nil {
		f.t.Fatal(err)
	}
}

// take is the next command the bridge was sent, which must be name.
func (f *flow) take(name string) map[string]any {
	f.t.Helper()
	c := f.bridge.next("command")
	if c["name"] != name {
		f.t.Fatalf("the bridge got %v, want %s", c["name"], name)
	}
	// Whatever the server sends, its own commands too, must keep the contract the bridge checks.
	raw, _ := json.Marshal(c["parameters"])
	if err := bridgeproto.ValidateParameters(name, raw); err != nil {
		f.t.Fatalf("the bridge would refuse %s %s: %v", name, raw, err)
	}
	return c
}

func (f *flow) result(c map[string]any, result any) {
	f.bridge.send(event("result", c["id"].(string), c["name"].(string), "result", result))
}

func (f *flow) refuse(c map[string]any, message string) {
	f.bridge.send(event("error", c["id"].(string), c["name"].(string), "error", map[string]any{"code": "OPERATION_FAILED", "message": message}))
}

// chunks takes the transfer up to the finish of it, which it returns.
func (f *flow) chunks() map[string]any {
	f.t.Helper()
	return f.chunksNamed("wbs13_yow_103.bin")
}

func (f *flow) chunksNamed(filename string) map[string]any {
	f.t.Helper()
	return f.chunksOf(f.take("artifact.begin"), filename)
}

func (f *flow) chunksOf(begin map[string]any, filename string) map[string]any {
	f.t.Helper()
	p := begin["parameters"].(map[string]any)
	if p["sha256"] != f.shelf.pin.SHA256 || int(p["size"].(float64)) != len(testImage) || p["filename"] != filename {
		f.t.Fatalf("begin: %v", p)
	}
	f.result(begin, map[string]any{"transferId": "t1", "nextOffset": 0})
	var got []byte
	for len(got) < len(testImage) {
		c := f.take("artifact.chunk")
		p := c["parameters"].(map[string]any)
		part, err := base64.StdEncoding.DecodeString(p["dataBase64"].(string))
		if err != nil || int(p["offset"].(float64)) != len(got) || len(part) > chunkBytes || p["transferId"] != "t1" {
			f.t.Fatalf("chunk at %v: %v", p["offset"], err)
		}
		got = append(got, part...)
		// The bridge tells of its own work, which no panel hears.
		f.bridge.send(event("accepted", c["id"].(string), "artifact.chunk", "progress", map[string]any{"stage": "secret-srv-stage"}))
		f.result(c, map[string]any{"nextOffset": len(got)})
		f.bridge.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "snapshot", "snapshot": map[string]any{
			"state": "connected", "activeOperation": map[string]any{"operationId": c["id"], "name": "artifact.chunk", "state": "complete"}}})
	}
	if !bytes.Equal(got, testImage) {
		f.t.Fatal("another image arrived")
	}
	return f.take("artifact.finish")
}

// events are the panel's messages about a command, up to its end.
func (f *flow) events(id string) []map[string]any {
	f.t.Helper()
	var out []map[string]any
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m, open := <-f.panel.msgs:
			if !open {
				f.t.Fatal("the panel closed")
			}
			raw, _ := json.Marshal(m)
			if bytes.Contains(raw, []byte(serverPrefix)) || bytes.Contains(raw, []byte("secret-srv-stage")) {
				f.t.Fatalf("the panel heard of the server's commands: %s", raw)
			}
			if m["id"] != id {
				continue
			}
			out = append(out, m)
			if m["kind"] == "result" || m["kind"] == "error" {
				return out
			}
		case <-deadline:
			f.t.Fatalf("no end of %s: %v", id, out)
		}
	}
}

func (f *flow) end(id string) map[string]any {
	f.t.Helper()
	all := f.events(id)
	return all[len(all)-1]
}

func (f *flow) idle() {
	f.t.Helper()
	wait(f.t, func() bool {
		f.r.b.mu.Lock()
		defer f.r.b.mu.Unlock()
		l := f.r.b.lineOf(admin.holder())
		return l == nil || l.transfer == nil
	})
}

func stages(events []map[string]any) []string {
	var out []string
	for _, e := range events {
		if p, ok := e["progress"].(map[string]any); ok {
			out = append(out, p["stage"].(string))
		}
	}
	return slices.Compact(out)
}

func TestAStoredImageIsSentToTheBridgeAndTheGenerateIsAnswered(t *testing.T) {
	f := newFlow(t, patient, true)
	f.generate()
	if err := f.command("other", "device.probe", `{}`); !errors.Is(err, ErrTransferring) {
		t.Fatal(err)
	}
	f.generate()                                                                              // the same command again does nothing
	if err := f.command(serverPrefix+"x", "device.probe", `{}`); !errors.Is(err, ErrReused) { // the server's ids
		t.Fatal(err)
	}
	finish := f.chunks()
	f.result(finish, map[string]any{"artifactId": "art-1", "model": "WBS13", "sha256": f.shelf.pin.SHA256, "size": len(testImage), "classification": "known_release", "secret": "no"})
	events := f.events("g")
	last := events[len(events)-1]
	res, _ := last["result"].(map[string]any)
	if last["kind"] != "result" || last["name"] != "firmware.generate" || res["artifactId"] != "art-1" || res["classification"] != "known_release" || res["secret"] != nil {
		t.Fatalf("%v", last)
	}
	if events[0]["kind"] != "progress" || !slices.Equal(stages(events), []string{stageSending}) {
		t.Fatalf("%v", events)
	}
	if sent := f.shelf.counts(); sent != 1 {
		t.Fatal("sent", sent)
	}
	f.idle()
	if err := f.command("after", "device.probe", `{}`); err != nil {
		t.Fatal(err)
	}
	f.take("device.probe")
}

func TestDescribeAndOtherCancelsStillReachTheBridgeDuringATransfer(t *testing.T) {
	f := newFlow(t, patient, true)
	f.generate()
	f.take("artifact.begin")
	if err := f.command("d", "bridge.describe", `{}`); err != nil {
		t.Fatal(err)
	}
	if err := f.command("c", "operation.cancel", `{"operationId":"o-elsewhere"}`); err != nil {
		t.Fatal(err)
	}
	d := f.take("bridge.describe")
	f.result(d, map[string]any{"state": "connected", "activeOperation": map[string]any{"operationId": serverPrefix + "1", "name": "artifact.begin"}})
	if res, _ := f.end("d")["result"].(map[string]any); res["state"] != "connected" || res["activeOperation"] != nil {
		t.Fatalf("%v", res)
	}
	f.take("operation.cancel")
}

func TestABusyBridgeIsAskedAgain(t *testing.T) {
	f := newFlow(t, patient, true)
	f.generate()
	f.refuse(f.take("artifact.begin"), "DEVICE_BUSY: another operation is in progress")
	f.result(f.chunks(), map[string]any{"artifactId": "a", "sha256": f.shelf.pin.SHA256})
	if f.end("g")["kind"] != "result" {
		t.Fatal("no result")
	}
}

func TestAPersonCancelsASend(t *testing.T) {
	f := newFlow(t, patient, true)
	f.generate()
	f.take("artifact.begin")
	if err := f.command("c", "operation.cancel", `{"operationId":"o-g"}`); err != nil {
		t.Fatal(err)
	}
	// The two ends come in either order.
	ends := map[string]map[string]any{}
	for len(ends) < 2 {
		m := f.panel.next2("result", "error")
		ends[m["id"].(string)] = m
	}
	if res, _ := ends["c"]["result"].(map[string]any); res["stopped"] != true {
		t.Fatal(ends["c"])
	}
	if e, _ := ends["g"]["error"].(map[string]any); e["code"] != "CANCELLED" {
		t.Fatal(ends["g"])
	}
	f.idle()
}

// next2 is the next message of one of two kinds.
func (p *peer) next2(a, b string) map[string]any {
	p.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m, ok := <-p.msgs:
			if !ok {
				p.t.Fatalf("closed while waiting for %s", a)
			}
			if m["kind"] == a || m["kind"] == b {
				return m
			}
		case <-deadline:
			p.t.Fatalf("no %s", a)
		}
	}
}

func TestATransferEndsWithTheBridge(t *testing.T) {
	for name, cut := range map[string]func(*flow){
		"disconnected": func(f *flow) { f.bridge.ws.CloseNow() },
		"restarted":    func(f *flow) { f.bridge = f.r.bridge("b") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFlow(t, patient, true)
			f.generate()
			f.take("artifact.begin")
			if name == "restarted" { // the lease of the old run is over
				if _, err := f.r.reg.ReleaseRun(context.Background(), "h1", "a", time.Now().Add(time.Hour)); err != nil {
					t.Fatal(err)
				}
			}
			cut(f)
			f.idle()
			if name == "disconnected" {
				if e, _ := f.end("g")["error"].(map[string]any); e["code"] != "BRIDGE_DISCONNECTED" {
					t.Fatalf("%v", e)
				}
				return
			}
			// The new run starts free of it.
			if err := f.command("after", "device.probe", `{}`); err != nil {
				t.Fatal(err)
			}
			f.take("device.probe")
		})
	}
}

// A full queue of the bridge ends a transfer, and nothing stays pending.
func TestATransferThatCannotBeQueuedEnds(t *testing.T) {
	r := newRig(t, patient)
	s := &shelf{pin: pinOf(testImage, 103), image: testImage}
	r.b.cfg.Firmware = s
	h := &helperConn{out: make(chan []byte), line: newLine("h", admin.holder()), ctx: context.Background()}
	if err := r.b.dispatch(h, admin, command(t, clientPrefix(admin.holder())+"x", "g", "firmware.generate", `{"model":"WBS13"}`)); err != nil {
		t.Fatal(err)
	}
	wait(t, func() bool {
		r.b.mu.Lock()
		defer r.b.mu.Unlock()
		return h.line.transfer == nil
	})
	if len(h.line.pending) != 0 {
		t.Fatal(h.line.pending)
	}
	// A broker that stops starts none.
	r.b.Close()
	if err := r.b.dispatch(h, admin, command(t, clientPrefix(admin.holder())+"x", "g2", "firmware.generate", `{"model":"WBS13"}`)); !errors.Is(err, ErrSlowBridge) {
		t.Fatal(err)
	}
}

func TestAServerThatStopsEndsItsTransfers(t *testing.T) {
	f := newFlow(t, patient, true)
	f.generate()
	f.take("artifact.begin")
	f.r.b.Close() // returns: the transfer's goroutine ended
}

// A transfer whose time is up asks nothing more, also while it waits for a busy bridge.
func TestATransferThatIsOverAsksNothing(t *testing.T) {
	r := newRig(t, Timings{Busy: time.Hour})
	over, cancel := context.WithCancel(context.Background())
	cancel()
	h := &helperConn{out: make(chan []byte, 1), line: newLine("h", admin.holder())}
	tr := &transfer{h: h, ctx: over}
	if _, err := r.b.ask(tr, bridgeproto.CmdArtifactRead, nil); !errors.Is(err, context.Canceled) || len(h.out) != 0 {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer stop()
	tr = &transfer{h: h, ctx: ctx, replies: make(chan bridgeproto.Event, 1)}
	busy, err := bridgeproto.ParseEvent([]byte(`{"protocol":"yow.bridge","version":1,"kind":"error","id":"srv-1","operationId":"srv-1","name":"artifact.read","error":{"message":"DEVICE_BUSY: another operation is in progress"}}`))
	if err != nil {
		t.Fatal(err)
	}
	tr.replies <- busy
	if _, err := r.b.ask(tr, bridgeproto.CmdArtifactRead, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

// reload opens another panel of the holder and returns the operation it is shown.
func (f *flow) reload() (*peer, string, map[string]any) {
	f.t.Helper()
	p, code := f.r.dial("/ui")
	if p == nil {
		f.t.Fatal(code)
	}
	ready := p.next("ready")
	snap, _ := ready["snapshot"].(map[string]any)
	op, _ := snap["activeOperation"].(map[string]any)
	return p, ready["clientId"].(string), op
}

func TestAPanelThatOpensDuringTheWaitFollowsAndStopsIt(t *testing.T) {
	f := newFlow(t, Timings{}, false, working)
	f.generate()
	f.stage("accepted", stageStock)
	f.panel.ws.CloseNow()
	p, client, op := f.reload()
	if op["operationId"] != "o-g" || op["name"] != "firmware.generate" || op["state"] != "running" || op["stage"] != stageStock {
		t.Fatalf("%v", op)
	}
	if got := p.next("progress")["progress"].(map[string]any)["stage"]; got != stageStock {
		t.Fatal(got)
	}
	f.client = client
	if err := f.command("c", "operation.cancel", `{"operationId":"o-g"}`); err != nil {
		t.Fatal(err)
	}
	for {
		if e := p.next("error"); e["id"] == "g" {
			if e["error"].(map[string]any)["code"] != "CANCELLED" {
				t.Fatalf("%v", e)
			}
			break
		}
	}
	if _, _, op := f.reload(); op != nil {
		t.Fatalf("still active: %v", op)
	}
}

func TestAPanelThatOpensDuringTheTransferGetsItsResult(t *testing.T) {
	f := newFlow(t, patient, true)
	f.generate()
	begin := f.take("artifact.begin")
	f.panel.ws.CloseNow()
	p, _, op := f.reload()
	if op["stage"] != stageSending || op["bytesTotal"] != float64(len(testImage)) || op["bytesDone"] != float64(0) {
		t.Fatalf("%v", op)
	}
	f.result(begin, map[string]any{"transferId": "t1", "nextOffset": 0})
	for sent := 0; sent < len(testImage); {
		c := f.take("artifact.chunk")
		sent = min(sent+chunkBytes, len(testImage))
		f.result(c, map[string]any{"nextOffset": sent})
	}
	f.result(f.take("artifact.finish"), map[string]any{"artifactId": "art", "model": "WBS13", "sha256": f.shelf.pin.SHA256, "size": len(testImage)})
	if res := p.next("result"); res["id"] != "g" || res["result"].(map[string]any)["artifactId"] != "art" {
		t.Fatalf("%v", res)
	}
}

// The simulator takes the stored image from the server and installs it as a known release.
func TestTheSimulatorTakesTheStoredImage(t *testing.T) {
	r := newRig(t, patient)
	scale, err := scalesim.New(scalesim.WBS13, "24:E4:2F:00:00:01", "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	image := bridgesim.Image("WBS13", scale.Firmware)
	s := &shelf{pin: pinOf(image, scale.Firmware), image: image}
	r.b.cfg.Firmware = s
	r.srv.Config.Handler.(*http.ServeMux).HandleFunc("/api/v1/bridge/socket", func(w http.ResponseWriter, q *http.Request) {
		r.b.ServeBridge(w, q, r.br, r.cred, q.Header.Get(bridgeproto.HeaderRun), func() {})
	})
	sim := bridgesim.New(scale)
	sim.Server, sim.Credential, sim.PingInterval = r.srv.URL, r.cred, -1
	sock, err := sim.Dial(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = sock.Serve(ctx) }()
	f := &flow{t: t, r: r, shelf: s}
	wait(t, func() bool { return r.b.localHelper(admin.holder()) != nil })
	f.panel, f.client = r.panel()
	f.generate()
	last := f.end("g")
	res, _ := last["result"].(map[string]any)
	if last["kind"] != "result" || res["sha256"] != s.pin.SHA256 || res["classification"] != "known_release" {
		t.Fatalf("%v", last)
	}
	if s.counts() != 1 {
		t.Fatal("sent", s.counts())
	}
	cancel()
	sock.Close()
	<-done
}

// failed waits for the error of the generate.
func (f *flow) failed(code, message string, retryable bool) {
	f.t.Helper()
	e := f.panel.next("error")
	got := e["error"].(map[string]any)
	if e["id"] != "g" || got["code"] != code || got["message"] != message || got["retryable"] != retryable {
		f.t.Fatalf("%v", e)
	}
}

// untouched asserts that the next command the bridge gets is the one the test sends now: nothing of
// the generate reached it.
func (f *flow) untouched() {
	f.t.Helper()
	if err := f.command("s", "device.probe", `{}`); err != nil {
		f.t.Fatal(err)
	}
	f.take("device.probe")
}

func (f *flow) stage(kind, stage string) {
	f.t.Helper()
	m := f.panel.next(kind)
	if got := m["progress"].(map[string]any)["stage"]; got != stage {
		f.t.Fatalf("stage %v, want %s", got, stage)
	}
}

const finished = `{"model":"WBS13"}`

var working = FirmwareState{Working: true}

// upload answers the server's commands as the bridge does.
func (f *flow) upload() {
	f.t.Helper()
	finish := f.chunks()
	f.result(finish, map[string]any{"artifactId": "art", "model": "WBS13", "sha256": f.shelf.pin.SHA256, "size": len(testImage), "classification": "known_release"})
}

func TestTheBridgeGetsTheStoredImage(t *testing.T) {
	f := newFlow(t, Timings{}, true)
	f.generate()
	f.stage("progress", stageSending)
	f.upload()
	if res := f.panel.next("result"); res["id"] != "g" || res["result"].(map[string]any)["sha256"] != f.shelf.pin.SHA256 {
		t.Fatalf("%v", res)
	}
	if sent := f.shelf.counts(); sent != 1 {
		t.Fatalf("sent %d", sent)
	}
	f.untouched()
}

// The recipe of firmware.generate is passed on, and another recipe's file name includes it.
func TestTheBridgeGetsTheChosenRecipe(t *testing.T) {
	f := newFlow(t, Timings{}, true)
	if err := f.command("g", "firmware.generate", `{"model":"WBS13","recipe":"1000/yow101"}`); err != nil {
		f.t.Fatal(err)
	}
	if got := strings.Join(f.r.audit, "\n"); !strings.Contains(got, `model="WBS13" recipe="1000/yow101"`) {
		t.Fatalf("audit: %s", got)
	}
	f.stage("progress", stageSending)
	finish := f.chunksNamed("wbs13_1000-yow101_yow_103.bin")
	f.result(finish, map[string]any{"artifactId": "art", "model": "WBS13", "sha256": f.shelf.pin.SHA256, "size": len(testImage), "classification": "known_release"})
	f.panel.next("result")
	f.shelf.mu.Lock()
	defer f.shelf.mu.Unlock()
	if got := strings.Join(f.shelf.refs, ","); !strings.Contains(got, "want WBS13=1000/yow101") || !strings.Contains(got, "state WBS13=1000/yow101") ||
		!strings.Contains(got, "load WBS13=1000/yow101") || !strings.Contains(got, "sent WBS13=1000/yow101") {
		t.Fatalf("refs: %s", got)
	}
}

func TestTheBridgeWaitsForTheWorkers(t *testing.T) {
	f := newFlow(t, Timings{}, false, working, FirmwareState{Stock: true, Working: true})
	f.generate()
	f.stage("accepted", stageStock)
	f.stage("progress", stagePatch)
	f.shelf.set(func() { f.shelf.image, f.shelf.states = testImage, nil })
	f.upload()
	f.panel.next("result")
}

func TestABridgeIsToldWhyThereIsNoImage(t *testing.T) {
	for name, c := range map[string]struct {
		change    func(*shelf)
		code      string
		message   string
		retryable bool
	}{
		"no pin":                        {func(s *shelf) { s.wantErr = ErrNoFirmware }, "FIRMWARE_UNAVAILABLE", ErrNoFirmware.Error(), false},
		"the store fails":               {func(s *shelf) { s.wantErr = errors.New("boom") }, "FIRMWARE_NOT_READY", errStoreRead.Error(), true},
		"the store fails between looks": {func(s *shelf) { s.stateErr = errors.New("boom") }, "FIRMWARE_NOT_READY", errStoreRead.Error(), true},
		"nobody gets the stock":         {func(s *shelf) { s.states = []FirmwareState{{}} }, "FIRMWARE_NOT_READY", errNoStock.Error(), true},
		"nobody patches":                {func(s *shelf) { s.states = []FirmwareState{{Stock: true}} }, "FIRMWARE_NOT_READY", errNoPatch.Error(), true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFlow(t, Timings{}, false)
			f.shelf.set(func() { c.change(f.shelf) })
			f.generate()
			f.failed(c.code, c.message, c.retryable)
			f.untouched()
		})
	}
	t.Run("the store does not answer in time", func(t *testing.T) {
		f := newFlow(t, Timings{Prepare: 50 * time.Millisecond}, false)
		f.shelf.set(func() { f.shelf.stuck = true })
		f.generate()
		f.failed("FIRMWARE_NOT_READY", errStoreRead.Error(), true)
		f.untouched()
	})
	t.Run("the wait is over", func(t *testing.T) {
		f := newFlow(t, Timings{Prepare: 50 * time.Millisecond}, false, working)
		f.generate()
		f.failed("FIRMWARE_NOT_READY", errNoStock.Error(), true)
		f.untouched()
	})
	t.Run("the wait is over between two looks", func(t *testing.T) {
		f := newFlow(t, Timings{Prepare: 50 * time.Millisecond, Poll: time.Minute}, false, working)
		f.generate()
		f.failed("FIRMWARE_NOT_READY", errNoStock.Error(), true)
	})
}

func TestTheBridgeNeverGetsTheCommandWhenTheImageCannotBeSent(t *testing.T) {
	t.Run("the image cannot be read", func(t *testing.T) {
		f := newFlow(t, Timings{}, true)
		f.shelf.set(func() { f.shelf.unreadable = true })
		f.generate()
		f.failed("FIRMWARE_SEND_FAILED", "The server could not send the image to the bridge; try again.", true)
		f.untouched()
	})
	t.Run("the bridge refuses it", func(t *testing.T) {
		f := newFlow(t, Timings{}, true)
		f.generate()
		f.refuse(f.take("artifact.begin"), "no room")
		f.failed("FIRMWARE_SEND_FAILED", "The server could not send the image to the bridge; try again.", true)
		f.untouched()
	})
	t.Run("the bridge begins no transfer", func(t *testing.T) {
		f := newFlow(t, Timings{}, true)
		f.generate()
		f.result(f.take("artifact.begin"), map[string]any{})
		f.failed("FIRMWARE_SEND_FAILED", "The server could not send the image to the bridge; try again.", true)
		f.untouched()
	})
	t.Run("a chunk is refused", func(t *testing.T) {
		f := newFlow(t, Timings{}, true)
		f.generate()
		f.result(f.take("artifact.begin"), map[string]any{"transferId": "t1", "nextOffset": 0})
		f.refuse(f.take("artifact.chunk"), "no room")
		f.failed("FIRMWARE_SEND_FAILED", "The server could not send the image to the bridge; try again.", true)
		f.untouched()
	})
	t.Run("a lost place", func(t *testing.T) {
		f := newFlow(t, Timings{}, true)
		f.generate()
		f.result(f.take("artifact.begin"), map[string]any{"transferId": "t1", "nextOffset": 0})
		f.result(f.take("artifact.chunk"), map[string]any{"nextOffset": 1})
		f.failed("FIRMWARE_SEND_FAILED", "The server could not send the image to the bridge; try again.", true)
		f.untouched()
	})
	t.Run("the finish is refused", func(t *testing.T) {
		f := newFlow(t, Timings{}, true)
		f.generate()
		f.refuse(f.chunks(), "no room")
		f.failed("FIRMWARE_SEND_FAILED", "The server could not send the image to the bridge; try again.", true)
		f.untouched()
	})
	t.Run("the bridge did not take the image", func(t *testing.T) {
		f := newFlow(t, Timings{}, true)
		f.generate()
		f.result(f.chunks(), map[string]any{"artifactId": "", "sha256": f.shelf.pin.SHA256})
		f.failed("FIRMWARE_SEND_FAILED", "The server could not send the image to the bridge; try again.", true)
		f.untouched()
	})
}

func TestTheWaitOfABridgeCanBeStopped(t *testing.T) {
	cancelled := "The operation was cancelled."
	t.Run("cancel", func(t *testing.T) {
		f := newFlow(t, Timings{}, false, working)
		f.generate()
		f.stage("accepted", stageStock)
		if err := f.command("g", "firmware.generate", finished); err != nil {
			t.Fatal("the same command again:", err)
		}
		if err := f.command("x", "device.probe", `{}`); !errors.Is(err, ErrTransferring) {
			t.Fatal(err)
		}
		if err := f.command("c", "operation.cancel", `{"operationId":"o-g"}`); err != nil {
			t.Fatal(err)
		}
		f.failed("CANCELLED", cancelled, true)
		f.untouched()
	})
	t.Run("disconnect from the scale", func(t *testing.T) {
		f := newFlow(t, Timings{}, false, working)
		f.generate()
		f.stage("accepted", stageStock)
		if err := f.command("d", "device.disconnect", `{}`); err != nil {
			t.Fatal(err)
		}
		f.take("device.disconnect")
		f.failed("CANCELLED", cancelled, true)
	})
	t.Run("the bridge reconnects", func(t *testing.T) {
		f := newFlow(t, Timings{}, false, working)
		f.generate()
		f.stage("accepted", stageStock)
		f.r.bridge("a")
		f.failed("BRIDGE_DISCONNECTED", "The bridge was disconnected while the server prepared the image; try again.", true)
	})
	t.Run("the bridge goes while the image is sent", func(t *testing.T) {
		f := newFlow(t, Timings{}, true)
		f.generate()
		f.take("artifact.begin")
		f.r.bridge("a")
		f.failed("BRIDGE_DISCONNECTED", "The bridge was disconnected while the image was sent; try again.", true)
	})
	t.Run("the server stops", func(t *testing.T) {
		f := newFlow(t, Timings{}, false, working)
		f.generate()
		f.stage("accepted", stageStock)
		f.r.b.Close()
		if err := f.r.b.Command(context.Background(), admin, command(t, f.client, "n", "firmware.generate", finished)); !errors.Is(err, ErrDisconnected) {
			t.Fatal(err)
		}
	})
}

// A snapshot of a bridge reaches the panel while the server only waits.
func TestSnapshotsPassWhileTheBridgeWaits(t *testing.T) {
	f := newFlow(t, Timings{}, false, working)
	f.generate()
	f.stage("accepted", stageStock)
	f.bridge.send(map[string]any{"protocol": bridgeproto.Protocol, "version": 1, "kind": "snapshot", "snapshot": map[string]any{"state": "connected"}})
	for {
		m := f.panel.next("connection")
		if s, ok := m["snapshot"].(map[string]any); ok && s["state"] == "connected" {
			return
		}
	}
}
