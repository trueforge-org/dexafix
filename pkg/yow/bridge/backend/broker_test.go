package bridgebackend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

var errFault = errors.New("injected fault")

var databases atomic.Int32

// faults fails the named calls of the store and the relay from the k-th on.
type faults struct {
	Store
	Relay
	mu     sync.Mutex
	from   map[string]int
	calls  map[string]int
	onDrop func()
}

func (f *faults) fail(name string, k int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.from, f.calls = map[string]int{name: k}, map[string]int{}
}

func (f *faults) heal() { f.fail("", 0) }

func (f *faults) hit(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[name]++
	if k, ok := f.from[name]; ok && f.calls[name] >= k {
		return errFault
	}
	return nil
}

func (f *faults) CreateInvitation(ctx context.Context, inv yowstore.Invitation) error {
	if err := f.hit("CreateInvitation"); err != nil {
		return err
	}
	return f.Store.CreateInvitation(ctx, inv)
}

func (f *faults) ConsumeInvitation(ctx context.Context, h string, now time.Time) (yowstore.Invitation, error) {
	if err := f.hit("ConsumeInvitation"); err != nil {
		return yowstore.Invitation{}, err
	}
	return f.Store.ConsumeInvitation(ctx, h, now)
}

func (f *faults) PurgeInvitations(ctx context.Context, now time.Time) (int64, error) {
	if err := f.hit("PurgeInvitations"); err != nil {
		return 0, err
	}
	return f.Store.PurgeInvitations(ctx, now)
}

func (f *faults) PairBridge(ctx context.Context, b yowstore.Bridge, now time.Time) error {
	if err := f.hit("PairBridge"); err != nil {
		return err
	}
	return f.Store.PairBridge(ctx, b, now)
}

func (f *faults) BridgeByCredential(ctx context.Context, h string, now time.Time) (yowstore.Bridge, error) {
	if err := f.hit("BridgeByCredential"); err != nil {
		return yowstore.Bridge{}, err
	}
	return f.Store.BridgeByCredential(ctx, h, now)
}

func (f *faults) BridgeOfUser(ctx context.Context, user, household int64, now time.Time) (yowstore.Bridge, error) {
	if err := f.hit("BridgeOfUser"); err != nil {
		return yowstore.Bridge{}, err
	}
	return f.Store.BridgeOfUser(ctx, user, household, now)
}

func (f *faults) RevokeBridge(ctx context.Context, id string) error {
	if err := f.hit("RevokeBridge"); err != nil {
		return err
	}
	return f.Store.RevokeBridge(ctx, id)
}

func (f *faults) AcquireRun(ctx context.Context, id, run string, now, until time.Time) error {
	if err := f.hit("AcquireRun"); err != nil {
		return err
	}
	if err := f.hit("LeaseLost"); err != nil {
		return yowstore.ErrNotFound
	}
	if err := f.hit("RevokedMidway"); err != nil {
		// What the store answers when the pairing is revoked while it takes the lease.
		if err := f.Store.(interface {
			RevokeBridge(context.Context, string) error
		}).RevokeBridge(ctx, id); err != nil {
			return err
		}
		return yowstore.ErrLeaseHeld
	}
	return f.Store.AcquireRun(ctx, id, run, now, until)
}

func (f *faults) ReleaseRun(ctx context.Context, id, run string, until time.Time) (bool, error) {
	if err := f.hit("ReleaseRun"); err != nil {
		return false, err
	}
	return f.Store.ReleaseRun(ctx, id, run, until)
}

func (f *faults) AppendRelayMessage(ctx context.Context, c, d, p string) (int64, error) {
	if err := f.hit("Append"); err != nil {
		return 0, err
	}
	return f.Relay.AppendRelayMessage(ctx, c, d, p)
}

func (f *faults) ReadRelayMessages(ctx context.Context, c, d string, after int64, limit int) ([]models.RelayMessage, error) {
	if err := f.hit("Read"); err != nil {
		return nil, err
	}
	return f.Relay.ReadRelayMessages(ctx, c, d, after, limit)
}

func (f *faults) DeleteRelayMessage(ctx context.Context, id int64) error {
	if err := f.hit("Delete"); err != nil {
		return err
	}
	return f.Relay.DeleteRelayMessage(ctx, id)
}

func (f *faults) DeleteRelayMessages(ctx context.Context, c, d string, up int64) (int64, error) {
	if err := f.hit("DeleteAll"); err != nil {
		return 0, err
	}
	return f.Relay.DeleteRelayMessages(ctx, c, d, up)
}

func (f *faults) LastRelayMessageID(ctx context.Context, c, d string) (int64, error) {
	if err := f.hit("Last"); err != nil {
		return 0, err
	}
	return f.Relay.LastRelayMessageID(ctx, c, d)
}

type rig struct {
	t          *testing.T
	st         *sqlstore.Store
	f          *faults
	reg        *yowstore.SQL
	b          *Broker
	srv        *httptest.Server
	br         yowstore.Bridge
	cred       string
	audit      []string
	enrol      error
	got        []Enrolment
	observed   []Observation
	observeFor []int64
	paired     [][2]int64
	uiAllowed  func(context.Context) bool
	mu         sync.Mutex
}

var admin = Actor{UserID: 7, IP: "203.0.113.1"}

