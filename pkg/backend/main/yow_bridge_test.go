package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/bcrypt"

	"github.com/trueforge-org/dexafix/pkg/frontend"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	sharedbridge "github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalebackend "github.com/trueforge-org/dexafix/pkg/withings/backend"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
)

const (
	bridgeSecret  = "current-secret-0123456789abcdef"
	bridgeYow     = "yow-secret-0123456789abcdef012345"
	bridgeSession = "root-session-token-0123456789abcdef"
)

// shortBridgeTimings makes the broker's clocks fast enough for a test. The bridge's instance forgets
// the panels of another after three Syncs without word, and drops their replies then, so Sync stays
// long enough for a loaded machine.
func shortBridgeTimings(t *testing.T, edit func(*bridgebackend.Timings)) {
	t.Helper()
	old := yowBridgeTimings
	t.Cleanup(func() { yowBridgeTimings = old })
	yowBridgeTimings = bridgebackend.Timings{Fast: 5 * time.Millisecond, Medium: 10 * time.Millisecond, Idle: 20 * time.Millisecond, Sync: time.Second}
	if edit != nil {
		edit(&yowBridgeTimings)
	}
}

// bridgeNode is one api process with its web process and its gateway, on real connections.
type bridgeNode struct {
	b        *Backend
	api, web *httptest.Server
	public   *httptest.Server // the public API, where the bridge connects
	gw       string           // the gateway's address, for the scales
	client   *apiclient.Client
}

type bridgeRig struct {
	t     *testing.T
	st    *sqlstore.Store
	reg   *yowstore.SQL
	mats  *matstore.SQL
	admin models.User
	bridgeNode
}

