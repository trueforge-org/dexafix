package bridgeagent

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale/tcpscale"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/wppsim"
)

// hooks change what the link to the simulated scale does.
type hooks struct {
	mu sync.Mutex
	// write is called before each write; its error fails the write.
	write   func(ctx context.Context, data []byte) error
	scan    func(ctx context.Context, found func(scale.Candidate)) (bool, error)
	connect func(ctx context.Context) error
	close   func() error
	noLost  bool // never report the link as lost
	lose    func()
}

func (h *hooks) set(change func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	change()
}

type backend struct {
	scale.Backend
	h *hooks
}

func (b backend) Scan(ctx context.Context, found func(scale.Candidate)) error {
	b.h.mu.Lock()
	hook := b.h.scan
	b.h.mu.Unlock()
	if hook != nil {
		if done, err := hook(ctx, found); done {
			return err
		}
	}
	return b.Backend.Scan(ctx, found)
}

func (b backend) Connect(ctx context.Context, id string, receive func([]byte), lost func()) (scale.Transport, error) {
	b.h.mu.Lock()
	hook, never := b.h.connect, b.h.noLost
	b.h.lose = lost
	b.h.mu.Unlock()
	if hook != nil {
		if err := hook(ctx); err != nil {
			return nil, err
		}
	}
	if never {
		lost = func() {}
	}
	t, err := b.Backend.Connect(ctx, id, receive, lost)
	if err != nil {
		return nil, err
	}
	return transport{t, b.h}, nil
}

type transport struct {
	scale.Transport
	h *hooks
}

func (t transport) Write(ctx context.Context, data []byte) error {
	t.h.mu.Lock()
	hook := t.h.write
	t.h.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, data); err != nil {
			return err
		}
	}
	return t.Transport.Write(ctx, data)
}

func (t transport) Close() error {
	t.h.mu.Lock()
	hook := t.h.close
	t.h.mu.Unlock()
	if hook != nil {
		return hook()
	}
	return t.Transport.Close()
}

// isCommand reports whether a write is the control frame of this command.
func isCommand(data []byte, command uint16) bool {
	return len(data) >= 5 && data[0] == 1 && binary.BigEndian.Uint16(data[1:]) == command
}

func simulate(t *testing.T, o wppsim.Options) (*wppsim.Scale, string) {
	t.Helper()
	s, err := wppsim.New(o)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	go func() { defer close(served); _ = s.Serve(l) }()
	t.Cleanup(func() { _ = l.Close(); <-served })
	return s, l.Addr().String()
}

type message = map[string]any

// envelope is a command as the agent takes it.
type envelope map[string]json.RawMessage

func (e envelope) text(key string) string {
	s, _ := text(e[key])
	return s
}

type rig struct {
	t     *testing.T
	a     *Agent
	h     *hooks
	scale *wppsim.Scale
	dir   string
	n     int

	mu   sync.Mutex
	logs []string
}

func (r *rig) logged(part string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.ContainsFunc(r.logs, func(l string) bool { return strings.Contains(l, part) })
}

func digest(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// inspect stands in for patch.Inspect: the first byte of an image is its class.
func inspect(data []byte, model string) (patch.Report, error) {
	class := map[byte]patch.Class{'r': patch.KnownRelease, 's': patch.KnownStock, 'c': patch.Custom}[data[0]]
	if class == "" {
		return patch.Report{}, errors.New("Invalid container header")
	}
	r := patch.Report{Model: model, Version: 101, Size: len(data), SHA256: digest(data), Bootloader: 4, Class: class}
	if class == patch.KnownRelease {
		r.ReleaseStatus = "released"
	}
	return r, nil
}

func newRig(t *testing.T, o wppsim.Options, change ...func(*Config)) *rig {
	t.Helper()
	if o.Model == "" {
		o.Model = "WBS06"
	}
	sim, address := simulate(t, o)
	r := &rig{t: t, h: &hooks{}, scale: sim, dir: t.TempDir()}
	timings := scale.DefaultTimings()
	timings.OTAPause = 0
	cfg := Config{
		StateDir: r.dir, Inspect: inspect, ScaleTimings: &timings, CloseWait: 2 * time.Second,
		Backend: func(string) scale.Backend { return backend{tcpscale.New(address), r.h} },
		Logf: func(format string, args ...any) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.logs = append(r.logs, fmt.Sprintf(format, args...))
		},
	}
	for _, c := range change {
		c(&cfg)
	}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r.a = a
	t.Cleanup(a.Close)
	return r
}