func newRig(t *testing.T, tm Timings) *rig {
	t.Helper()
	ctx := context.Background()
	st, err := sqlstore.Open(ctx, sqlstore.DriverSQLite, "file:"+strings.ReplaceAll(t.Name(), "/", "_")+strconv.Itoa(int(databases.Add(1)))+"?mode=memory&cache=shared", append(yowstore.Options(), matstore.Options()...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	reg := yowstore.NewSQL(st.DB(), st.Sealer())
	r := &rig{t: t, st: st, reg: reg, f: &faults{Store: reg, Relay: st}, cred: bridgeproto.NewToken()}
	r.f.heal()
	r.br = yowstore.Bridge{HelperID: "h1", CredentialHash: bridgeproto.Hash(r.cred), UserID: admin.UserID, ExpiresAt: time.Now().Add(time.Hour)}
	if err := r.reg.CreateBridge(ctx, r.br); err != nil {
		t.Fatal(err)
	}
	r.b = New(r.config(tm))
	t.Cleanup(r.b.Close)
	mux := http.NewServeMux()
	mux.HandleFunc("/bridge", func(w http.ResponseWriter, q *http.Request) {
		r.b.ServeBridge(w, q, r.br, r.cred, q.URL.Query().Get("run"), func() {})
	})
	mux.HandleFunc("/ui", func(w http.ResponseWriter, q *http.Request) {
		allowed := r.uiAllowed
		if allowed == nil {
			allowed = func(context.Context) bool { return true }
		}
		r.b.ServeUI(w, q, admin.UserID, 0, allowed)
	})
	r.srv = httptest.NewServer(mux)
	t.Cleanup(r.srv.Close)
	return r
}

// line is the line of the rig's bridge.
func (r *rig) line() *line {
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	return r.b.lineOf(admin.holder())
}

func (r *rig) config(tm Timings) Config {
	return Config{Store: r.f, Relay: r.f, Timings: tm,
		Firmware: &shelf{pin: pinOf(testImage, 103), image: testImage},
		Enrol: func(_ context.Context, _ Actor, e Enrolment) error {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.got = append(r.got, e)
			return r.enrol
		},
		Audit: func(_ context.Context, _ Actor, d string) { r.audit = append(r.audit, d) },
		Observe: func(_ context.Context, user int64, o Observation) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.observed, r.observeFor = append(r.observed, o), append(r.observeFor, user)
		},
		Paired: func(_ context.Context, user, household int64) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.paired = append(r.paired, [2]int64{user, household})
		},
	}
}

var quick = Timings{Fast: 2 * time.Millisecond, Medium: 2 * time.Millisecond, Idle: 2 * time.Millisecond, Sync: 2 * time.Millisecond}

// slow never polls during a test, so that the test calls the poll itself.
var slow = Timings{Fast: time.Hour, Medium: time.Hour, Idle: time.Hour, Sync: time.Hour, UIPing: time.Hour}

type peer struct {
	t    *testing.T
	ws   *websocket.Conn
	msgs chan map[string]any
	code chan websocket.StatusCode
}

func (r *rig) dial(path string) (*peer, int) {
	r.t.Helper()
	ws, resp, err := websocket.Dial(context.Background(), r.srv.URL+path, nil)
	if err != nil {
		return nil, resp.StatusCode
	}
	ws.SetReadLimit(1 << 20)
	p := &peer{t: r.t, ws: ws, msgs: make(chan map[string]any, 200), code: make(chan websocket.StatusCode, 1)}
	go func() {
		for {
			_, data, err := ws.Read(context.Background())
			if err != nil {
				p.code <- websocket.CloseStatus(err)
				close(p.msgs)
				return
			}
			var m map[string]any
			_ = json.Unmarshal(data, &m)
			p.msgs <- m
		}
	}()
	r.t.Cleanup(func() { ws.CloseNow() })
	return p, 101
}

func (r *rig) bridge(run string) *peer {
	r.t.Helper()
	p, code := r.dial("/bridge?run=" + run)
	if p == nil {
		r.t.Fatal(code)
	}
	wait(r.t, func() bool {
		r.b.mu.Lock()
		defer r.b.mu.Unlock()
		l := r.b.lineOf(admin.holder())
		return l != nil && l.helper != nil && l.helper.run == run
	})
	// The socket is read once it was checked again, so that a test can fail what comes after.
	p.sync()
	return p
}

func (r *rig) panel() (*peer, string) {
	r.t.Helper()
	p, code := r.dial("/ui")
	if p == nil {
		r.t.Fatal(code)
	}
	return p, p.next("ready")["clientId"].(string)
}

func (p *peer) next(kind string) map[string]any {
	p.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m, ok := <-p.msgs:
			if !ok {
				p.t.Fatalf("closed while waiting for %s", kind)
			}
			if m["kind"] == kind {
				return m
			}
		case <-deadline:
			p.t.Fatalf("no %s", kind)
		}
	}
}

func (p *peer) closed() websocket.StatusCode {
	p.t.Helper()
	select {
	case c := <-p.code:
		return c
	case <-time.After(5 * time.Second):
		p.t.Fatal("still open")
	}
	return 0
}

func (p *peer) send(v any) {
	p.t.Helper()
	data, ok := v.([]byte)
	if !ok {
		data, _ = json.Marshal(v)
	}
	if err := p.ws.Write(context.Background(), websocket.MessageText, data); err != nil {
		p.t.Fatal(err)
	}
}

func wait(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(time.Millisecond)
	}
}

func event(kind, id, name, member string, value any) map[string]any {
	e := map[string]any{"protocol": "yow.bridge", "version": 1, "kind": kind, "id": id, "operationId": "o-" + id, "name": name}
	if member != "" {
		e[member] = value
	}
	return e
}

