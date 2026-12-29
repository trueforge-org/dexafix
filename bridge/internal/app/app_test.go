package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	bridgeagent "github.com/trueforge-org/dexafix/pkg/yow/bridge/agent"
	bridgeclient "github.com/trueforge-org/dexafix/pkg/yow/bridge/client"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale/tcpscale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/sleep"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/wppsim"
)

type message = map[string]any

const (
	token      = "invitation-token-that-is-secret"
	credential = "credential-that-is-secret"
)

// server is the DexaFix bridge's door: it exchanges the invitation and takes the socket.
type server struct {
	*httptest.Server
	t       *testing.T
	refuse  atomic.Int32 // a status for every upgrade
	sockets chan *websocket.Conn
	drop    chan struct{}
}

func newServer(t *testing.T) *server {
	s := &server{t: t, sockets: make(chan *websocket.Conn, 10), drop: make(chan struct{})}
	stop := make(chan struct{})
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case bridgeapi.PathExchange:
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), token) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(message{"credential": credential, "helperId": "h1"})
		case bridgeapi.PathSocket:
			if status := s.refuse.Load(); status != 0 {
				w.WriteHeader(int(status))
				return
			}
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			ws.SetReadLimit(1 << 20)
			s.sockets <- ws
			select {
			case <-stop:
			case <-s.drop:
			}
			_ = ws.CloseNow()
		}
	}))
	t.Cleanup(func() { close(stop); s.Close() })
	return s
}

func (s *server) invitation() string {
	b, _ := json.Marshal(message{"version": 1, "type": bridgeapi.InvitationType, "server": s.URL, "token": token, "expiresAt": 0})
	return "  " + string(b) + "\n"
}

type none struct{ scale.Backend }

func newApp(t *testing.T, change ...func(*Options)) (*App, *[]string) {
	t.Helper()
	var mu sync.Mutex
	printed := &[]string{}
	o := Options{
		StateDir: t.TempDir(), Version: "v9", Backend: func(string) scale.Backend { return none{} }, Backends: []string{"test"},
		Print: func(line string) {
			mu.Lock()
			defer mu.Unlock()
			*printed = append(*printed, line)
		},
	}
	for _, c := range change {
		c(&o)
	}
	a := New(o)
	t.Cleanup(a.Shutdown)
	return a, printed
}

func eventually(t *testing.T, a *App, what func(View) bool) View {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(time.Millisecond) {
		v := a.View()
		if what(v) {
			return v
		}
		if time.Now().After(deadline) {
			t.Fatalf("never: %+v", v)
		}
	}
}

func connected(v View) bool { return v.Connection == "Connected to the server" }

func TestPairingResumingAndForgetting(t *testing.T) {
	s := newServer(t)
	a, printed := newApp(t)
	a.Start()
	if v := a.View(); v.Phase != PhaseInvite || v.Notice != "" || v.Progress >= 0 {
		t.Fatalf("at first: %+v", v)
	}
	a.Pair(s.invitation())
	ws := <-s.sockets
	v := eventually(t, a, connected)
	if v.Phase != PhasePaired || v.Server != s.URL || v.Scale != "No scale connected" || v.Stopped {
		t.Fatalf("paired: %+v", v)
	}
	_, hello, err := ws.Read(context.Background())
	if err != nil || !strings.Contains(string(hello), `"helperVersion":"v9"`) || !strings.Contains(string(hello), `"backends":["test"]`) {
		t.Fatalf("hello %s %v", hello, err)
	}
	a.Pair("again") // ignored while paired
	if a.View().Notice != "" {
		t.Fatal("a second pairing was tried")
	}
	for _, line := range append(a.View().Log, *printed...) {
		if strings.Contains(line, token) {
			t.Fatalf("the invitation token must not be logged: %s", line)
		}
	}
	// The credential is shown in the log as early as possible, right after the exchange.
	found := false
	for _, line := range append(a.View().Log, *printed...) {
		if strings.Contains(line, credential) {
			found = true
		}
	}
	if !found {
		t.Fatalf("the credential is not in the log: %+v", a.View().Log)
	}
	stored, err := os.ReadFile(filepath.Join(a.o.StateDir, "pairing.json"))
	if err != nil || !strings.Contains(string(stored), credential) {
		t.Fatalf("stored: %v", err)
	}
	if !a.Close() {
		t.Fatal("close refused without a transfer")
	}
	a.Shutdown()
	a.Pair(s.invitation()) // ignored while closing

	// The next start resumes.
	b, _ := newApp(t, func(o *Options) { o.StateDir = a.o.StateDir })
	b.Start()
	<-s.sockets
	eventually(t, b, connected)
	b.Forget()
	if v := b.View(); v.Phase != PhaseInvite || v.Notice != forgotten {
		t.Fatalf("forgotten: %+v", v)
	}
	if _, err := os.Stat(filepath.Join(a.o.StateDir, "pairing.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the pairing stays: %v", err)
	}
}

