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
	mu      sync.Mutex
	pin     yowprofile.Image
	image   []byte // the stored patched image
	on      bool
	saved   [][]byte
	sent    int
	planned int
	during  func() // runs once within the next Plan
	// unreadable: Load fails
	unreadable bool
	failure    error // of Save
	// for a DexaFix bridge
	wantErr, stateErr error
	stuck             bool // Want does not answer
	states            []FirmwareState
}

func pinOf(data []byte, version int) yowprofile.Image {
	sum := sha256.Sum256(data)
	return yowprofile.Image{Version: version, Size: len(data), SHA256: hex.EncodeToString(sum[:])}
}

func (s *shelf) Plan(_ context.Context, _ Actor, model string) (FirmwarePlan, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.planned++
	if during := s.during; during != nil {
		s.during = nil
		s.mu.Unlock()
		during()
		s.mu.Lock()
	}
	return FirmwarePlan{Pin: s.pin, Stored: s.image != nil}, s.on && model == "WBS13"
}

// Want and State are what a DexaFix bridge's firmware.generate asks: wanted, then the states of
// State, the last of them again and again.
func (s *shelf) Want(ctx context.Context, _ Actor, _ string) (FirmwarePlan, error) {
	if s.stuck {
		<-ctx.Done()
		return FirmwarePlan{}, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return FirmwarePlan{Pin: s.pin}, s.wantErr
}

func (s *shelf) State(ctx context.Context, _ string) (FirmwareState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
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

func (s *shelf) Load(context.Context, string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unreadable {
		return nil, errors.New("no image")
	}
	return s.image, nil
}

func (s *shelf) Save(_ context.Context, _ Actor, _ string, image []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = append(s.saved, image)
	return s.failure
}

func (s *shelf) Sent(context.Context, Actor, string, yowprofile.Image) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent++
}

func (s *shelf) counts() (saved, sent int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.saved), s.sent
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

func newFlow(t *testing.T, tm Timings, stored bool) *flow {
	t.Helper()
	f := &flow{t: t, r: newRig(t, tm), shelf: &shelf{pin: pinOf(testImage, 103), on: true}}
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
	return c
}

func (f *flow) result(c map[string]any, result any) {
	f.bridge.send(event("result", c["id"].(string), c["name"].(string), "result", result))
}

func (f *flow) refuse(c map[string]any, message string) {
	f.bridge.send(event("error", c["id"].(string), c["name"].(string), "error", map[string]any{"code": "OPERATION_FAILED", "message": message}))
}

// made answers a generate with an image of a size and hash.
func (f *flow) made(c map[string]any, sha string, size int) {
	f.result(c, map[string]any{"artifactId": "art", "model": "WBS13", "sha256": sha, "size": size, "classification": "known_release"})
}

// chunks takes the transfer up to the finish of it, which it returns.
func (f *flow) chunks() map[string]any {
	f.t.Helper()
	begin := f.take("artifact.begin")
	p := begin["parameters"].(map[string]any)
	if p["sha256"] != f.shelf.pin.SHA256 || int(p["size"].(float64)) != len(testImage) || p["filename"] != "wbs13_yow_103.bin" {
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
	if events[0]["kind"] != "accepted" || !slices.Equal(stages(events), []string{stageSending}) {
		t.Fatalf("%v", events)
	}
	if saved, sent := f.shelf.counts(); saved != 0 || sent != 1 {
		t.Fatal(saved, sent)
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

// Whatever goes wrong while the image is sent, the bridge gets the command as it came.
func TestABridgeThatDoesNotTakeTheImageMakesItItself(t *testing.T) {
	begun := func(f *flow) {
		f.result(f.take("artifact.begin"), map[string]any{"transferId": "t1"})
	}
	for name, script := range map[string]func(*flow){
		"refused":        func(f *flow) { f.refuse(f.take("artifact.begin"), "Invalid firmware upload declaration") },
		"no transfer id": func(f *flow) { f.result(f.take("artifact.begin"), map[string]any{}) },
		"busy for good": func(f *flow) {
			for range busyRetries {
				f.refuse(f.take("artifact.begin"), "DEVICE_BUSY: another operation is in progress")
			}
		},
		"a chunk refused": func(f *flow) { begun(f); f.refuse(f.take("artifact.chunk"), "Upload offset mismatch") },
		"a lost place":    func(f *flow) { begun(f); f.result(f.take("artifact.chunk"), map[string]any{"nextOffset": 1}) },
		"finish refused": func(f *flow) {
			f.refuse(f.chunks(), "Firmware upload length/hash mismatch")
		},
		"another hash": func(f *flow) {
			f.result(f.chunks(), map[string]any{"artifactId": "a", "sha256": pinOf(nil, 0).SHA256})
		},
		"silence": func(f *flow) { f.take("artifact.begin") },
	} {
		t.Run(name, func(t *testing.T) {
			tm := patient
			if name == "silence" {
				tm.Transfer = 50 * time.Millisecond
			}
			f := newFlow(t, tm, true)
			f.generate()
			script(f)
			c := f.take("firmware.generate")
			if c["id"] != "g" || c["replyTo"] != f.client {
				t.Fatalf("%v", c)
			}
			f.made(c, f.shelf.pin.SHA256, len(testImage))
			if f.end("g")["kind"] != "result" {
				t.Fatal("no result")
			}
			if saved, sent := f.shelf.counts(); saved != 0 || sent != 0 {
				t.Fatal("a stored image was saved or counted as sent", saved, sent)
			}
		})
	}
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

func TestAnImageTheBridgeMadeIsKeptBeforeThePanelHearsOfIt(t *testing.T) {
	f := newFlow(t, patient, false)
	f.generate()
	gen := f.take("firmware.generate")
	f.made(gen, f.shelf.pin.SHA256, len(testImage))
	read := f.take("artifact.read")
	f.generate() // a retransmission is the command being answered
	if err := f.command("other", "device.probe", `{}`); !errors.Is(err, ErrTransferring) {
		t.Fatal(err)
	}
	for offset := 0; ; {
		p := read["parameters"].(map[string]any)
		if p["artifactId"] != "art" || int(p["offset"].(float64)) != offset {
			t.Fatalf("%v", p)
		}
		part := testImage[offset:min(offset+chunkBytes, len(testImage))]
		offset += len(part)
		f.result(read, map[string]any{"dataBase64": base64.StdEncoding.EncodeToString(part), "nextOffset": offset, "done": offset == len(testImage)})
		if offset == len(testImage) {
			break
		}
		read = f.take("artifact.read")
	}
	events := f.events("g")
	if events[len(events)-1]["kind"] != "result" || !slices.Equal(stages(events), []string{stageSaving}) {
		t.Fatalf("%v", events)
	}
	if saved, _ := f.shelf.counts(); saved != 1 || !bytes.Equal(f.shelf.saved[0], testImage) {
		t.Fatal(saved)
	}
}

// Only the pinned bytes are kept, and the result is passed on whatever becomes of the copy.
func TestAnImageThatIsNotThePinnedOneIsNotKept(t *testing.T) {
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	other := bytes.Repeat([]byte{'x'}, len(testImage))
	reply := func(f *flow, data string, next int, done bool) {
		f.result(f.take("artifact.read"), map[string]any{"dataBase64": data, "nextOffset": next, "done": done})
	}
	for name, script := range map[string]func(*flow){
		"refused":       func(f *flow) { f.refuse(f.take("artifact.read"), "Unknown artifact") },
		"not an object": func(f *flow) { f.result(f.take("artifact.read"), map[string]any{"nextOffset": "x"}) },
		"not base64":    func(f *flow) { reply(f, "!!!", 1, true) },
		"empty":         func(f *flow) { reply(f, "", 0, true) },
		"too large a piece": func(f *flow) {
			reply(f, b64(testImage[:chunkBytes+1]), chunkBytes+1, false)
		},
		"a wrong offset": func(f *flow) { reply(f, b64(testImage[:10]), 11, false) },
		"short":          func(f *flow) { reply(f, b64(testImage[:10]), 10, true) },
		"too long": func(f *flow) {
			for offset := 0; offset < len(testImage); offset += chunkBytes {
				n := min(offset+chunkBytes, len(testImage))
				reply(f, b64(testImage[offset:n]), n, false)
			}
			reply(f, b64([]byte("more")), len(testImage)+4, false)
		},
		"another image": func(f *flow) {
			for offset := 0; offset < len(other); offset += chunkBytes {
				n := min(offset+chunkBytes, len(other))
				reply(f, b64(other[offset:n]), n, n == len(other))
			}
		},
		"endless": func(f *flow) {
			for i := range 2*(len(testImage)/chunkBytes) + 8 {
				reply(f, b64(testImage[i:i+1]), i+1, false)
			}
		},
		"silence": func(f *flow) { f.take("artifact.read") },
		"cancelled": func(f *flow) {
			f.take("artifact.read")
			if err := f.command("c", "operation.cancel", `{"operationId":"o-g"}`); err != nil {
				f.t.Fatal(err)
			}
		},
		"the bridge gone": func(f *flow) { f.take("artifact.read"); f.bridge.ws.CloseNow() },
	} {
		t.Run(name, func(t *testing.T) {
			tm := patient
			if name == "silence" {
				tm.Transfer = 50 * time.Millisecond
			}
			f := newFlow(t, tm, false)
			f.generate()
			f.made(f.take("firmware.generate"), f.shelf.pin.SHA256, len(testImage))
			script(f)
			if f.end("g")["kind"] != "result" {
				t.Fatal("the result was not passed on")
			}
			if saved, _ := f.shelf.counts(); saved != 0 {
				t.Fatal("kept")
			}
		})
	}
}

func TestAFailedSaveStillGivesTheResult(t *testing.T) {
	f := newFlow(t, patient, false)
	f.shelf.failure = errFault
	f.generate()
	f.made(f.take("firmware.generate"), f.shelf.pin.SHA256, len(testImage))
	for offset := 0; offset < len(testImage); offset += chunkBytes {
		n := min(offset+chunkBytes, len(testImage))
		f.result(f.take("artifact.read"), map[string]any{"dataBase64": base64.StdEncoding.EncodeToString(testImage[offset:n]), "nextOffset": n, "done": n == len(testImage)})
	}
	if f.end("g")["kind"] != "result" {
		t.Fatal("no result")
	}
}

func TestOtherResultsOfAGenerateAreNotRead(t *testing.T) {
	for name, answer := range map[string]func(*flow, map[string]any){
		"another hash": func(f *flow, c map[string]any) { f.made(c, pinOf(nil, 0).SHA256, len(testImage)) },
		"another size": func(f *flow, c map[string]any) { f.made(c, f.shelf.pin.SHA256, 7) },
		"no id": func(f *flow, c map[string]any) {
			f.result(c, map[string]any{"sha256": f.shelf.pin.SHA256, "size": len(testImage)})
		},
		"a failure": func(f *flow, c map[string]any) { f.refuse(c, "no network") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFlow(t, patient, false)
			f.generate()
			answer(f, f.take("firmware.generate"))
			f.end("g")
			f.idle()
			if err := f.command("after", "device.probe", `{}`); err != nil {
				t.Fatal(err)
			}
			f.take("device.probe")
		})
	}
}

func TestWithTheStoreOffTheGenerateOnlyGoesToTheBridge(t *testing.T) {
	f := newFlow(t, patient, true)
	f.shelf.on = false
	f.generate()
	f.made(f.take("firmware.generate"), f.shelf.pin.SHA256, len(testImage))
	f.end("g")
	f.idle()
}

// A full queue of the bridge ends a transfer, and nothing stays pending.
func TestATransferThatCannotBeQueuedEnds(t *testing.T) {
	r := newRig(t, patient)
	s := &shelf{pin: pinOf(testImage, 103), image: testImage, on: true}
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
	for _, stored := range []bool{true, false} {
		f := newFlow(t, patient, stored)
		f.generate()
		if stored {
			f.take("artifact.begin")
		} else {
			f.made(f.take("firmware.generate"), f.shelf.pin.SHA256, len(testImage))
			f.take("artifact.read")
		}
		f.r.b.Close() // returns: the transfer's goroutine ended
	}
}

// The simulator takes a stored image and installs it as a known release; it gives the image it made
// for a copy.
func TestTheSimulatorTakesAndGivesAnImage(t *testing.T) {
	for _, stored := range []bool{true, false} {
		r := newRig(t, patient)
		scale, err := scalesim.New(scalesim.WBS13, "24:E4:2F:00:00:01", "0123456789abcdef")
		if err != nil {
			t.Fatal(err)
		}
		image := bridgesim.Image("WBS13", scale.Firmware)
		s := &shelf{pin: pinOf(image, scale.Firmware), on: true}
		if stored {
			s.image = image
		}
		r.b.cfg.Firmware = s
		r.srv.Config.Handler.(*http.ServeMux).HandleFunc("/api/bridge/socket", func(w http.ResponseWriter, q *http.Request) {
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
			t.Fatalf("stored %v: %v", stored, last)
		}
		saved, sent := s.counts()
		if stored && sent != 1 || !stored && saved != 1 {
			t.Fatal(stored, saved, sent)
		}
		cancel()
		sock.Close()
		<-done
	}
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

func (s *shelf) plans() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.planned
}

// A command that is refused or already sent does not make the store be asked, which would queue a
// download and read its tables on the path of the bridge's messages.
func TestTheStoreIsOnlyAskedAboutACommandThatWillBeTaken(t *testing.T) {
	f := newFlow(t, patient, false)
	f.generate()
	f.take("firmware.generate")
	f.generate() // the same again
	if err := f.command("g", "firmware.generate", `{"model":"WBS06"}`); !errors.Is(err, ErrReused) {
		t.Fatal(err)
	}
	if n := f.shelf.plans(); n != 1 {
		t.Fatal("asked", n)
	}

	f = newFlow(t, patient, true)
	f.generate()
	f.take("artifact.begin")
	f.generate()
	if err := f.command("g2", "firmware.generate", `{"model":"WBS13"}`); !errors.Is(err, ErrTransferring) {
		t.Fatal(err)
	}
	if n := f.shelf.plans(); n != 1 {
		t.Fatal("asked", n)
	}
}

// The store is asked without the lock, so what another command did meanwhile still counts.
func TestACommandIsLookedAtAgainAfterTheStore(t *testing.T) {
	f := newFlow(t, patient, true)
	var first error
	f.shelf.during = func() {
		first = f.r.b.Command(context.Background(), admin, command(t, f.client, "g", "firmware.generate", `{"model":"WBS13"}`))
	}
	if err := f.command("g2", "firmware.generate", `{"model":"WBS13"}`); !errors.Is(err, ErrTransferring) || first != nil {
		t.Fatal(first, err)
	}
}

func TestAStoredImageThatCannotBeReadIsMadeByTheBridgeAndKept(t *testing.T) {
	f := newFlow(t, patient, true)
	f.shelf.unreadable = true
	f.generate()
	f.made(f.take("firmware.generate"), f.shelf.pin.SHA256, len(testImage))
	f.take("artifact.read")
}

// A stop or a new bridge that comes after the send failed, and before the command is handed over,
// keeps it from the bridge.
func TestACommandStoppedBeforeItIsHandedOverIsNotSent(t *testing.T) {
	for code, happen := range map[string]func(*flow, *transfer){
		"CANCELLED": func(f *flow, _ *transfer) {
			if err := f.command("c", "operation.cancel", `{"operationId":"o-g"}`); err != nil {
				t.Error(err)
			}
		},
		"BRIDGE_DISCONNECTED": func(f *flow, tr *transfer) {
			f.r.b.mu.Lock()
			defer f.r.b.mu.Unlock()
			tr.h.line.transfer = nil
		},
	} {
		t.Run(code, func(t *testing.T) {
			f := newFlow(t, patient, true)
			h := f.r.b.localHelper(admin.holder())
			g := command(t, f.client, "g", "firmware.generate", `{"model":"WBS13"}`)
			f.r.b.mu.Lock()
			f.r.b.startTransfer(h, g, time.Minute, func(tr *transfer) {
				happen(f, tr)
				f.r.b.handOver(tr, nil)
			})
			f.r.b.mu.Unlock()
			if e, _ := f.end("g")["error"].(map[string]any); e["code"] != code {
				t.Fatalf("%v", e)
			}
			f.idle()
			if err := f.command("after", "device.probe", `{}`); err != nil {
				t.Fatal(err)
			}
			f.take("device.probe") // the first thing the bridge gets
		})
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
	f := newOwnFlow(t, Timings{}, false, working)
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