func command(t *testing.T, client, id, name, params string) bridgeproto.Command {
	t.Helper()
	c, err := bridgeproto.ParseBrowserCommand([]byte(`{"id":"` + id + `","operationId":"o-` + id + `","name":"` + name + `","parameters":` + params + `,"replyTo":"` + client + `"}`))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// records is what the relay holds for a direction.
func (r *rig) records(dir string) []relayRecord {
	r.t.Helper()
	msgs, err := r.st.ReadRelayMessages(context.Background(), relayChannel("h1"), dir, 0, 1000)
	if err != nil {
		r.t.Fatal(err)
	}
	out := make([]relayRecord, len(msgs))
	for i, m := range msgs {
		_ = json.Unmarshal([]byte(m.Payload), &out[i])
	}
	return out
}

func TestThePairingFailsClosedWhenTheStoreDoes(t *testing.T) {
	r := newRig(t, slow)
	ctx := context.Background()
	for _, call := range []string{"PurgeInvitations", "CreateInvitation"} {
		r.f.fail(call, 1)
		if _, err := r.b.Invite(ctx, admin.UserID, 0, "https://yow.example"); !errors.Is(err, errFault) {
			t.Errorf("%s: %v", call, err)
		}
	}
	r.f.heal()
	for _, call := range []string{"BridgeByCredential", "ConsumeInvitation", "PairBridge"} {
		inv, err := r.b.Invite(ctx, admin.UserID, 0, "https://yow.example")
		if err != nil {
			t.Fatal(err)
		}
		r.f.fail(call, 1)
		if _, err := r.b.Exchange(ctx, bridgeproto.ExchangeRequest{Token: inv.Token, AttemptID: "a"}); !errors.Is(err, errFault) {
			t.Errorf("%s: %v", call, err)
		}
		r.f.heal()
	}
	r.f.fail("BridgeOfUser", 1)
	if _, err := r.b.Status(ctx, admin.UserID, 0); !errors.Is(err, errFault) {
		t.Error(err)
	}
	r.f.fail("RevokeBridge", 1)
	if err := r.b.Revoke(ctx, "h1"); !errors.Is(err, errFault) {
		t.Error(err)
	}
	r.f.heal()
	// Revoked and expired pairings are not the current one.
	if err := r.reg.RevokeBridge(ctx, "h1"); err != nil {
		t.Fatal(err)
	}
	if st, err := r.b.Status(ctx, admin.UserID, 0); err != nil || st.HelperID != "" {
		t.Errorf("%+v %v", st, err)
	}
}

func TestTheBridgeSocketIsRefusedOrEndedWhenTheStoreSaysSo(t *testing.T) {
	r := newRig(t, slow)
	for call, code := range map[string]int{"AcquireRun": 503, "LeaseLost": 401} {
		r.f.fail(call, 1)
		if p, got := r.dial("/bridge?run=a"); p != nil || got != code {
			t.Errorf("%s: %d", call, got)
		}
	}
	r.f.heal()
	// A request that asks for no upgrade gives the lease back.
	if res, err := http.Get(r.srv.URL + "/bridge?run=a"); err != nil || res.StatusCode != http.StatusUpgradeRequired {
		t.Fatal(res, err)
	}
	if st, _ := r.b.Status(context.Background(), admin.UserID, 0); st.Connected {
		t.Error("the lease stayed")
	}
	// Failures after the upgrade are only logged.
	for _, call := range []string{"Last", "Append", "ReleaseRun"} {
		r.f.fail(call, 1)
		p := r.bridge("a")
		p.ws.Close(websocket.StatusNormalClosure, "")
		wait(t, func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return r.b.helpers == 0 })
		r.f.heal()
	}
	// A ping that cannot be checked ends the socket, a pairing that is over too.
	for _, tc := range []struct {
		call string
		code websocket.StatusCode
	}{{"BridgeByCredential", bridgeproto.CloseReplaced}, {"LeaseLost", bridgeproto.CloseRevoked}} {
		p := r.bridge("a")
		r.f.fail(tc.call, 1)
		p.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "ping"})
		if got := p.closed(); got != tc.code {
			t.Errorf("%s: %d", tc.call, got)
		}
		r.f.heal()
		wait(t, func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return r.b.helpers == 0 })
	}
	p := r.bridge("a")
	p.send([]byte(`{"protocol":"other","version":1,"kind":"ping"}`))
	if got := p.closed(); got != bridgeproto.CloseProtocol {
		t.Errorf("protocol: %d", got)
	}
	wait(t, func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return r.b.helpers == 0 })
	r.b.mu.Lock()
	r.b.helpers = MaxBridgeSockets
	r.b.mu.Unlock()
	if p, got := r.dial("/bridge?run=a"); p != nil || got != 503 {
		t.Errorf("too many: %d", got)
	}
	r.b.mu.Lock()
	r.b.helpers = 0
	r.b.mu.Unlock()
	// A socket that is closing takes nothing more.
	h := &helperConn{}
	h.gone.Store(true)
	if h.alive() || r.b.handle(h, []byte(`{"protocol":"yow.bridge","version":1,"kind":"ping"}`)) {
		t.Error("a closed socket listened")
	}
	// Closing what is closed already, or was never there, does nothing (h has no socket to touch).
	h.close(bridgeproto.CloseRevoked, "again")
	(*helperConn)(nil).close(bridgeproto.CloseRevoked, "none")
	// A pairing revoked while the lease is renewed closes as revoked, not as replaced.
	last := r.bridge("a")
	r.f.fail("RevokedMidway", 1)
	last.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "ping"})
	if got := last.closed(); got != bridgeproto.CloseRevoked {
		t.Errorf("revoked midway: %d", got)
	}
}

// The broker is closed while the bridge is being upgraded.
func TestABridgeThatArrivesWhileTheServerStopsIsTurnedAway(t *testing.T) {
	r := newRig(t, slow)
	gate := make(chan struct{})
	r.b.cfg.Relay = gated{r.f, gate}
	p, code := r.dial("/bridge?run=a")
	if p == nil {
		t.Fatal(code)
	}
	r.b.mu.Lock()
	r.b.closed = true
	r.b.mu.Unlock()
	close(gate)
	p.closed()
	if p, got := r.dial("/ui"); p != nil || got != 429 {
		t.Error(got)
	}
	r.b.mu.Lock()
	r.b.closed = false
	r.b.mu.Unlock()
}

type gated struct {
	Relay
	gate chan struct{}
}

func (g gated) LastRelayMessageID(ctx context.Context, c, d string) (int64, error) {
	<-g.gate
	return g.Relay.LastRelayMessageID(ctx, c, d)
}