func TestARefusedBridgeStopsAndCanReconnect(t *testing.T) {
	s := newServer(t)
	s.refuse.Store(http.StatusForbidden)
	a, _ := newApp(t)
	a.Pair(s.invitation())
	v := eventually(t, a, func(v View) bool { return v.Stopped && v.Notice != "" })
	if v.Phase != PhasePaired || v.Connection != "Stopped" || !strings.Contains(v.Notice, "403") {
		t.Fatalf("refused: %+v", v)
	}
	s.refuse.Store(0)
	a.Reconnect()
	<-s.sockets
	eventually(t, a, func(v View) bool { return connected(v) && v.Notice == "" })
}

func TestOverlappingReconnectsLeaveNoBridgeRunning(t *testing.T) {
	s := newServer(t)
	s.sockets = make(chan *websocket.Conn, 1000)
	a, _ := newApp(t)
	a.Pair(s.invitation())
	eventually(t, a, connected)
	var all sync.WaitGroup
	for range 20 {
		all.Go(a.Reconnect)
		all.Go(a.Start) // refused: a bridge runs
	}
	all.Wait()
	eventually(t, a, connected)
	a.Shutdown()
	// Every socket there ever was ends: no client was left behind.
	for len(s.sockets) > 0 {
		ws := <-s.sockets
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		for {
			if _, _, err := ws.Read(ctx); err != nil {
				break
			}
		}
		if ctx.Err() != nil {
			t.Fatal("a bridge still runs")
		}
		cancel()
	}
}

func TestPairingFails(t *testing.T) {
	s := newServer(t)
	for name, tc := range map[string]struct{ text, want string }{
		"not an invitation": {"hello", "Invalid pairing invitation"},
		"refused":           {strings.Replace(s.invitation(), token, "other", 1), "expired"},
	} {
		t.Run(name, func(t *testing.T) {
			a, _ := newApp(t)
			a.Pair(tc.text)
			v := eventually(t, a, func(v View) bool { return v.Phase == PhaseInvite && v.Notice != "" })
			if !strings.Contains(v.Notice, tc.want) || len(v.Log) == 0 {
				t.Fatalf("%+v", v)
			}
		})
	}
	t.Run("the pairing cannot be stored", func(t *testing.T) {
		a, _ := newApp(t)
		if err := os.MkdirAll(filepath.Join(a.o.StateDir, "pairing.json", "x"), 0o700); err != nil {
			t.Fatal(err)
		}
		a.Pair(s.invitation())
		eventually(t, a, func(v View) bool { return strings.Contains(v.Notice, "Could not store") })
		a.Forget() // the directory is not empty
		if !strings.Contains(a.View().Notice, "Could not remove") {
			t.Fatal(a.View().Notice)
		}
	})
}