// command makes a command for the connection the agent has now.
func (r *rig) command(name string, params message, extra ...message) envelope {
	r.n++
	s := r.a.Snapshot()
	if params == nil {
		params = message{}
	}
	m := message{"protocol": "yow.bridge", "version": 1, "kind": "command", "id": fmt.Sprintf("c%d", r.n),
		"operationId": fmt.Sprintf("o%d", r.n), "name": name, "parameters": params,
		"deviceId": s.DeviceID, "connectionGeneration": s.ConnectionGeneration}
	for _, e := range extra {
		for k, v := range e {
			m[k] = v
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		r.t.Fatal(err)
	}
	var out envelope
	if err := json.Unmarshal(b, &out); err != nil {
		r.t.Fatal(err)
	}
	return out
}

func (r *rig) accept(c envelope) { r.a.Accept(context.Background(), c) }

func (r *rig) next() message {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, err := r.a.Next(ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	var m message
	if err := json.Unmarshal(b, &m); err != nil {
		r.t.Fatal(err)
	}
	return m
}

// until reads events up to the first of the wanted kind.
func (r *rig) until(kind string) message {
	r.t.Helper()
	for {
		if m := r.next(); m["kind"] == kind {
			return m
		}
	}
}

// end reads to the result or error of a command.
func (r *rig) end(c envelope) message {
	r.t.Helper()
	for {
		m := r.next()
		if (m["kind"] == "result" || m["kind"] == "error") && m["id"] == c.text("id") {
			return m
		}
	}
}

// settle waits for the running command to be over, so that the next one is not refused.
func (r *rig) settle() {
	r.a.mu.Lock()
	t := r.a.task
	r.a.mu.Unlock()
	if t != nil {
		<-t.done
	}
}

// run sends a command and returns how it ended.
func (r *rig) run(name string, params message, extra ...message) message {
	r.t.Helper()
	c := r.command(name, params, extra...)
	r.accept(c)
	m := r.end(c)
	r.settle()
	return m
}

func (r *rig) result(name string, params message, extra ...message) message {
	r.t.Helper()
	m := r.run(name, params, extra...)
	if m["kind"] != "result" {
		r.t.Fatalf("%s: %v", name, m["error"])
	}
	return m["result"].(message)
}

// fails wants the command to fail with a message that contains part.
func (r *rig) fails(part, name string, params message, extra ...message) message {
	r.t.Helper()
	m := r.run(name, params, extra...)
	if m["kind"] != "error" || !strings.Contains(m["error"].(message)["message"].(string), part) {
		r.t.Fatalf("%s: want %q, got %v %v", name, part, m["kind"], m["error"])
	}
	return m["error"].(message)
}

// fails0 is fails for a command answered at once, while another one runs.
func (r *rig) fails0(part, name string, params message) {
	r.t.Helper()
	c := r.command(name, params)
	r.accept(c)
	m := r.end(c)
	if m["kind"] != "error" || !strings.Contains(m["error"].(message)["message"].(string), part) {
		r.t.Fatalf("%s: want %q, got %v", name, part, m)
	}
}

// scan starts a scan and returns its command and the device it found.
func (r *rig) scan(model string) (envelope, string) {
	r.t.Helper()
	c := r.command("device.scan.start", message{"model": model, "durationSeconds": 60})
	r.accept(c)
	found := r.until("candidate")["candidate"].(message)
	return c, found["deviceId"].(string)
}

func (r *rig) connect() string {
	r.t.Helper()
	_, id := r.scan("WBS06")
	r.result("device.connect", nil, message{"deviceId": id})
	return id
}

func (r *rig) probed() message {
	r.t.Helper()
	r.connect()
	return r.result("device.probe", nil)
}

// upload gives the bridge an image and returns its description.
func (r *rig) upload(model string, image []byte) message {
	r.t.Helper()
	begin := r.result("artifact.begin", message{"model": model, "size": len(image), "sha256": digest(image), "filename": "dir/./fw.bin"})
	for at := 0; at < len(image); at += chunkSize {
		part := image[at:min(at+chunkSize, len(image))]
		r.result("artifact.chunk", message{"transferId": begin["transferId"], "offset": at, "dataBase64": base64.StdEncoding.EncodeToString(part)})
	}
	return r.result("artifact.finish", message{"transferId": begin["transferId"]})
}

func image(class byte, size int) []byte {
	b := make([]byte, size)
	b[0] = class
	return b
}

func install(a message, confirmation string) message {
	return message{"artifactId": a["artifactId"], "sha256": a["sha256"], "confirmation": confirmation}
}