func TestCommandsAreRecordedAndBounded(t *testing.T) {
	r := newRig(t, slow)
	ctx := context.Background()
	br := r.bridge("a")
	_, client := r.panel()
	chunk := command(t, client, "c1", "artifact.chunk", `{"transferId":"t","offset":0,"dataBase64":"eA=="}`)
	if err := r.b.Command(ctx, admin, chunk); err != nil || len(r.audit) != 0 {
		t.Fatal(err, r.audit)
	}
	r.b.mu.Lock()
	for i := range bridgeproto.MaxPendingCommands {
		r.b.lineOf(admin.holder()).pending[strconv.Itoa(i)] = pending{at: time.Now()}
		r.b.lineOf(admin.holder()).enrols[strconv.Itoa(i)] = enrolWanted{at: time.Now()}
	}
	h := r.b.lineOf(admin.holder()).helper
	r.b.mu.Unlock()
	probe := command(t, client, "c2", "device.probe", `{}`)
	if err := r.b.Command(ctx, admin, probe); !errors.Is(err, ErrPendingFull) {
		t.Fatal(err)
	}
	r.b.mu.Lock()
	clear(r.b.lineOf(admin.holder()).pending)
	r.b.mu.Unlock()
	if err := r.b.dispatch(h, admin, command(t, client, "c3", "device.enroll", `{"approved":true}`)); err != nil || len(r.line().enrols) != 1 {
		t.Fatal(err, len(r.line().enrols))
	}
	br.ws.CloseNow()
	wait(t, func() bool { return r.b.localHelper(admin.holder()) == nil })
	// The line lets go of a socket slightly before the socket is marked as gone.
	wait(t, func() bool { return errors.Is(h.write([]byte(`{}`)), ErrDisconnected) })
	r.f.fail("BridgeOfUser", 1)
	if err := r.b.Command(ctx, admin, probe); !errors.Is(err, errFault) {
		t.Fatal(err)
	}
	r.f.heal()
	// Another process: nothing of the old one is waited for.
	r.bridge("b")
	if l := r.line(); len(l.pending) != 0 || len(l.enrols) != 0 {
		t.Fatal(len(l.pending), len(l.enrols))
	}
}

const record = `{"format":"YOW-BLE-device-v1","model":"WBS13","name":"Body Smart","mac":"02:00:00:00:00:09","session_secret":"0123456789abcdef",
"hardware_version":16777215,"bootloader_version":2,"firmware_version":103,"rescue_version":0,"captured_at":1700000000}`

func TestOnlyAnEnrolmentTheAdministratorAskedForAddsAScale(t *testing.T) {
	r := newRig(t, slow)
	ctx := context.Background()
	br := r.bridge("a")
	ui, client := r.panel()
	ask := func(id, name, params string) {
		t.Helper()
		if err := r.b.Command(ctx, admin, command(t, client, id, name, params)); err != nil {
			t.Fatal(err)
		}
	}
	good := map[string]any{"device": json.RawMessage(record), "timeZone": nil}
	// Nobody asked: nothing is added.
	br.send(event("result", "x", "device.enroll", "result", good))
	br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "ping"})
	br.next("pong")
	if len(r.got) != 0 {
		t.Fatal("enrolled by itself")
	}
	// The bridge refuses the command: the wish is gone.
	ask("e1", "device.enroll", `{"approved":true}`)
	br.send(event("error", "e1", "device.enroll", "error", map[string]any{"code": "x", "message": "no"}))
	ui.next("error")
	// The reply is lost and asked for again; first another operation's reply is given.
	ask("e2", "device.enroll", `{"approved":true,"label":"Hall","timeZone":"Europe/Amsterdam"}`)
	ask("g1", "operation.get", `{"operationId":"o-e2"}`)
	other := event("result", "p", "device.probe", "result", map[string]any{})
	br.send(event("result", "g1", "operation.get", "result", other))
	ui.next("result")
	ask("g2", "operation.get", `{"operationId":"o-e2"}`)
	br.send(event("result", "g2", "operation.get", "result", event("result", "e2", "device.enroll", "result", good)))
	m := ui.next("result")
	if len(r.got) != 1 || r.got[0].Label != "Hall" || r.got[0].TimeZone != "Europe/Amsterdam" || strings.Contains(string(marshal(m)), "0123456789abcdef") {
		t.Fatalf("%+v %v", r.got, m)
	}
	// A record the checks refuse, and a scale that cannot be stored.
	ask("e3", "device.enroll", `{"approved":true}`)
	br.send(event("result", "e3", "device.enroll", "result", map[string]any{"device": map[string]any{}}))
	if m := ui.next("error"); m["error"].(map[string]any)["code"] != "enrol_failed" {
		t.Fatal(m)
	}
	r.enrol = errFault
	ask("e4", "device.enroll", `{"approved":true}`)
	br.send(event("result", "e4", "device.enroll", "result", good))
	if e := ui.next("error")["error"].(map[string]any); e["message"] != "The server could not add the scale." || e["retryable"] != true {
		t.Fatal(e)
	}
	// A refusal is shown as it is, and trying again does not help.
	r.enrol = Refusal("Not yours.")
	ask("e5", "device.enroll", `{"approved":true}`)
	br.send(event("result", "e5", "device.enroll", "result", good))
	if e := ui.next("error")["error"].(map[string]any); e["message"] != "Not yours." || e["retryable"] == true {
		t.Fatal(e)
	}
	// The state of an update reaches the snapshot.
	br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "hello", "snapshot": map[string]any{"state": "connected"}})
	ui.next("connection")
	br.send(event("progress", "f", "firmware.install", "progress", map[string]any{"name": "firmware.install", "stage": "s"}))
	ui.next("operation")
	if !strings.Contains(string(r.b.connection(admin.holder(), "x", "")), `"activeOperation"`) {
		t.Fatal("not in the snapshot")
	}
}

func TestMessagesForPanelsElsewhereGoThroughTheRelay(t *testing.T) {
	r := newRig(t, slow)
	br := r.bridge("a")
	e := event("result", "r1", "device.probe", "result", map[string]any{})
	e["replyTo"] = "u7-h0-elsewhere"
	r.b.heard(r.line())
	br.send(e)
	wait(t, func() bool { u := r.records(dirUp); return len(u) > 0 && u[len(u)-1].To == "u7-h0-elsewhere" })
	r.f.fail("Append", 1)
	br.send(e)
	br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "ping"})
	br.next("pong")
}

