package bridgesim_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
)

// broker is a small bridge server for these tests, following the yow.bridge contract: pairing, the
// run check, ping and pong, and the routing of commands and events. It shares no code with the
// simulator. Every message is also held against bridgeproto, so that the two agree.
type broker struct {
	t   *testing.T
	srv *httptest.Server

	mu                         sync.Mutex
	token, attempt, credential string
	run                        string
	conn                       *websocket.Conn
	exchangeStatus             int // overrides the exchange reply when set
	exchangeBody               string
	events                     chan map[string]any
	runs                       []string
	n                          int
	deviceID                   string
	generation                 int
}

const testToken = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func newBroker(t *testing.T) *broker {
	t.Helper()
	b := &broker{t: t, token: testToken, events: make(chan map[string]any, 1024)}
	b.srv = httptest.NewServer(b)
	t.Cleanup(func() {
		b.closeSocket(websocket.StatusGoingAway)
		b.srv.Close()
	})
	return b
}

func (b *broker) invitation() []byte {
	return []byte(`{"version":1,"type":"dexafix","server":"` + b.srv.URL + `","token":"` + b.token + `","expiresAt":1766000600}`)
}

func (b *broker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/v1/bridge/exchange":
		b.exchange(w, r)
	case "/api/v1/bridge/socket":
		b.socket(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (b *broker) exchange(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token, AttemptID string }
	_ = json.NewDecoder(r.Body).Decode(&in)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.exchangeStatus != 0 {
		w.WriteHeader(b.exchangeStatus)
		_, _ = w.Write([]byte(b.exchangeBody))
		return
	}
	if in.Token != b.token || in.AttemptID == "" || (b.attempt != "" && b.attempt != in.AttemptID) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"Invalid, expired, or already used invitation"}`))
		return
	}
	b.attempt = in.AttemptID
	b.credential = hash("yow-bridge-v1:" + in.Token + ":" + in.AttemptID)
	_ = json.NewEncoder(w).Encode(map[string]any{"credential": b.credential, "helperId": "helper-1", "expiresAt": 1766600000})
}

func (b *broker) socket(w http.ResponseWriter, r *http.Request) {
	run := r.Header.Get("X-YOW-Bridge-Run")
	b.mu.Lock()
	switch {
	case b.credential == "" || r.Header.Get("Authorization") != "Bearer "+b.credential:
		b.mu.Unlock()
		w.WriteHeader(http.StatusUnauthorized)
		return
	case b.conn != nil && b.run != run:
		b.mu.Unlock()
		w.WriteHeader(http.StatusConflict)
		return
	}
	previous := b.conn
	b.mu.Unlock()
	if previous != nil {
		_ = previous.Close(4000, "Replaced by reconnect")
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(1 << 20)
	b.mu.Lock()
	b.conn, b.run = conn, run
	b.runs = append(b.runs, run)
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		if b.conn == conn {
			b.conn = nil
		}
		b.mu.Unlock()
		_ = conn.CloseNow()
	}()
	for {
		_, data, err := conn.Read(context.Background())
		if err != nil {
			return
		}
		if len(data) > bridgeproto.MaxMessageBytes {
			b.events <- map[string]any{"kind": "oversize"}
			continue
		}
		var e map[string]any
		if json.Unmarshal(data, &e) != nil {
			b.events <- map[string]any{"kind": "malformed"}
			continue
		}
		if _, err := bridgeproto.ParseEvent(data); err != nil && e["kind"] != "gossip" && e["name"] != "device.fly" && e["id"] != "a b" {
			b.t.Errorf("bridgeproto refuses %s: %v", data, err)
		}
		if e["kind"] == "ping" {
			_ = conn.Write(context.Background(), websocket.MessageText, []byte(`{"protocol":"yow.bridge","version":1,"kind":"pong"}`))
		}
		b.events <- e
	}
}

func (b *broker) write(data string) {
	b.t.Helper()
	b.mu.Lock()
	conn := b.conn
	b.mu.Unlock()
	if conn == nil {
		b.t.Fatal("no bridge connected")
	}
	if err := conn.Write(context.Background(), websocket.MessageText, []byte(data)); err != nil {
		b.t.Fatal(err)
	}
}

func (b *broker) closeSocket(code websocket.StatusCode) {
	b.mu.Lock()
	conn := b.conn
	b.conn = nil
	b.mu.Unlock()
	if conn != nil {
		_ = conn.Close(code, "test")
	}
}

// next returns the next event of the kind, skipping the others.
func (b *broker) next(kind string) map[string]any {
	b.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case e := <-b.events:
			if e["kind"] == kind {
				return e
			}
		case <-deadline:
			b.t.Fatalf("no %s event", kind)
		}
	}
}

// send sends a command as the server builds it (checked with bridgeproto) and returns its ID.
func (b *broker) send(name string, params map[string]any) string {
	b.t.Helper()
	b.n++
	id := fmt.Sprintf("c%d", b.n)
	if params == nil {
		params = map[string]any{}
	}
	body, _ := json.Marshal(map[string]any{"id": id, "operationId": "o-" + id, "name": name, "parameters": params,
		"deviceId": b.deviceID, "connectionGeneration": b.generation, "replyTo": "ui-1"})
	cmd, err := bridgeproto.ParseBrowserCommand(body)
	if err != nil {
		b.t.Fatalf("%s: %v", body, err)
	}
	b.write(string(cmd.Encode()))
	return id
}

// outcome waits for the result or error of a command, and returns the events before it too.
func (b *broker) outcome(id string) (last map[string]any, before []map[string]any) {
	b.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case e := <-b.events:
			if e["id"] == id && (e["kind"] == "result" || e["kind"] == "error") {
				return e, before
			}
			before = append(before, e)
		case <-deadline:
			b.t.Fatalf("no outcome of %s: %v", id, before)
		}
	}
}

// both waits for the outcomes of two commands, which may come in either order; it returns the second.
func (b *broker) both(first, second string) map[string]any {
	b.t.Helper()
	got := map[string]map[string]any{}
	deadline := time.After(5 * time.Second)
	for got[first] == nil || got[second] == nil {
		select {
		case e := <-b.events:
			if id, _ := e["id"].(string); e["kind"] == "result" || e["kind"] == "error" {
				got[id] = e
			}
		case <-deadline:
			b.t.Fatalf("no outcomes of %s and %s: %v", first, second, got)
		}
	}
	if got[first]["kind"] != "result" {
		b.t.Fatal(got[first])
	}
	return got[second]
}

// cancel cancels the operation of a command and returns how that command ended.
func (b *broker) cancel(id string) map[string]any {
	b.t.Helper()
	return b.both(b.send("operation.cancel", map[string]any{"operationId": "o-" + id}), id)
}

// ok runs a command that has to succeed and returns its result.
func (b *broker) ok(name string, params map[string]any) map[string]any {
	b.t.Helper()
	e, _ := b.outcome(b.send(name, params))
	if e["kind"] != "result" {
		b.t.Fatalf("%s: %v", name, e["error"])
	}
	result := e["result"].(map[string]any)
	if g, ok := result["connectionGeneration"].(float64); ok {
		b.generation = int(g)
		b.deviceID, _ = result["deviceId"].(string)
	}
	return result
}

// fails runs a command that has to fail with a message containing want.
func (b *broker) fails(name string, params map[string]any, want string) map[string]any {
	b.t.Helper()
	e, _ := b.outcome(b.send(name, params))
	if e["kind"] != "error" {
		b.t.Fatalf("%s: wanted an error, got %v", name, e)
	}
	failure := e["error"].(map[string]any)
	if !strings.Contains(failure["message"].(string), want) {
		b.t.Fatalf("%s: %v, wanted %q", name, failure, want)
	}
	return failure
}

// connectScale pairs a new simulator of the model with a new broker and serves its socket.
func connectScale(t *testing.T, model scalesim.Model) (*broker, *bridgesim.Bridge, *scalesim.Scale) {
	t.Helper()
	scale, err := scalesim.New(model, "24:E4:2F:12:34:56", "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	scale.Clock = scalesim.NewFakeClock(time.Unix(1766000000, 0)).Now
	br := newBroker(t)
	sim := bridgesim.New(scale)
	sim.PingInterval = -1
	if err := sim.Pair(context.Background(), br.invitation()); err != nil {
		t.Fatal(err)
	}
	serve(t, br, sim)
	return br, sim, scale
}

// serve dials and serves until the end of the test; the returned channel gets why it ended.
func serve(t *testing.T, br *broker, sim *bridgesim.Bridge) <-chan error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s, err := sim.Dial(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- s.Serve(ctx) }()
	t.Cleanup(cancel)
	br.next("hello")
	return ended
}

// upload sends an image through artifact.begin, artifact.chunk and artifact.finish and returns its
// description.
func (b *broker) upload(model string, data []byte) map[string]any {
	b.t.Helper()
	transfer := b.ok("artifact.begin", map[string]any{"model": model, "size": len(data), "sha256": hash(string(data)), "filename": "fw.bin"})["transferId"]
	for offset := 0; offset < len(data); {
		part := data[offset:min(offset+32768, len(data))]
		b.ok("artifact.chunk", map[string]any{"transferId": transfer, "offset": offset, "dataBase64": base64.StdEncoding.EncodeToString(part)})
		offset += len(part)
	}
	return b.ok("artifact.finish", map[string]any{"transferId": transfer})
}

// connected scans, connects and probes.
func (b *broker) connected(model string) {
	b.t.Helper()
	b.ok("device.scan.start", map[string]any{"model": model, "durationSeconds": 15})
	b.ok("device.connect", nil)
}

func (b *broker) probed(model string) map[string]any {
	b.t.Helper()
	b.deviceID = "sim-scale"
	b.connected(model)
	return b.ok("device.probe", nil)
}