func newBridgeRig(t *testing.T) *bridgeRig {
	t.Helper()
	ctx := context.Background()
	st, err := sqlstore.Open(ctx, sqlstore.DriverSQLite, "file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared&_pragma=foreign_keys(1)", append(yowstore.Options(), matstore.Options()...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r := &bridgeRig{t: t, st: st, reg: yowstore.NewSQL(st.DB(), st.Sealer()), mats: matstore.NewSQL(st.DB(), st.Sealer())}
	if r.admin, err = st.CreateUser(ctx, "root"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserRole(ctx, r.admin.ID, models.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err := st.PutIdentity(ctx, models.Identity{UserID: r.admin.ID, Provider: models.ProviderLocal, Subject: localSubject(r.admin.ID), Secret: string(hash)}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, hashToken(bridgeSession), r.admin.ID, "password", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSetting(ctx, settingYowEnabled, valueEnabled); err != nil {
		t.Fatal(err)
	}
	r.bridgeNode = r.node()
	r.origin("http://" + r.gw)
	return r
}

// node starts an api, a web and a gateway process on the rig's database.
func (r *bridgeRig) node() (n bridgeNode) {
	t := r.t
	t.Helper()
	ctx := context.Background()
	var err error
	n.b, err = NewBackend(r.st, testBody(r.st), WithYOW(r.reg, r.reg), WithWSM02(r.mats, r.mats))
	if err != nil {
		t.Fatal(err)
	}
	n.b.internalBudget = nil // the broker's own limits are under test
	n.b.SetServiceSecrets(bridgeSecret)
	n.b.SetYowSecrets(bridgeYow)
	n.api = httptest.NewServer(n.b.InternalHandler())
	t.Cleanup(n.api.Close)
	t.Cleanup(n.b.Close)
	if n.client, err = apiclient.New(n.api.URL, nil, bridgeSecret); err != nil {
		t.Fatal(err)
	}
	f, err := frontend.NewFrontend(n.client)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.RefreshConfig(ctx); err != nil {
		t.Fatal(err)
	}
	f.DisableLimits() // the broker's own limits are under test
	n.web = httptest.NewServer(f.Handler())
	t.Cleanup(n.web.Close)
	t.Cleanup(f.Close)
	n.public = httptest.NewServer(n.b.APIHandler())
	t.Cleanup(n.public.Close)
	setBaseURL(t, n.b, n.public.URL)
	sc, err := scaleapi.New(n.api.URL, nil, bridgeYow)
	if err != nil {
		t.Fatal(err)
	}
	gw, err := scalegateway.Start(ctx, sc, scalegateway.StartOptions{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gw.Close)
	n.gw = gw.Addrs()[0].String()
	r.wait("the gateway's settings", func() bool { return gw.G.Ready(ctx) == nil })
	return n
}

func (r *bridgeRig) origin(o string) {
	r.t.Helper()
	if err := r.st.PutSetting(context.Background(), settingYowOrigin, o); err != nil {
		r.t.Fatal(err)
	}
	if err := r.b.ReloadSettings(context.Background()); err != nil {
		r.t.Fatal(err)
	}
	if r.bridgeNode.public != nil {
		setBaseURL(r.t, r.b, r.bridgeNode.public.URL)
	}
}

func (r *bridgeRig) wait(what string, ok func() bool) {
	r.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			r.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(3 * time.Millisecond)
	}
}

// post sends a call of the administrator's own bridge to the api, as the web process does; an empty
// body makes it a GET.
func (r *bridgeRig) post(n bridgeNode, path, body string) (int, map[string]any) {
	r.t.Helper()
	method := "POST"
	if body == "" {
		method = "GET"
	}
	code, out := r.root().call(n, method, "/bridge/"+path, body)
	if msg, ok := out["message"]; ok && code >= 400 {
		out["error"] = msg
	}
	return code, out
}

// revoke ends the pairing with this id, as the administrator's page of all bridges does.
func (r *bridgeRig) revoke(n bridgeNode, helperID string) (int, map[string]any) {
	r.t.Helper()
	return r.root().call(n, "POST", "/admin/yow/bridges/"+helperID+"/revoke", "")
}

func (r *bridgeRig) invite() []byte {
	r.t.Helper()
	return r.inviteAt(r.bridgeNode)
}

func (r *bridgeRig) inviteAt(n bridgeNode) []byte {
	r.t.Helper()
	code, out := r.post(n, "invitations", `{}`)
	if code != 200 {
		r.t.Fatalf("invitation: %d %v", code, out)
	}
	raw, _ := json.Marshal(out)
	return raw
}

// bridge makes a simulated bridge with its scale.
func (r *bridgeRig) bridge() (*bridgesim.Bridge, *scalesim.Scale) {
	r.t.Helper()
	scale, err := scalesim.New(scalesim.WBS13, flowMAC, flowSecret)
	if err != nil {
		r.t.Fatal(err)
	}
	b := bridgesim.New(scale)
	// A ping costs the api a few queries. Pings that come faster than a loaded machine answers them
	// queue up in front of the replies to the commands, without end.
	b.PingInterval = 250 * time.Millisecond
	return b, scale
}

// pair pairs a simulated bridge with the administrator of the rig, through node n: the invitation
// names the Base URL, which is n's public API.
func (r *bridgeRig) pair(n bridgeNode, b *bridgesim.Bridge) {
	r.t.Helper()
	setBaseURL(r.t, n.b, n.public.URL) // a reload of the settings forgets it
	if err := b.Pair(context.Background(), r.inviteAt(n)); err != nil {
		r.t.Fatal(err)
	}
}

type served struct {
	s      *bridgesim.Socket
	done   chan error
	closed websocket.StatusCode
}

func (r *bridgeRig) serve(b *bridgesim.Bridge) *served {
	r.t.Helper()
	s, err := b.Dial(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	out := &served{s: s, done: make(chan error, 1)}
	go func() { out.done <- s.Serve(ctx) }()
	r.t.Cleanup(func() { cancel(); s.Close() })
	return out
}

func (r *bridgeRig) ended(s *served) websocket.StatusCode {
	r.t.Helper()
	select {
	case err := <-s.done:
		return websocket.CloseStatus(err)
	case <-time.After(10 * time.Second):
		r.t.Fatal("the bridge socket stayed open")
	}
	return 0
}

// panel is a panel's socket, through the web process.
type panel struct {
	r        *bridgeRig
	n        bridgeNode
	ws       *websocket.Conn
	id       string
	msgs     chan map[string]any
	mu       sync.Mutex
	raw      strings.Builder
	sent     int
	device   string
	gen      any
	closedAs websocket.StatusCode
	// send posts a command; nil posts it as the administrator.
	send func(body string) (int, map[string]any)
}

func (r *bridgeRig) dialPanel(n bridgeNode, header http.Header) (*websocket.Conn, *http.Response, error) {
	return websocket.Dial(context.Background(), n.web.URL+"/bridge/ui-socket", &websocket.DialOptions{HTTPHeader: header, HTTPClient: noRedirectClient()})
}

func panelHeader(n bridgeNode) http.Header {
	return http.Header{"Cookie": {sessionCookie + "=" + bridgeSession}, "Origin": {n.web.URL}}
}

func (r *bridgeRig) panel(n bridgeNode) *panel {
	r.t.Helper()
	ws, _, err := r.dialPanel(n, panelHeader(n))
	if err != nil {
		r.t.Fatal(err)
	}
	return r.readPanel(n, ws)
}

// readPanel collects what a panel's socket receives, from the ready message on.
func (r *bridgeRig) readPanel(n bridgeNode, ws *websocket.Conn) *panel {
	r.t.Helper()
	ws.SetReadLimit(1 << 20)
	p := &panel{r: r, n: n, ws: ws, msgs: make(chan map[string]any, 1000)}
	go func() {
		defer close(p.msgs)
		for {
			_, data, err := ws.Read(context.Background())
			if err != nil {
				p.closedAs = websocket.CloseStatus(err)
				return
			}
			p.mu.Lock()
			p.raw.Write(data)
			p.mu.Unlock()
			var m map[string]any
			_ = json.Unmarshal(data, &m)
			p.msgs <- m
		}
	}()
	r.t.Cleanup(func() { ws.CloseNow() })
	ready := p.next("ready", nil)
	p.id, _ = ready["clientId"].(string)
	return p
}

// next returns the next message of a kind that ok accepts, dropping the others.
func (p *panel) next(kind string, ok func(map[string]any) bool) map[string]any {
	p.r.t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case m, open := <-p.msgs:
			if !open {
				p.r.t.Fatalf("the panel closed while waiting for %s", kind)
			}
			if m["kind"] == kind && (ok == nil || ok(m)) {
				return m
			}
		case <-deadline:
			p.r.t.Fatalf("no %s message", kind)
		}
	}
}

func (p *panel) connected() {
	p.r.t.Helper()
	p.next("connection", func(m map[string]any) bool { return m["connected"] == true && m["snapshot"] != nil })
}

func (p *panel) command(name string, params map[string]any, extra map[string]any) (string, int, map[string]any) {
	p.r.t.Helper()
	p.sent++
	id := p.id[len(p.id)-8:] + "-" + strconv.Itoa(p.sent)
	if params == nil {
		params = map[string]any{}
	}
	c := map[string]any{"id": id, "operationId": "o-" + id, "name": name, "parameters": params, "replyTo": p.id}
	if p.device != "" {
		c["deviceId"] = p.device
	}
	if p.gen != nil {
		c["connectionGeneration"] = p.gen
	}
	for k, v := range extra {
		c[k] = v
	}
	raw, _ := json.Marshal(c)
	send := p.send
	if send == nil {
		send = func(body string) (int, map[string]any) { return p.r.post(p.n, "commands", body) }
	}
	code, out := send(string(raw))
	return id, code, out
}

// run sends a command and waits for its result.
func (p *panel) run(name string, params map[string]any, extra ...map[string]any) map[string]any {
	p.r.t.Helper()
	var x map[string]any
	if len(extra) > 0 {
		x = extra[0]
	}
	id, code, out := p.command(name, params, x)
	if code != 202 || out["id"] != id {
		p.r.t.Fatalf("%s: %d %v", name, code, out)
	}
	return p.reply(id)
}

func (p *panel) reply(id string) map[string]any {
	p.r.t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case m, open := <-p.msgs:
			if !open {
				p.r.t.Fatal("the panel closed")
			}
			if m["id"] == id && (m["kind"] == "result" || m["kind"] == "error") {
				return m
			}
		case <-deadline:
			p.r.t.Fatalf("no reply to %s", id)
		}
	}
}

func (p *panel) all() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.raw.String()
}

// setUp takes a scale from stock to enrolled through the panel.
func setUp(p *panel) {
	t := p.r.t
	t.Helper()
	must := func(m map[string]any) map[string]any {
		t.Helper()
		if m["kind"] != "result" {
			t.Fatalf("%v", m)
		}
		res, _ := m["result"].(map[string]any)
		return res
	}
	found := must(p.run("device.scan.start", map[string]any{"model": "WBS06"}))["candidates"].([]any)
	p.device = found[0].(map[string]any)["deviceId"].(string)
	p.gen = must(p.run("device.connect", nil))["connectionGeneration"]
	must(p.run("device.probe", nil))
	image := must(p.run("firmware.generate", map[string]any{"model": "WBS13"}))
	install := map[string]any{"artifactId": image["artifactId"], "sha256": image["sha256"], "confirmation": "FLASH"}
	must(p.run("firmware.install", install, nil))
	if !strings.Contains(p.all(), `"kind":"operation"`) {
		t.Fatal("no panel was told of the update")
	}
	p.gen = must(p.run("bridge.describe", nil))["connectionGeneration"] // the update restarted the scale
	must(p.run("device.probe", nil))
	must(p.run("device.set_server", map[string]any{"host": "yow.example", "transport": "https"}, nil))
	must(p.run("device.connect_wifi", map[string]any{"ssid": "home", "password": "wifi-battery-staple"}))
	must(p.run("device.set_time", map[string]any{"timeZone": "Europe/Amsterdam"}))
	if m := p.run("device.reveal_secret", nil, nil); m["result"].(map[string]any)["available"] != true {
		t.Fatalf("%v", m)
	}
	enrolled := must(p.run("device.enroll", map[string]any{"approved": true, "label": "Bathroom", "timeZone": "Europe/Amsterdam"}, nil))
	if enrolled["device"].(map[string]any)["mac"] == nil {
		t.Fatalf("%v", enrolled)
	}
	must(p.run("device.complete_setup", nil))
}

// withoutProbeSecret is what a panel got, without the secret of a probed identity: that one is shown
// on purpose (bridgeproto's allow-list), and nothing else of the set-up is.
func withoutProbeSecret(t *testing.T, raw string) string {
	t.Helper()
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if _, identity := x["secretAvailable"]; identity {
				delete(x, "secret")
			}
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	var out strings.Builder
	for d := json.NewDecoder(strings.NewReader(raw)); d.More(); {
		var m any
		if err := d.Decode(&m); err != nil {
			t.Fatal(err)
		}
		walk(m)
		b, _ := json.Marshal(m)
		out.Write(b)
	}
	return out.String()
}

// noSecrets fails when a secret of the setup shows up in what a browser got or in the audit log.
func noSecrets(t *testing.T, r *bridgeRig, p *panel) {
	t.Helper()
	events, err := r.st.ListAuditEvents(context.Background(), store.AuditFilter{})
	if err != nil {
		t.Fatal(err)
	}
	audit, _ := json.Marshal(events)
	for name, text := range map[string]string{"panel": withoutProbeSecret(t, p.all()), "audit": string(audit)} {
		for _, secret := range []string{flowSecret, "wifi-battery-staple", testPassword, "session_secret"} {
			if strings.Contains(text, secret) {
				t.Errorf("the %s holds %q", name, secret)
			}
		}
	}
	for _, want := range []string{`yow.bridge.command`, `name=firmware.install`, `ssid=\"home\"`, `yow.enroll`, `yow.bridge.pair`} {
		if !strings.Contains(string(audit), want) {
			t.Errorf("the audit lacks %s", want)
		}
	}
}

func TestABridgeSetsUpAScaleThroughTheWebTheApiAndTheGateway(t *testing.T) {
	patched := testPins(t)
	shortBridgeTimings(t, nil)
	r := newBridgeRig(t)
	storeImages(t, r.reg, patched)
	sim, scale := r.bridge()
	p := r.panel(r.bridgeNode)
	if code, out := r.post(r.bridgeNode, "status", ""); code != 200 || out["connected"] != false {
		t.Fatalf("status: %d %v", code, out)
	}
	if _, code, out := p.command("bridge.describe", nil, nil); code != 409 || out["error"] != bridgebackend.ErrDisconnected.Error() {
		t.Fatalf("no bridge: %d %v", code, out)
	}
	r.pair(r.bridgeNode, sim)
	r.serve(sim)
	p.connected()
	if code, out := r.post(r.bridgeNode, "status", ""); code != 200 || out["connected"] != true || out["helperId"] != sim.HelperID || out["run"] != sim.RunID || out["lastPing"] == nil {
		t.Fatalf("status: %d %v", code, out)
	}
	r.wait("a pong", func() bool { return sim.Pongs() > 0 })
	// A panel opened later gets the state at once.
	late := r.panel(r.bridgeNode)
	_ = late
	setUp(p)
	noSecrets(t, r, p)

	sc, err := r.reg.ScaleByMAC(context.Background(), flowMACRaw)
	if err != nil || sc.Secret != flowSecret {
		t.Fatalf("enrolled: %v %+v", err, sc.MAC)
	}
	dev, err := r.st.GetSharedDevice(context.Background(), sc.DeviceID)
	if err != nil || dev.Label != "Bathroom" || dev.TimeZone != "Europe/Amsterdam" {
		t.Fatalf("%v %+v", err, dev)
	}
	// The scale logs in at the gateway with the secret the bridge enrolled.
	(&yowRig{t: t, st: r.st, b: r.b, reg: r.reg, dev: dev, users: map[string]models.User{}}).member("alice", 1, "ALI")
	scale.Host, scale.Transport = "yow.example", "http"
	client, err := scale.NewClient(r.gw, scalesim.ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := scale.Session(context.Background(), client)
	if err != nil || res.Err() != nil {
		t.Fatalf("login: %v %v", err, res.Err())
	}

	// Revoking closes the socket, and the credential is over.
	s := r.serve(sim) // the same run replaces its socket
	p.connected()
	if code, out := r.revoke(r.bridgeNode, "nobody"); code != 404 {
		t.Fatalf("revoke nobody: %d %v", code, out)
	}
	if code, out := r.revoke(r.bridgeNode, sim.HelperID); code != 200 {
		t.Fatalf("revoke: %d %v", code, out)
	}
	if got := r.ended(s); got != bridgeproto.CloseRevoked {
		t.Fatalf("closed with %d", got)
	}
	p.next("connection", func(m map[string]any) bool { return m["connected"] == false })
	var status *bridgesim.StatusError
	if _, err := sim.Dial(context.Background()); !errors.As(err, &status) || status.Code != 401 {
		t.Fatalf("after the revoke: %v", err)
	}
}

func TestTwoInstancesShareTheBridgeThroughTheDatabase(t *testing.T) {
	patched := testPins(t)
	shortBridgeTimings(t, nil)
	r := newBridgeRig(t)
	storeImages(t, r.reg, patched)
	other := r.node()
	sim, _ := r.bridge()
	p := r.panel(r.bridgeNode) // the panel on one instance
	r.pair(other, sim)         // the bridge on the other
	s := r.serve(sim)
	p.connected()
	setUp(p)
	noSecrets(t, r, p)
	// A panel that opens later asks for the snapshot.
	late := r.panel(r.bridgeNode)
	late.connected()
	// What cannot be sent comes back as an error event.
	id, code, out := p.command("bridge.describe", nil, nil)
	if code != 202 {
		t.Fatalf("%d %v", code, out)
	}
	p.reply(id)
	if code, out := r.revoke(r.bridgeNode, sim.HelperID); code != 200 {
		t.Fatalf("revoke: %d %v", code, out)
	}
	if got := r.ended(s); got != bridgeproto.CloseRevoked {
		t.Fatalf("closed with %d", got)
	}
}

func TestABridgeThatMovesToAnotherInstanceLeavesTheOldOne(t *testing.T) {
	shortBridgeTimings(t, nil)
	r := newBridgeRig(t)
	other := r.node()
	sim, _ := r.bridge()
	r.pair(r.bridgeNode, sim)
	first := r.serve(sim)
	// Dial returns at the handshake; only a pong shows that the first instance has taken the socket. A
	// notice it wrote after the second one connected would close that one.
	r.wait("a pong", func() bool { return sim.Pongs() > 0 })
	sim.Server = other.public.URL
	second := r.serve(sim)
	if got := r.ended(first); got != bridgeproto.CloseReplaced {
		t.Fatalf("closed with %d", got)
	}
	p := r.panel(r.bridgeNode)
	if m := p.run("bridge.describe", nil); m["kind"] != "result" {
		t.Fatalf("%v", m)
	}
	select {
	case err := <-second.done:
		t.Fatal(err)
	default:
	}
}

func TestInvitationsAreUsedOnceExpireAndAreRefusedPolitely(t *testing.T) {
	shortBridgeTimings(t, nil)
	r := newBridgeRig(t)
	ctx := context.Background()
	exchange := func(token, attempt string) (int, map[string]any) {
		t.Helper()
		resp, err := http.Post(r.public.URL+sharedbridge.PathExchange, "application/json",
			strings.NewReader(`{"token":"`+token+`","attemptId":"`+attempt+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	r.origin("")
	if code, out := r.post(r.bridgeNode, "invitations", `{}`); code != 400 || !strings.Contains(out["error"].(string), "origin") {
		t.Fatalf("no origin: %d %v", code, out)
	}
	r.origin("http://" + r.gw)
	var old, inv struct{ Token string }
	_ = json.Unmarshal(r.invite(), &old)
	_ = json.Unmarshal(r.invite(), &inv)
	if code, _ := exchange(old.Token, "a1"); code != 401 {
		t.Fatalf("an invitation that was replaced: %d", code)
	}
	code, first := exchange(inv.Token, "a1")
	if code != 200 {
		t.Fatalf("exchange: %d %v", code, first)
	}
	if code, again := exchange(inv.Token, "a1"); code != 200 || again["credential"] != first["credential"] || again["helperId"] != first["helperId"] {
		t.Fatalf("the same attempt again: %d %v", code, again)
	}
	if code, out := exchange(inv.Token, "a2"); code != 401 || out["error"] != bridgeproto.MsgBadInvitation {
		t.Fatalf("another attempt: %d %v", code, out)
	}
	expired := bridgeproto.NewToken()
	if err := r.reg.CreateInvitation(ctx, yowstore.Invitation{TokenHash: bridgeproto.Hash(expired), UserID: r.admin.ID, ExpiresAt: time.Now().Add(-time.Second)}); err != nil {
		t.Fatal(err)
	}
	if code, _ := exchange(expired, "a1"); code != 401 {
		t.Fatalf("expired: %d", code)
	}
	// A bridge whose invitation was over long ago cannot repeat its attempt.
	stale := bridgeproto.NewToken()
	if err := r.reg.CreateBridge(ctx, yowstore.Bridge{HelperID: "stale", CredentialHash: bridgeproto.Hash(bridgeproto.DeriveCredential(stale, "a1")),
		ExpiresAt: time.Now().Add(bridgeproto.CredentialTTL - time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if code, _ := exchange(stale, "a1"); code != 401 {
		t.Fatalf("a late retry: %d", code)
	}
	// While a bridge is connected no other may take over.
	sim, _ := r.bridge()
	r.pair(r.bridgeNode, sim)
	s := r.serve(sim)
	r.wait("the bridge", func() bool { _, out := r.post(r.bridgeNode, "status", ""); return out["connected"] == true })
	_ = json.Unmarshal(r.invite(), &inv)
	if code, out := exchange(inv.Token, "a3"); code != 409 || out["error"] != bridgeproto.MsgBridgeBusy {
		t.Fatalf("busy: %d %v", code, out)
	}
	// A second process with the same credential waits.
	second, _ := r.bridge()
	second.Server, second.Credential = sim.Server, sim.Credential
	var status *bridgesim.StatusError
	if _, err := second.Dial(ctx); !errors.As(err, &status) || status.Code != 409 {
		t.Fatalf("a second run: %v", err)
	}
	second.RunID = "not a run id"
	if _, err := second.Dial(ctx); !errors.As(err, &status) || status.Code != 400 {
		t.Fatalf("a bad run id: %v", err)
	}
	s.s.Close()
	for i := 0; i < maxBridgeFailures+1; i++ {
		code, _ = exchange(bridgeproto.NewToken(), "a1")
	}
	if code != 429 {
		t.Fatalf("after many failures: %d", code)
	}
	// A right credential is still looked at (the bad run id is answered after it), a wrong one is not.
	if _, err := second.Dial(ctx); !errors.As(err, &status) || status.Code != 400 {
		t.Fatalf("a right credential after many failures: %v", err)
	}
	second.Credential = strings.Repeat("0", 64)
	if _, err := second.Dial(ctx); !errors.As(err, &status) || status.Code != 429 {
		t.Fatalf("the socket too: %v", err)
	}
}

// YOW's own bridge is not supported: its routes are gone from the gateway, which still serves the
// scales, and from the api's gateway door, whatever secret is shown.
func TestTheRoutesOfYOWsBridgeAreGone(t *testing.T) {
	r := newBridgeRig(t)
	ask := func(method, url, secret string) int {
		t.Helper()
		header := upgrade(strings.Repeat("0", 64))
		if secret != "" {
			header["X-Dexafix-Yow"] = secret
		}
		code, _ := send(t, method, url, "{}", header)
		return code
	}
	for _, c := range []struct{ method, url, secret string }{
		{"POST", "http://" + r.gw + "/api/bridge/exchange", ""},
		{"GET", "http://" + r.gw + "/api/bridge/socket", ""},
		{"POST", r.api.URL + "/internal/v1/yow/bridge/exchange", bridgeYow},
		{"GET", r.api.URL + "/internal/v1/yow/bridge/socket", bridgeYow},
	} {
		if code := ask(c.method, c.url, c.secret); code != http.StatusNotFound {
			t.Errorf("%s %s: %d, want 404", c.method, c.url, code)
		}
	}
	_, scale := r.bridge()
	client, err := scale.NewClient(r.gw, scalesim.ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	if resp, err := client.Do(context.Background(), "/once", "", "action=get"); err != nil || resp.Status != http.StatusOK {
		t.Fatalf("a scale's request: %v %+v", err, resp)
	}
}

func TestASilentBridgeLosesItsSocket(t *testing.T) {
	shortBridgeTimings(t, func(tm *bridgebackend.Timings) { tm.Lease = 250 * time.Millisecond })
	r := newBridgeRig(t)
	sim, _ := r.bridge()
	r.pair(r.bridgeNode, sim)
	sim.PingInterval = -1
	s := r.serve(sim)
	p := r.panel(r.bridgeNode)
	if got := r.ended(s); got != bridgeproto.CloseReplaced {
		t.Fatalf("closed with %d", got)
	}
	p.next("connection", func(m map[string]any) bool { return m["connected"] == false })
	sim.PingInterval = 50 * time.Millisecond
	alive := r.serve(sim)
	time.Sleep(600 * time.Millisecond)
	select {
	case err := <-alive.done:
		t.Fatal(err)
	default:
	}
}

func TestWhatTheBridgeSendsIsCheckedBeforeABrowserSeesIt(t *testing.T) {
	shortBridgeTimings(t, nil)
	r := newBridgeRig(t)
	sim, _ := r.bridge()
	r.pair(r.bridgeNode, sim)
	s := r.serve(sim)
	p := r.panel(r.bridgeNode)
	for _, k := range []bridgesim.FaultKind{bridgesim.Oversize, bridgesim.UnknownKind, bridgesim.Fail} {
		sim.Inject("device.scan.start", bridgesim.Fault{Kind: k})
		p.run("device.scan.start", map[string]any{"model": "WBS06"})
	}
	if strings.Contains(p.all(), "xxxxxxxx") || strings.Contains(p.all(), "gossip") {
		t.Error("a bad message reached the panel")
	}
	sim.Inject("device.scan.start", bridgesim.Fault{Kind: bridgesim.Malformed})
	p.command("device.scan.start", map[string]any{"model": "WBS06"}, nil)
	if got := r.ended(s); got != bridgeproto.CloseNotJSON {
		t.Fatalf("closed with %d", got)
	}
}

func TestCommandsAreCheckedAndCounted(t *testing.T) {
	var stopped atomic.Pointer[time.Time] // the clock of the command budget, once stopped
	shortBridgeTimings(t, func(tm *bridgebackend.Timings) {
		tm.Now = func() time.Time {
			if at := stopped.Load(); at != nil {
				return *at
			}
			return time.Now()
		}
	})
	r := newBridgeRig(t)
	sim, _ := r.bridge()
	r.pair(r.bridgeNode, sim)
	release := make(chan struct{})
	r.serve(sim)
	p := r.panel(r.bridgeNode)
	sim.Inject("device.scan.start", bridgesim.Fault{Kind: bridgesim.Slow, Release: release})
	id, code, out := p.command("device.scan.start", map[string]any{"model": "WBS06"}, nil)
	if code != 202 {
		t.Fatalf("%d %v", code, out)
	}
	for name, tc := range map[string]struct {
		body string
		code int
	}{
		"a reused id":           {`{"id":"` + id + `","operationId":"x","name":"device.probe","parameters":{},"replyTo":"` + p.id + `"}`, 409},
		"no panel":              {`{"id":"a","operationId":"b","name":"device.probe","parameters":{}}`, 409},
		"another admin's panel": {`{"id":"a","operationId":"b","name":"device.probe","parameters":{},"replyTo":"u999-h0-x"}`, 409},
		"an unknown command":    {`{"id":"a","operationId":"b","name":"device.brick","parameters":{}}`, 400},
		"a protocol":            {`{"protocol":"yow.bridge","id":"a","operationId":"b","name":"device.probe","parameters":{}}`, 400},
		"no object":             {`[]`, 400},
		"a password beside it":  {`{"id":"a","operationId":"b","name":"device.probe","parameters":{},"current":"x","replyTo":"` + p.id + `"}`, 400},
		"a zone of no kind":     {`{"id":"a","operationId":"b","name":"device.set_time","parameters":{"timeZone":"Nowhere/City"},"replyTo":"` + p.id + `"}`, 400},
		"not JSON":              {`{`, 400},
		"too big":               {`{"x":"` + strings.Repeat("x", 100<<10) + `"}`, 400},
	} {
		if code, out := r.post(r.bridgeNode, "commands", tc.body); code != tc.code {
			t.Errorf("%s: %d %v, want %d", name, code, out, tc.code)
		}
	}
	// The administrator's own zone, or UTC.
	if m := p.run("device.set_time", nil); m["kind"] != "error" { // the scan is still running
		t.Errorf("%v", m)
	}
	// Nothing refills from here on, however slow the machine is.
	at := time.Now()
	stopped.Store(&at)
	throttled := false
	for range 3 * bridgebackend.CommandsPerSecond {
		if _, code, out := p.command("bridge.describe", nil, nil); code == 429 {
			throttled = out["error"] == "Too many commands; slow down"
		}
	}
	if !throttled {
		t.Error("commands are not rate limited")
	}
	close(release)
}

func TestAPanelNeedsTheSameOriginAndALiveSession(t *testing.T) {
	shortBridgeTimings(t, func(tm *bridgebackend.Timings) { tm.Recheck = 20 * time.Millisecond })
	r := newBridgeRig(t)
	refused := func(name string, h http.Header, code int) {
		t.Helper()
		ws, resp, err := r.dialPanel(r.bridgeNode, h)
		if err == nil {
			ws.CloseNow()
			t.Errorf("%s: accepted", name)
		} else if resp == nil || resp.StatusCode != code {
			t.Errorf("%s: %v %v", name, resp, err)
		}
	}
	other := panelHeader(r.bridgeNode)
	other.Set("Origin", "https://evil.example")
	refused("another origin", other, 403)
	other.Del("Origin")
	refused("no origin", other, 403)
	other = panelHeader(r.bridgeNode)
	other.Del("Cookie")
	refused("nobody", other, 303)
	// The api checks on its own, whatever the web process does.
	req, _ := http.NewRequest("GET", r.api.URL+ownerBridgeUISocket, nil)
	for k, v := range map[string]string{apiclient.HeaderService: bridgeSecret, apiclient.HeaderCookie: sessionCookie + "=" + bridgeSession,
		apiclient.HeaderHost: "dexa.example", "Origin": "https://evil.example"} {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Errorf("at the api: %d", resp.StatusCode)
	}
	req.Header.Del("Origin")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 403 {
		t.Errorf("at the api without an origin: %v %v", resp, err)
	}
	if res, err := http.Get(r.web.URL + "/bridge/ui-socket"); err != nil || res.StatusCode != 426 {
		t.Errorf("no upgrade: %v %v", res, err)
	}
	var open []*panel
	for range bridgebackend.MaxUIPerPairing {
		open = append(open, r.panel(r.bridgeNode))
	}
	refused("one panel too many", panelHeader(r.bridgeNode), 429)
	// A session that ends closes its panels.
	if err := r.st.DeleteSession(context.Background(), hashToken(bridgeSession)); err != nil {
		t.Fatal(err)
	}
	for _, p := range open {
		for range p.msgs {
		}
		if p.closedAs != websocket.StatusPolicyViolation {
			t.Errorf("closed with %d", p.closedAs)
		}
	}
}

// The secrets of the other processes open neither the panel's socket (the service secret only, in
// its own header) nor the bridge's (a bridge's credential only).
func TestNoSecretOfAProcessOpensASocketItIsNotFor(t *testing.T) {
	r := newBridgeRig(t)
	get := func(url string, header map[string]string) int {
		code, _ := send(t, "GET", url, "", header)
		return code
	}
	for name, code := range map[string]int{
		"the yow secret as itself at the panel":   get(r.api.URL+ownerBridgeUISocket, map[string]string{"X-Dexafix-Yow": bridgeYow}),
		"the yow secret as the service's":         get(r.api.URL+ownerBridgeUISocket, map[string]string{apiclient.HeaderService: bridgeYow}),
		"the service secret as a credential":      get(r.public.URL+sharedbridge.PathSocket, upgrade(bridgeSecret)),
		"the yow secret as a bridge's credential": get(r.public.URL+sharedbridge.PathSocket, upgrade(bridgeYow)),
	} {
		if code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", name, code)
		}
	}
}

func TestTheSingleProcessCarriesTheSocketsWithoutTheNetwork(t *testing.T) {
	shortBridgeTimings(t, nil)
	r := newBridgeRig(t)
	h := r.b.InternalHandler()
	client, err := apiclient.New("http://backend.internal", &http.Client{Transport: apiclient.InProcess(h)}, bridgeSecret)
	if err != nil {
		t.Fatal(err)
	}
	f, err := frontend.NewFrontend(client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	f.SetSocketHandler(h)
	f.SetAPIHandler(r.b.APIHandler())
	n := r.bridgeNode
	n.web = httptest.NewServer(f.Handler())
	t.Cleanup(n.web.Close)
	n.public = n.web // one address for the pages and the bridge
	setBaseURL(t, n.b, n.web.URL)
	sim, _ := r.bridge()
	r.pair(n, sim)
	r.serve(sim)
	p := r.panel(n)
	if m := p.run("bridge.describe", nil); m["kind"] != "result" {
		t.Fatalf("%v", m)
	}
}

// bridgeFaults fails the calls of the YOW tables and the store that a test names.
type bridgeFaults struct {
	yowstore.Registry
	store.Store
	f *adminFaults
}

func (b bridgeFaults) BridgeByCredential(ctx context.Context, h string, now time.Time) (yowstore.Bridge, error) {
	if err := b.f.hit("BridgeByCredential"); err != nil {
		return yowstore.Bridge{}, err
	}
	return b.Registry.BridgeByCredential(ctx, h, now)
}

func (b bridgeFaults) BridgeOfUser(ctx context.Context, user, household int64, now time.Time) (yowstore.Bridge, error) {
	if err := b.f.hit("BridgeOfUser"); err != nil {
		return yowstore.Bridge{}, err
	}
	return b.Registry.BridgeOfUser(ctx, user, household, now)
}

func (b bridgeFaults) CreateInvitation(ctx context.Context, inv yowstore.Invitation) error {
	if err := b.f.hit("CreateInvitation"); err != nil {
		return err
	}
	return b.Registry.CreateInvitation(ctx, inv)
}

func (b bridgeFaults) RevokeBridge(ctx context.Context, id string) error {
	if err := b.f.hit("RevokeBridge"); err != nil {
		return err
	}
	return b.Registry.RevokeBridge(ctx, id)
}

func (b bridgeFaults) UpsertScale(ctx context.Context, s yowstore.Scale) error {
	if err := b.f.hit("UpsertScale"); err != nil {
		return err
	}
	return b.Registry.UpsertScale(ctx, s)
}

func (b bridgeFaults) AddAuditEvent(ctx context.Context, e *models.AuditEvent) error {
	if err := b.f.hit("AddAuditEvent"); err != nil {
		return err
	}
	return b.Store.AddAuditEvent(ctx, e)
}

func (b bridgeFaults) GetUser(ctx context.Context, id int64) (models.User, error) {
	if err := b.f.hit("GetUser"); err != nil {
		return models.User{}, err
	}
	return b.Store.GetUser(ctx, id)
}

func (b bridgeFaults) AddAuditEventCapped(ctx context.Context, e *models.AuditEvent, cp store.AuditCap) (bool, error) {
	if err := b.f.hit("AddAuditEventCapped"); err != nil {
		return false, err
	}
	return b.Store.AddAuditEventCapped(ctx, e, cp)
}

func (b bridgeFaults) DeleteAuditEvent(ctx context.Context, id int64) error {
	if err := b.f.hit("DeleteAuditEvent"); err != nil {
		return err
	}
	return b.Store.DeleteAuditEvent(ctx, id)
}

// Ten invitations a day for each user; one that could not be made does not count.
func TestInvitationsOfAUserAreCountedAndTheRightToABridgeIsChecked(t *testing.T) {
	r := newBridgeRig(t)
	ctx := context.Background()
	f := &adminFaults{calls: map[string]int{}, from: map[string]int{}}
	faulty := bridgeFaults{r.reg, r.st, f}
	b, err := NewBackend(faulty, testBody(r.st), WithYOW(faulty, r.reg), WithWSM02(r.mats, r.mats))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	b.SetServiceSecrets(bridgeSecret)
	setBaseURL(t, b, "https://dexa.example")
	h := b.InternalHandler()
	invite := func() int {
		req := httptest.NewRequest("POST", ownerBridgePrefix+"/invitations", strings.NewReader(`{}`))
		req.Header.Set(apiclient.HeaderService, bridgeSecret)
		req.Header.Set(apiclient.HeaderCookie, sessionCookie+"="+bridgeSession)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}
	f.set("AddAuditEventCapped", 1)
	if code := invite(); code != 500 {
		t.Error("without the count:", code)
	}
	for _, also := range []string{"", "DeleteAuditEvent"} {
		f.set("CreateInvitation", 1)
		if also != "" {
			f.from[also] = 1
		}
		if code := invite(); code != 500 {
			t.Error("without the table:", code)
		}
	}
	f.set("", 0)
	made := 0
	for invite() == 200 {
		made++
	}
	// One of the failures could not be taken back.
	if made != maxBridgeInvitations-1 || invite() != http.StatusTooManyRequests {
		t.Errorf("%d invitations", made)
	}

	for name, tc := range map[string]struct {
		user int64
		ok   bool
	}{"an administrator": {r.admin.ID, true}, "nobody": {r.admin.ID + 999, false}} {
		if ok, err := b.yowBridgeAllowed(ctx, tc.user, 0); err != nil || ok != tc.ok {
			t.Error(name, ok, err)
		}
	}
	other, err := r.st.CreateUser(ctx, "plain")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := b.yowBridgeAllowed(ctx, other.ID, 0); err != nil || ok {
		t.Error("a plain user", ok, err)
	}
	f.set("GetUser", 1)
	if ok, err := b.yowBridgeAllowed(ctx, r.admin.ID, 0); err == nil || ok {
		t.Error("without the table", ok, err)
	}
}

// Two administrators pair a bridge each, and neither's commands or panel reach the other's.
func TestTwoAdministratorsUseTheirOwnBridges(t *testing.T) {
	shortBridgeTimings(t, nil)
	r := newBridgeRig(t)
	ctx := context.Background()
	other := r.node()
	second := r.person("second", true)
	if err := r.st.SetUserRole(ctx, second.u.ID, models.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	sim, _ := r.bridge()
	r.pair(r.bridgeNode, sim)
	p := r.panel(r.bridgeNode)
	r.serve(sim)
	p.connected()

	sim2, _ := r.bridge()
	second.pair(other, sim2, 0)
	s2 := r.serve(sim2)
	r.wait("a pong", func() bool { return sim2.Pongs() > 0 })
	// The first administrator's pairing is untouched, and what they see is their own.
	if m := p.run("bridge.describe", nil); m["kind"] != "result" {
		t.Fatalf("%v", m)
	}
	if code, out := r.post(r.bridgeNode, "status", ""); code != 200 || out["helperId"] != sim.HelperID {
		t.Fatalf("status: %d %v", code, out)
	}
	if strings.Contains(p.all(), sim2.HelperID) {
		t.Error("the panel was told of the other bridge")
	}
	// An administrator may end any pairing; a user who is no administrator loses theirs.
	if err := r.st.SetUserRole(ctx, second.u.ID, models.RoleUser); err != nil {
		t.Fatal(err)
	}
	if got := r.ended(s2); got != bridgeproto.CloseRevoked {
		t.Fatalf("closed with %d", got)
	}
	if code, out := r.revoke(r.bridgeNode, sim.HelperID); code != 200 {
		t.Fatalf("revoke: %d %v", code, out)
	}
}

func TestTheBridgeMountAnswersCleanlyWhenTheTablesFail(t *testing.T) {
	shortBridgeTimings(t, nil)
	r := newBridgeRig(t)
	f := &adminFaults{calls: map[string]int{}, from: map[string]int{}}
	faulty := bridgeFaults{r.reg, r.st, f}
	b, err := NewBackend(faulty, testBody(r.st), WithYOW(faulty, r.reg), WithWSM02(r.mats, r.mats))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	b.SetServiceSecrets(bridgeSecret)
	setBaseURL(t, b, "https://dexa.example")
	h := b.InternalHandler()
	public := b.APIHandler()
	call := func(h http.Handler, method, path, body string, header map[string]string) (int, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		for k, v := range header {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	admin := func(method, path, body string) (int, string) {
		return call(h, method, apiclient.Prefix+path, body, map[string]string{apiclient.HeaderService: bridgeSecret, apiclient.HeaderCookie: sessionCookie + "=" + bridgeSession})
	}
	exchange := func(body string) (int, string) { return call(public, "POST", sharedbridge.PathExchange, body, nil) }
	with := func(token string) string { return `{"token":"` + token + `","attemptId":"a"}` }
	for _, body := range []string{"nonsense", "{}"} {
		if code, _ := exchange(body); code != 401 {
			t.Error("a broken exchange:", body, code)
		}
	}
	f.set("BridgeByCredential", 1)
	if code, _ := exchange(with(bridgeproto.NewToken())); code != 503 {
		t.Error("exchange:", code)
	}
	if code, _ := call(public, "GET", sharedbridge.PathSocket, "", upgrade(bridgeproto.NewToken())); code != 503 {
		t.Error("socket:", code)
	}
	for _, tc := range []struct{ fail, method, path, body string }{
		{"CreateInvitation", "POST", "/bridge/invitations", `{"current":"` + testPassword + `"}`},
		{"BridgeOfUser", "GET", "/bridge/status", ""},
		{"BridgeOfUser", "POST", "/bridge/commands", `{"id":"a","operationId":"b","name":"device.probe","parameters":{},"replyTo":"u` + strconv.FormatInt(r.admin.ID, 10) + `-h0-x"}`},
		{"BridgeOfUser", "POST", "/bridge/revoke", ""},
		{"RevokeBridge", "POST", "/admin/yow/bridges/x/revoke", ""},
	} {
		f.set(tc.fail, 1)
		if code, body := admin(tc.method, tc.path, tc.body); code != 500 {
			t.Errorf("%s %s: %d %s", tc.fail, tc.path, code, body)
		}
	}
	if code, _ := admin("POST", "/bridge/invitations", "nonsense"); code != 400 {
		t.Error("a broken invitation:", code)
	}
	if code, _ := admin("POST", "/bridge/commands", `{"x":"`+strings.Repeat("x", 80<<10)+`"}`); code != 400 {
		t.Error("too big:", code)
	}
	// The pairing stands when it cannot be audited.
	token := bridgeproto.NewToken()
	if err := r.reg.CreateInvitation(context.Background(), yowstore.Invitation{TokenHash: bridgeproto.Hash(token), UserID: r.admin.ID, ExpiresAt: time.Now().Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	f.set("AddAuditEvent", 1)
	if code, body := exchange(with(token)); code != 200 {
		t.Error("exchange without an audit log:", code, body)
	}

	// What the bridge enrols: labels and zones that are not valid are left out, a failure is told.
	ctx := context.Background()
	rec, err := scalebackend.ParseRecord(yowRecord(t, "WBS13", "02:00:00:00:00:09", nil), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	f.set("AddAuditEvent", 1)
	if err := b.yowBridgeEnrol(ctx, bridgebackend.Actor{UserID: r.admin.ID}, bridgebackend.Enrolment{Record: rec, Label: "a\x00b", TimeZone: "Nowhere/City"}); err != nil {
		t.Fatal(err)
	}
	sc, err := r.reg.ScaleByMAC(ctx, "020000000009")
	if err != nil {
		t.Fatal(err)
	}
	dev, err := r.st.GetSharedDevice(ctx, sc.DeviceID)
	if err != nil || dev.Label != rec.Model.Label || dev.TimeZone != "" {
		t.Fatalf("%+v %v", dev, err)
	}
	f.set("UpsertScale", 1)
	if err := b.yowBridgeEnrol(ctx, bridgebackend.Actor{}, bridgebackend.Enrolment{Record: rec}); err == nil {
		t.Fatal("no error")
	}
}

func TestTheTimeOfAScaleComesFromTheServer(t *testing.T) {
	now := time.Unix(1700000000, 0)
	for name, tc := range map[string]struct {
		params, userZone string
		goff             float64
	}{"the zone named": {`{"timeZone":"Europe/Amsterdam"}`, "Asia/Tokyo", 3600}, "the administrator's": {`{}`, "Asia/Tokyo", 32400}, "UTC": {`{}`, "", 0}} {
		cmd, err := yowBrowserCommand([]byte(`{"id":"a","operationId":"b","name":"device.set_time","parameters":`+tc.params+`}`), models.User{Timezone: tc.userZone}, now)
		if err != nil {
			t.Fatal(name, err)
		}
		var p map[string]float64
		if err := json.Unmarshal(cmd.Parameters, &p); err != nil || p["goff"] != tc.goff || p["utcSeconds"] != 1700000000 {
			t.Error(name, p, err)
		}
	}
}

func TestTurningYowOffStopsTheBridge(t *testing.T) {
	shortBridgeTimings(t, func(tm *bridgebackend.Timings) { tm.Recheck = 20 * time.Millisecond })
	r := newBridgeRig(t)
	sim, _ := r.bridge()
	r.pair(r.bridgeNode, sim)
	p := r.panel(r.bridgeNode)
	s := r.serve(sim)
	p.connected()
	if err := r.st.PutSetting(context.Background(), settingYowEnabled, valueDisabled); err != nil {
		t.Fatal(err)
	}
	if err := r.b.ReloadSettings(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := r.ended(s); got != bridgeproto.CloseRevoked {
		t.Fatalf("the bridge was closed with %d", got)
	}
	for range p.msgs {
	}
	if p.closedAs != websocket.StatusPolicyViolation {
		t.Errorf("the panel was closed with %d", p.closedAs)
	}
	if _, code, out := p.command("bridge.describe", nil, nil); code != 400 || !strings.Contains(out["error"].(string), "Turn YOW scales on") {
		t.Errorf("a command: %d %v", code, out)
	}
	if ws, resp, err := r.dialPanel(r.bridgeNode, panelHeader(r.bridgeNode)); err == nil {
		ws.CloseNow()
		t.Error("a panel opened")
	} else if resp == nil || resp.StatusCode != 400 {
		t.Error(resp, err)
	}
}