func TestTheInstanceOfTheBridgeReadsWhatOthersSendIt(t *testing.T) {
	r := newRig(t, slow)
	br := r.bridge("a")
	ui, client := r.panel()
	ctx := context.Background()
	h := r.b.localHelper(admin.holder())
	add := func(rec any) {
		t.Helper()
		raw, ok := rec.(string)
		if !ok {
			raw = string(marshal(rec))
		}
		if _, err := r.st.AppendRelayMessage(ctx, relayChannel("h1"), dirDown, raw); err != nil {
			t.Fatal(err)
		}
	}
	other := func(typ string, msg []byte) relayRecord {
		return relayRecord{Origin: "other", Type: typ, Message: msg, Actor: admin}
	}
	cmd := command(t, client, "d1", "device.probe", `{}`)
	add(other(relayCommand, cmd.Encode()))
	add("not json")
	r.b.readDown(h)
	if m := br.next("command"); m["id"] != "d1" {
		t.Fatal(m)
	}
	// A reused id is refused, and the panel is told.
	add(other(relayCommand, command(t, client, "d1", "device.disconnect", `{}`).Encode()))
	r.b.readDown(h)
	if m := ui.next("error"); m["error"].(map[string]any)["message"] != ErrReused.Error() {
		t.Fatal(m)
	}
	add(other(relaySync, nil))
	r.b.readDown(h)
	if up := r.records(dirUp); len(up) == 0 || !strings.Contains(string(up[len(up)-1].Message), `"connected":true`) {
		t.Fatal(up)
	}
	add(other(relayCommand, cmd.Encode()))
	r.f.fail("Delete", 1)
	r.b.readDown(h)
	r.f.fail("Read", 1)
	r.b.readDown(h)
	r.f.heal()
	add(other(relayTakeover, nil))
	r.b.readDown(h)
	if got := br.closed(); got != bridgeproto.CloseReplaced {
		t.Fatal(got)
	}
}

func TestAnInstanceWithPanelsOnlyReadsWhatTheBridgeSent(t *testing.T) {
	r := newRig(t, slow)
	ui, client := r.panel()
	ctx := context.Background()
	add := func(rec relayRecord) {
		t.Helper()
		if _, err := r.st.AppendRelayMessage(ctx, relayChannel("h1"), dirUp, string(marshal(rec))); err != nil {
			t.Fatal(err)
		}
	}
	add(relayRecord{Origin: "other", To: "u9-nobody", Message: []byte(`{"kind":"no"}`)})
	add(relayRecord{Origin: "other", To: client, Message: []byte(`{"kind":"mine"}`)})
	add(relayRecord{Origin: "other", Message: []byte(`{"kind":"all"}`)})
	r.f.fail("Delete", 1)
	r.b.readUp(admin.holder())
	ui.next("mine")
	ui.next("all")
	r.f.heal()
	r.b.mu.Lock()
	r.b.lineOf(admin.holder()).synced = time.Time{}
	r.b.mu.Unlock()
	r.f.fail("Append", 1)
	r.b.readUp(admin.holder())
	r.f.heal()
	// Who is connected elsewhere is read from the database.
	now := time.Now()
	if err := r.reg.AcquireRun(ctx, "h1", "elsewhere", now, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	p2, _ := r.dial("/ui")
	if m := p2.next("ready"); m["connected"] != true || m["helperId"] != "h1" {
		t.Fatal(m)
	}
	r.f.fail("Last", 1)
	if p, code := r.dial("/ui"); p != nil || code != 503 {
		t.Fatal(code)
	}
	r.f.heal()
	if res, err := http.Get(r.srv.URL + "/ui"); err != nil || res.StatusCode != http.StatusUpgradeRequired {
		t.Fatal(res, err)
	}
}

func TestPanelsThatDoNotReadOrAnswerAreDropped(t *testing.T) {
	u := &uiConn{out: make(chan []byte), done: make(chan struct{})}
	u.send(nil)
	u.send(nil) // closing twice does nothing
	select {
	case <-u.done:
	default:
		t.Fatal("not dropped")
	}

	r := newRig(t, slow)
	ui, _ := r.panel()
	r.b.mu.Lock()
	for _, c := range r.b.uis {
		c.close()
	}
	r.b.mu.Unlock()
	if got := ui.closed(); got != websocket.StatusGoingAway {
		t.Fatal(got)
	}

	// A panel that stops answering pings is let go.
	q := newRig(t, Timings{Fast: time.Hour, UIPing: 2 * time.Millisecond})
	ws, _, err := websocket.Dial(context.Background(), q.srv.URL+"/ui", nil)
	if err != nil {
		t.Fatal(err)
	}
	wait(t, func() bool { q.b.mu.Lock(); defer q.b.mu.Unlock(); return len(q.b.uis) == 1 })
	ws.CloseNow()
	wait(t, func() bool { q.b.mu.Lock(); defer q.b.mu.Unlock(); return len(q.b.uis) == 0 })

	// Writing to a panel that is gone ends it.
	w := newRig(t, slow)
	ws, _, err = websocket.Dial(context.Background(), w.srv.URL+"/ui", nil)
	if err != nil {
		t.Fatal(err)
	}
	wait(t, func() bool { w.b.mu.Lock(); defer w.b.mu.Unlock(); return len(w.b.uis) == 1 })
	ws.CloseNow()
	for range uiQueue / 2 {
		w.b.broadcast(w.line(), []byte(`{}`), false)
	}
	wait(t, func() bool { w.b.mu.Lock(); defer w.b.mu.Unlock(); return len(w.b.uis) == 0 })
}

func TestAPanelThatTakesNothingIsLetGo(t *testing.T) {
	old := writeTimeout
	t.Cleanup(func() { writeTimeout = old })
	gone := func(r *rig) {
		t.Helper()
		wait(t, func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return len(r.b.uis) == 0 })
	}
	// The first message cannot be written; a ping that nobody answers. The clients never read.
	for timeout, ping := range map[time.Duration]time.Duration{time.Nanosecond: time.Hour, 200 * time.Millisecond: 2 * time.Millisecond} {
		writeTimeout = timeout
		r := newRig(t, Timings{Fast: time.Hour, UIPing: ping})
		ws, _, err := websocket.Dial(context.Background(), r.srv.URL+"/ui", nil)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
		gone(r)
		ws.CloseNow()
		r.b.Close()
	}
}