func TestStartWithAPairingThatCannotBeUsed(t *testing.T) {
	a, _ := newApp(t)
	file := filepath.Join(a.o.StateDir, "pairing.json")
	if err := os.WriteFile(file, []byte("nonsense"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.Start()
	if !strings.Contains(a.View().Notice, "pair again") {
		t.Fatal(a.View().Notice)
	}
	// A state directory the bridge cannot use.
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := newApp(t)
	if err := b.connect(bridgeclient.Pairing{Server: "https://example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := b.connect(bridgeclient.Pairing{Server: "https://example.com"}); !errors.Is(err, errRunning) {
		t.Fatalf("a second client: %v", err)
	}
	b.Shutdown()
	c, _ := newApp(t, func(o *Options) { o.StateDir = filepath.Join(blocked, "x") })
	if err := c.connect(bridgeclient.Pairing{Server: "https://example.com"}); err == nil {
		t.Fatal("no error")
	}
}

func TestTheLogIsBoundedAndClean(t *testing.T) {
	a, _ := newApp(t)
	for range maxLog + 5 {
		a.logf("one\ntwo\u202e %s", strings.Repeat("x", 1500))
	}
	a.Logf("The scale listed service %s", "abc")
	log := a.View().Log
	if !strings.HasSuffix(log[len(log)-1], "The scale listed service abc") {
		t.Fatalf("the Bluetooth line: %q", log[len(log)-1])
	}
	if len(log) != maxLog || strings.ContainsAny(log[0], "\n\u202e") || len([]rune(log[0])) > 1020 {
		t.Fatalf("%d lines, %q", len(log), log[0])
	}
}

func TestEverySleepCommandHasAName(t *testing.T) {
	for _, name := range bridgeproto.SleepCommands() {
		if _, ok := operations[name]; !ok && name != bridgeproto.CmdSleepScanStop {
			t.Errorf("%s has no name", name)
		}
	}
}

func TestWhatTheScaleAndTheOperationAreCalled(t *testing.T) {
	two := []scale.Candidate{{}, {}}
	for want, s := range map[string]bridgeagent.Snapshot{
		"No scale connected":                                               {},
		"No scale connected (1 found)":                                     {Candidates: two[:1]},
		"No scale connected (2 found)":                                     {Candidates: two},
		"Scale connected, not identified yet":                              {State: "connected"},
		"Connected: Body+ (WBS05), firmware 1234, secret 0123456789abcdef": {State: "connected", Device: &scale.Identity{Name: "Body+", Model: "WBS05", FirmwareVersion: 1234, Secret: "0123456789abcdef"}},
		"Connected: Sleep mat (WSM02), firmware 129":                       {State: "connected", Mat: &sleep.Identity{FirmwareVersion: 129}},
	} {
		if got := scaleText(s); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	done, total, over, zero := 25, 100, 200, 0
	for want, op := range map[string]struct {
		op   bridgeagent.Operation
		part float32
	}{
		"Updating the firmware… 25%":        {bridgeagent.Operation{Name: "firmware.install", State: "running", BytesDone: &done, BytesTotal: &total}, 0.25},
		"Updating the firmware… 100%":       {bridgeagent.Operation{Name: "firmware.install", State: "running", BytesDone: &over, BytesTotal: &total}, 1},
		"Identifying the scale…":            {bridgeagent.Operation{Name: "device.probe", State: "running"}, -1},
		"new.command…":                      {bridgeagent.Operation{Name: "new.command", State: "running", BytesDone: &done, BytesTotal: &zero}, -1},
		"Identifying the scale: done":       {bridgeagent.Operation{Name: "device.probe", State: "complete"}, -1},
		"Identifying the scale: cancelled":  {bridgeagent.Operation{Name: "device.probe", State: "cancelled"}, -1},
		"Identifying the scale: failed":     {bridgeagent.Operation{Name: "device.probe", State: "failed"}, -1},
		"Identifying the scale: failed. No": {bridgeagent.Operation{Name: "device.probe", State: "failed", Error: &scale.ErrorInfo{Message: "No"}}, -1},
	} {
		if got, part := operationText(op.op); got != want || part != op.part {
			t.Errorf("got %q %v, want %q %v", got, part, want, op.part)
		}
	}
}

// gated holds back the chunks of a firmware transfer.
type gated struct {
	scale.Backend
	gate, waiting chan struct{}
	writes        *atomic.Int64
}

func (g gated) Connect(ctx context.Context, id string, receive func([]byte), lost func()) (scale.Transport, error) {
	t, err := g.Backend.Connect(ctx, id, receive, lost)
	return gatedLink{t, g}, err
}

type gatedLink struct {
	scale.Transport
	g gated
}

func (l gatedLink) Write(ctx context.Context, data []byte) error {
	if data[0] != 1 || len(data) > 100 { // a chunk
		if l.g.writes.Add(1) == 1 {
			close(l.g.waiting)
			<-l.g.gate
		}
	}
	return l.Transport.Write(ctx, data)
}

func TestNothingEndsAFirmwareUpdate(t *testing.T) {
	sim, err := wppsim.New(wppsim.Options{Model: "WBS06"})
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	go func() { defer close(served); _ = sim.Serve(l) }()
	t.Cleanup(func() { _ = l.Close(); <-served })
	g := gated{gate: make(chan struct{}), waiting: make(chan struct{}), writes: new(atomic.Int64)}
	s := newServer(t)
	var awake atomic.Int32
	a, _ := newApp(t, func(o *Options) {
		o.KeepAwake = func() (func(), error) {
			awake.Add(1)
			return func() { awake.Add(-1) }, nil
		}
		o.Backend = func(string) scale.Backend { g := g; g.Backend = tcpscale.New(l.Addr().String()); return g }
		o.inspect = func(data []byte, model string) (patch.Report, error) {
			sum := sha256.Sum256(data)
			return patch.Report{Model: model, Size: len(data), SHA256: hex.EncodeToString(sum[:]), Class: patch.Custom}, nil
		}
	})
	a.Pair(s.invitation())
	ws := <-s.sockets
	read := func(fits func(message) bool) message {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for {
			_, data, err := ws.Read(ctx)
			var m message
			if err != nil || json.Unmarshal(data, &m) != nil {
				t.Fatal(err)
			}
			if m["kind"] == "error" {
				t.Fatal(m)
			}
			if fits(m) {
				return m
			}
		}
	}
	kind := func(k string) func(message) bool { return func(m message) bool { return m["kind"] == k } }
	send := func(id, name string, params, on message) {
		t.Helper()
		if params == nil {
			params = message{}
		}
		m := message{"protocol": "yow.bridge", "version": 1, "kind": "command", "id": id, "operationId": id, "name": name, "parameters": params}
		for k, v := range on {
			m[k] = v
		}
		data, _ := json.Marshal(m)
		if err := ws.Write(context.Background(), websocket.MessageText, data); err != nil {
			t.Fatal(err)
		}
	}
	// A command is over when its snapshot is out.
	run := func(id, name string, params, on message) message {
		send(id, name, params, on)
		m := read(func(m message) bool { return m["kind"] == "result" && m["id"] == id })
		read(kind("snapshot"))
		result, _ := m["result"].(message)
		return result
	}
	read(kind("hello"))
	send("scan", "device.scan.start", message{"model": "WBS06", "durationSeconds": 60}, nil)
	device := read(kind("candidate"))["candidate"].(message)["deviceId"]
	link := run("connect", "device.connect", nil, message{"deviceId": device})
	on := message{"deviceId": device, "connectionGeneration": link["connectionGeneration"]}
	run("probe", "device.probe", nil, on)
	image := make([]byte, 3000)
	sum := sha256.Sum256(image)
	sha := hex.EncodeToString(sum[:])
	transfer := run("begin", "artifact.begin", message{"model": "WBS06", "size": len(image), "sha256": sha, "filename": "f"}, on)["transferId"]
	run("chunk", "artifact.chunk", message{"transferId": transfer, "offset": 0, "dataBase64": base64.StdEncoding.EncodeToString(image)}, on)
	artifact := run("finish", "artifact.finish", message{"transferId": transfer}, on)["artifactId"]
	send("install", "firmware.install", message{"artifactId": artifact, "sha256": sha, "confirmation": "FLASH UNKNOWN"}, on)
	<-g.waiting
	if awake.Load() != 1 {
		t.Fatal("the computer may sleep during the update")
	}
	eventually(t, a, func(v View) bool { return v.Flashing && strings.HasPrefix(v.Operation, "Updating the firmware") })

	if a.Close() || a.View().Notice != closeRefused {
		t.Fatal("the window may close during an update")
	}
	a.Forget()
	if v := a.View(); v.Phase != PhasePaired || v.Notice != forgetRefused {
		t.Fatalf("forgotten during an update: %+v", v)
	}
	a.Reconnect()
	ended := make(chan struct{})
	go func() { defer close(ended); a.Shutdown() }()
	select {
	case <-ended:
		t.Fatal("shut down during an update")
	case <-time.After(200 * time.Millisecond):
	}
	close(g.gate)
	read(func(m message) bool { return m["kind"] == "result" && m["id"] == "install" })
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		t.Fatal("never shut down")
	}
	if awake.Load() != 0 {
		t.Fatal("the computer is still kept awake")
	}
	if sim.State().ImageSize != 3000 {
		t.Fatal("the transfer did not finish: ", sim.State())
	}
}