func TestThePollSlowsDownWhenNothingHappens(t *testing.T) {
	r := newRig(t, Timings{Fast: time.Millisecond, Medium: 2 * time.Millisecond, Idle: 3 * time.Millisecond, FastFor: time.Second, MediumFor: time.Minute})
	if got := r.b.next(); got != time.Hour {
		t.Fatal("no socket:", got)
	}
	r.panel()
	for _, tc := range []struct {
		quiet, want time.Duration
	}{{0, time.Millisecond}, {30 * time.Second, 2 * time.Millisecond}, {time.Hour, 3 * time.Millisecond}} {
		r.b.mu.Lock()
		l := r.b.lineOf(admin.holder())
		l.active = time.Now().Add(-tc.quiet)
		got := r.b.period(l)
		r.b.mu.Unlock()
		if got != tc.want {
			t.Errorf("quiet for %s: %s", tc.quiet, got)
		}
	}
}

// relay counts the reads of the relay.
func TestAnIdleBridgeSocketAsksTheDatabaseOncePerIdlePeriod(t *testing.T) {
	r := newRig(t, Timings{Fast: time.Millisecond, Medium: time.Millisecond, Idle: 100 * time.Millisecond, FastFor: time.Millisecond, MediumFor: 2 * time.Millisecond})
	r.bridge("a")
	time.Sleep(50 * time.Millisecond)
	r.f.fail("Read", 1000)
	time.Sleep(450 * time.Millisecond)
	r.f.mu.Lock()
	n := r.f.calls["Read"]
	r.f.mu.Unlock()
	if n > 6 {
		t.Errorf("%d reads in 450 ms with a period of 100 ms", n)
	}
}

func TestDefaultTimings(t *testing.T) {
	d := Timings{}.withDefaults()
	if d.Lease != 45*time.Second || d.Fast != 250*time.Millisecond || d.Medium != time.Second || d.Idle != 5*time.Second || d.FastFor != 30*time.Second {
		t.Fatalf("%+v", d)
	}
}

// sync sends a ping and waits for the pong: what was sent before it has been handled.
func (p *peer) sync() {
	p.t.Helper()
	p.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "ping"})
	p.next("pong")
}

func TestNothingIsRelayedUntilAnotherInstanceIsKnownToListen(t *testing.T) {
	r := newRig(t, slow)
	br := r.bridge("a")
	br.sync()
	before := len(r.records(dirUp)) // the connection itself is announced
	e := event("result", "r1", "device.probe", "result", map[string]any{})
	e["replyTo"] = "u7-h0-elsewhere"
	hello := map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "hello", "snapshot": map[string]any{"state": "connected"}}
	for range 3 {
		br.send(hello)
		br.send(e)
	}
	br.sync()
	if got := r.records(dirUp); len(got) != before {
		t.Fatalf("%d rows for nobody", len(got)-before)
	}
	// A command relayed from another instance shows that it has a panel.
	if _, err := r.st.AppendRelayMessage(context.Background(), relayChannel("h1"), dirDown,
		string(marshal(relayRecord{Origin: "other", Type: relayCommand, Actor: admin, Message: command(t, "u7-h0-x", "d1", "device.probe", `{}`).Encode()}))); err != nil {
		t.Fatal(err)
	}
	r.b.readDown(r.b.localHelper(admin.holder()))
	br.send(e)
	br.send(hello)
	br.sync()
	if got := r.records(dirUp); len(got) != before+2 {
		t.Fatalf("%d rows", len(got)-before)
	}
}

func TestAnInstanceWithPanelsAsksANewBridgeInstanceAtOnce(t *testing.T) {
	r := newRig(t, slow)
	r.panel()
	r.b.readUp(admin.holder()) // the first sync
	syncs := len(r.records(dirDown))
	if _, err := r.st.AppendRelayMessage(context.Background(), relayChannel("h1"), dirUp,
		string(marshal(relayRecord{Origin: "other", Message: []byte(`{"kind":"connection"}`)}))); err != nil {
		t.Fatal(err)
	}
	r.b.readUp(admin.holder())
	r.b.readUp(admin.holder()) // the next poll, long before the next sync is due
	if got := len(r.records(dirDown)); got != syncs+1 {
		t.Fatal(got, syncs)
	}
}

func TestABridgeThatSaysTooMuchIsCutOff(t *testing.T) {
	r := newRig(t, slow)
	br := r.bridge("a")
	ping := []byte(`{"protocol":"yow.bridge","version":1,"kind":"ping"}`)
	go func() {
		for range 4 * EventBurst {
			if br.ws.Write(context.Background(), websocket.MessageText, []byte(`{"protocol":"yow.bridge","version":1,"kind":"x"}`)) != nil {
				return
			}
		}
		_ = br.ws.Write(context.Background(), websocket.MessageText, ping)
	}()
	if got := br.closed(); got != websocket.StatusTryAgainLater {
		t.Fatal(got)
	}
}

func TestTheRelayIsTrimmed(t *testing.T) {
	r := newRig(t, slow)
	ctx := context.Background()
	for range relayCap + 20 {
		if err := r.b.publish(ctx, "h1", dirUp, relayRecord{}); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(r.records(dirUp)); got != relayCap {
		t.Fatal(got)
	}
	r.f.fail("DeleteAll", 1) // a trim that fails is only logged
	if err := r.b.publish(ctx, "h1", dirUp, relayRecord{}); err != nil {
		t.Fatal(err)
	}
}

func TestACommandNobodyTakesDoesNotStayInTheRelay(t *testing.T) {
	ctx := context.Background()
	elsewhere := func(r *rig) {
		t.Helper()
		now := time.Now()
		if err := r.reg.AcquireRun(ctx, "h1", "elsewhere", now, now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	send := func(r *rig) {
		t.Helper()
		if err := r.b.Command(ctx, admin, command(t, "u7-h0-x", "c1", "device.probe", `{}`)); err != nil {
			t.Fatal(err)
		}
	}
	tm := slow
	tm.Stale = 2 * time.Millisecond
	r := newRig(t, tm)
	elsewhere(r)
	send(r)
	wait(t, func() bool { return len(r.records(dirDown)) == 0 })
	r.f.fail("Append", 1)
	if err := r.b.Command(ctx, admin, command(t, "u7-h0-x", "c2", "device.probe", `{}`)); !errors.Is(err, errFault) {
		t.Fatal(err)
	}
	r.f.fail("Delete", 1) // a removal that fails is only logged
	send(r)
	r.b.Close()
	// A server that stops removes it at once, and one that has stopped starts nothing.
	q := newRig(t, slow)
	elsewhere(q)
	send(q)
	q.b.Close()
	if got := q.records(dirDown); len(got) != 0 {
		t.Fatal(got)
	}
	q.b.expireRelayed(1)
}

func TestWhatWaitsForABridgeGoesWithItsSocket(t *testing.T) {
	r := newRig(t, slow)
	ctx := context.Background()
	add := func() {
		t.Helper()
		if _, err := r.st.AppendRelayMessage(ctx, relayChannel("h1"), dirDown, string(marshal(relayRecord{Origin: "other", Type: relaySync}))); err != nil {
			t.Fatal(err)
		}
	}
	gone := func() {
		t.Helper()
		wait(t, func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return r.b.helpers == 0 })
	}
	br := r.bridge("a")
	add()
	br.ws.CloseNow()
	gone()
	if got := r.records(dirDown); len(got) != 0 {
		t.Fatal("after the detach:", got)
	}
	br = r.bridge("a")
	add()
	if err := r.b.Revoke(ctx, "h1"); err != nil {
		t.Fatal(err)
	}
	br.closed()
	gone()
	// Only the notice for another instance, which may have the bridge by now, is left.
	if got := r.records(dirDown); len(got) != 1 || got[0].Type != relayRevoke {
		t.Fatal("after the revoke:", got)
	}
}

func TestAnOldSocketLeavesTheLeaseThatWasRenewedElsewhere(t *testing.T) {
	r := newRig(t, slow)
	ctx := context.Background()
	br := r.bridge("a")
	// The same run connects to another instance, which this one has not heard of yet.
	now := time.Now().Add(time.Second)
	if err := r.reg.AcquireRun(ctx, "h1", "a", now, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.AppendRelayMessage(ctx, relayChannel("h1"), dirDown, "waiting for the new socket"); err != nil {
		t.Fatal(err)
	}
	br.ws.CloseNow()
	wait(t, func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return r.b.helpers == 0 })
	if st, err := r.b.Status(ctx, admin.UserID, 0); err != nil || !st.Connected {
		t.Fatal("the lease was released", st, err)
	}
	if got := r.records(dirDown); len(got) == 0 {
		t.Fatal("dropped what waits for the other socket")
	}
}

func TestCommandsWithoutRepliesAreForgotten(t *testing.T) {
	r := newRig(t, slow)
	ctx := context.Background()
	br := r.bridge("a")
	ui, client := r.panel()
	ask := func(id, name, params string) {
		t.Helper()
		if err := r.b.Command(ctx, admin, command(t, client, id, name, params)); err != nil {
			t.Fatal(err)
		}
	}
	waiting := func() (ids []string) {
		r.b.mu.Lock()
		defer r.b.mu.Unlock()
		for id := range r.b.lineOf(admin.holder()).pending {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		return ids
	}
	ask("old", "device.probe", `{}`)
	ask("e1", "device.enroll", `{"approved":true}`)
	ask("busy", "device.probe", `{}`)
	r.b.mu.Lock()
	l := r.b.lineOf(admin.holder())
	for id, p := range l.pending {
		p.at = p.at.Add(-time.Hour)
		l.pending[id] = p
	}
	for op, w := range l.enrols {
		w.at = w.at.Add(-time.Hour)
		l.enrols[op] = w
	}
	r.b.mu.Unlock()
	br.send(event("progress", "busy", "device.probe", "progress", map[string]any{})) // heard of: kept
	ui.next("progress")
	ask("new", "device.probe", `{}`)
	if got := waiting(); !slices.Equal(got, []string{"busy", "new"}) || len(l.enrols) != 0 {
		t.Fatal(got, len(l.enrols))
	}
	// An enrolment that is heard of is kept too.
	ask("e2", "device.enroll", `{"approved":true}`)
	r.b.mu.Lock()
	w := l.enrols["o-e2"]
	w.at = w.at.Add(-time.Hour)
	l.enrols["o-e2"] = w
	r.b.mu.Unlock()
	br.send(event("progress", "e2", "device.enroll", "progress", map[string]any{}))
	ui.next("progress")
	ask("g1", "operation.get", `{"operationId":"o-busy"}`)
	if len(l.enrols) != 1 {
		t.Fatal("forgot the enrolment")
	}
	// What is still running stays; a final event of the operation ends it.
	br.send(event("result", "g1", "operation.get", "result", event("progress", "busy", "device.probe", "progress", map[string]any{})))
	ui.next("result")
	if got := waiting(); !slices.Contains(got, "busy") {
		t.Fatal(got)
	}
	ask("g2", "operation.get", `{"operationId":"o-busy"}`)
	br.send(event("result", "g2", "operation.get", "result", event("result", "busy", "device.probe", "result", map[string]any{})))
	ui.next("result")
	if got := waiting(); !slices.Equal(got, []string{"e2", "new"}) {
		t.Fatal(got)
	}
}

// An invitation pairs a bridge once; the same attempt may repeat its exchange, another is refused.
func TestTheExchangePairsABridgeAndCanBeRetried(t *testing.T) {
	r := newRig(t, slow)
	ctx := context.Background()
	inv, err := r.b.Invite(ctx, admin.UserID, 3, "https://yow.example")
	if err != nil || inv.Version != bridgeproto.Version || inv.Token == "" || inv.Server != "https://yow.example" || inv.ExpiresAt == 0 {
		t.Fatalf("%+v %v", inv, err)
	}
	req := bridgeproto.ExchangeRequest{Token: inv.Token, AttemptID: "attempt-1"}
	first, err := r.b.Exchange(ctx, req)
	if err != nil || first.Credential == "" || first.HelperID == "" || first.ExpiresAt == 0 ||
		first.Credential != bridgeproto.DeriveCredential(req.Token, req.AttemptID) {
		t.Fatalf("%+v %v", first, err)
	}
	// The bridge may repeat the same attempt when its reply was lost.
	if again, err := r.b.Exchange(ctx, req); err != nil || again != first {
		t.Fatalf("%+v %v", again, err)
	}
	// Another attempt of a used invitation, and an unknown invitation, are refused.
	for _, req := range []bridgeproto.ExchangeRequest{
		{Token: inv.Token, AttemptID: "attempt-2"}, {Token: bridgeproto.NewToken(), AttemptID: "a"},
	} {
		if _, err := r.b.Exchange(ctx, req); !errors.Is(err, ErrBadInvitation) {
			t.Errorf("%+v: %v", req, err)
		}
	}
	r.mu.Lock()
	paired := r.paired
	r.mu.Unlock()
	if len(paired) != 1 || paired[0] != [2]int64{admin.UserID, 3} {
		t.Fatalf("paired %v", paired)
	}
}

// An attempt cannot continue a bridge that is older than a fresh pairing would be, nor replace a
// live one.
func TestTheExchangeRefusesAnOldAttemptAndALiveBridge(t *testing.T) {
	t.Run("old attempt", func(t *testing.T) {
		r := newRig(t, slow)
		ctx := context.Background()
		token, attempt := bridgeproto.NewToken(), "attempt-1"
		cred := bridgeproto.DeriveCredential(token, attempt)
		if err := r.reg.CreateBridge(ctx, yowstore.Bridge{HelperID: "h9", CredentialHash: bridgeproto.Hash(cred), UserID: 8,
			ExpiresAt: time.Now().Add(time.Minute)}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.b.Exchange(ctx, bridgeproto.ExchangeRequest{Token: token, AttemptID: attempt}); !errors.Is(err, ErrBadInvitation) {
			t.Fatal(err)
		}
	})
	t.Run("live bridge", func(t *testing.T) {
		r := newRig(t, slow)
		ctx := context.Background()
		now := time.Now()
		if err := r.reg.AcquireRun(ctx, "h1", "run", now, now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		inv, err := r.b.Invite(ctx, admin.UserID, 0, "https://yow.example")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.b.Exchange(ctx, bridgeproto.ExchangeRequest{Token: inv.Token, AttemptID: "a"}); !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
	})
}

// A user cannot send commands faster than the burst of the limiter.
func TestAUserCannotFloodTheBridgeWithCommands(t *testing.T) {
	tm := slow
	tm.Now = func() time.Time { return time.Unix(1766000000, 0) }
	r := newRig(t, tm)
	ctx := context.Background()
	br := r.bridge("a")
	_, client := r.panel()
	for i := range CommandsPerSecond {
		if err := r.b.Command(ctx, admin, command(t, client, "c"+strconv.Itoa(i), "device.probe", `{}`)); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := r.b.Command(ctx, admin, command(t, client, "over", "device.probe", `{}`)); !errors.Is(err, ErrRate) {
		t.Fatal(err)
	}
	for range CommandsPerSecond {
		br.next("command")
	}
}

// A probe reply is observed for the authenticated holder of the bridge.
func TestAProbeReplyIsObserved(t *testing.T) {
	r := newRig(t, slow)
	ctx := context.Background()
	br := r.bridge("a")
	ui, client := r.panel()
	if err := r.b.Command(ctx, admin, command(t, client, "p1", "device.probe", `{}`)); err != nil {
		t.Fatal(err)
	}
	br.next("command")
	br.send(event("result", "p1", "device.probe", "result", map[string]any{"mac": "aabbccddeeff", "model": "WBS06",
		"name": "Body", "firmwareVersion": 100, "supported": true, "transport": "ble", "secret": "0123456789abcdef"}))
	ui.next("result")
	wait(t, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return len(r.observed) == 1
	})
	r.mu.Lock()
	got, forUser := r.observed[0], r.observeFor[0]
	r.mu.Unlock()
	if got.MAC != "AABBCCDDEEFF" || got.Model != "WBS06" || got.Secret != "0123456789abcdef" || forUser != admin.UserID {
		t.Fatalf("%+v for %d", got, forUser)
	}
}

// The two ways a bridge is refused before its socket is served: its run lease is held, and its
// heartbeat ends.
func TestRActionOnTheLeaseOfABridge(t *testing.T) {
	t.Run("a live run refuses another", func(t *testing.T) {
		r := newRig(t, slow)
		now := time.Now()
		if err := r.reg.AcquireRun(context.Background(), "h1", "other", now, now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		if p, code := r.dial("/bridge?run=a"); p != nil || code != http.StatusConflict {
			t.Fatal(code)
		}
	})
	t.Run("a silent bridge loses its lease", func(t *testing.T) {
		r := newRig(t, Timings{Lease: 50 * time.Millisecond, Fast: time.Hour, Medium: time.Hour, Idle: time.Hour, Sync: time.Hour, UIPing: time.Hour})
		p := r.bridge("a")
		if got := p.closed(); got != bridgeproto.CloseReplaced {
			t.Fatal(got)
		}
	})
}

// A panel whose user has no bridge is left alone by the recheck, and one whose right is gone is
// closed.
func TestAPanelIsRechecked(t *testing.T) {
	t.Run("no bridge", func(t *testing.T) {
		r := newRig(t, slow)
		if err := r.reg.RevokeBridge(context.Background(), "h1"); err != nil {
			t.Fatal(err)
		}
		ui, _ := r.panel()
		r.b.checkRights(context.Background(), admin.holder())
		select {
		case code := <-ui.code:
			t.Fatal("closed", code)
		default:
		}
	})
	t.Run("right lost", func(t *testing.T) {
		r := newRig(t, Timings{Fast: time.Hour, Medium: time.Hour, Idle: time.Hour, Sync: time.Hour, UIPing: time.Hour, Recheck: time.Millisecond})
		var allowed atomic.Bool
		allowed.Store(true)
		r.uiAllowed = func(context.Context) bool { return allowed.Load() }
		ui, _ := r.panel()
		allowed.Store(false)
		if got := ui.closed(); got != websocket.StatusPolicyViolation {
			t.Fatal(got)
		}
	})
}

// A bridge sending a message that is not JSON is closed with that reason.
func TestAMessageThatIsNotJSONClosesTheBridge(t *testing.T) {
	r := newRig(t, slow)
	p := r.bridge("a")
	p.send([]byte("not json"))
	if got := p.closed(); got != bridgeproto.CloseNotJSON {
		t.Fatal(got)
	}
}
