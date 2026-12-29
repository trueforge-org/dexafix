package bridgebackend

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

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
)

// hall is one instance on a shared database, with the routes a bridge and a panel use.
type hall struct {
	b   *Broker
	srv *httptest.Server
}

type enrolled struct {
	user, household int64
	mac, secret     string
}

type halls struct {
	t     *testing.T
	st    *sqlstore.Store
	reg   *yowstore.SQL
	at    []hall
	blind int // the instance that does not ask about rights; -1: none
	mu    sync.Mutex
	got   []enrolled
	gone  map[int64]bool // users who lost their rights
	left  map[int64]bool // households whose owner no longer is one
	broke bool           // the rights cannot be read
}

func (h *halls) allow(_ context.Context, user, household int64) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.broke {
		return false, errFault
	}
	return !h.gone[user] && !h.left[household], nil
}

func (h *halls) set(user int64, gone, broke bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.gone[user], h.broke = gone, broke
}

func newHalls(t *testing.T, instances int, tm Timings) *halls {
	t.Helper()
	st, err := sqlstore.Open(context.Background(), sqlstore.DriverSQLite, "file:halls"+strconv.Itoa(int(databases.Add(1)))+"?mode=memory&cache=shared", append(yowstore.Options(), matstore.Options()...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	h := &halls{t: t, blind: -1, st: st, reg: yowstore.NewSQL(st.DB(), st.Sealer()), gone: map[int64]bool{}, left: map[int64]bool{}}
	// The server sends the bridge the image of the WBS13 the guests set up.
	image := bridgesim.Image("WBS13", 103)
	firmware := &shelf{pin: pinOf(image, 103), image: image}
	for i := range instances {
		b := New(Config{Store: h.reg, Relay: st, Timings: tm, Firmware: firmware, Allowed: func(ctx context.Context, user, household int64) (bool, error) {
			h.mu.Lock()
			blind := h.blind == i
			h.mu.Unlock()
			if blind {
				return true, nil
			}
			return h.allow(ctx, user, household)
		}, Audit: func(context.Context, Actor, string) {},
			Enrol: func(_ context.Context, a Actor, e Enrolment) error {
				h.mu.Lock()
				defer h.mu.Unlock()
				h.got = append(h.got, enrolled{a.UserID, e.HouseholdID, e.Record.MAC, e.Record.Secret})
				return nil
			}})
		t.Cleanup(b.Close)
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/v1/bridge/exchange", func(w http.ResponseWriter, r *http.Request) {
			var in bridgeproto.ExchangeRequest
			_ = json.NewDecoder(r.Body).Decode(&in)
			out, err := b.Exchange(r.Context(), in)
			if err != nil {
				w.WriteHeader(http.StatusConflict)
				return
			}
			_ = json.NewEncoder(w).Encode(out)
		})
		mux.HandleFunc("GET /api/v1/bridge/socket", func(w http.ResponseWriter, r *http.Request) {
			credential, _ := bridgeproto.BearerCredential(r.Header.Get("Authorization"))
			br, err := b.Authorize(r.Context(), credential)
			if err != nil {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			b.ServeBridge(w, r, br, credential, r.Header.Get(bridgeproto.HeaderRun), func() {})
		})
		mux.HandleFunc("GET /ui", func(w http.ResponseWriter, r *http.Request) {
			user, _ := strconv.ParseInt(r.URL.Query().Get("user"), 10, 64)
			household, _ := strconv.ParseInt(r.URL.Query().Get("household"), 10, 64)
			b.ServeUI(w, r, user, household, func(context.Context) bool { return true })
		})
		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)
		h.at = append(h.at, hall{b, srv})
	}
	return h
}

// guest is one user with a bridge, a scale and a panel.
type guest struct {
	h               *halls
	user, household int64
	mac, secret     string
	sim             *bridgesim.Bridge
	served          chan error
	panel           *peer
	client          string
	at              hall // where the panel is
	mu              sync.Mutex
	all             strings.Builder
	n               int
	device          string
	generation      any
}

func (h *halls) guest(at int, user int64, mac, secret string) *guest {
	h.t.Helper()
	return h.guestIn(at, user, 10*user, mac, secret)
}

// guestIn is a guest for one household of a user.
func (h *halls) guestIn(at int, user, household int64, mac, secret string) *guest {
	t := h.t
	t.Helper()
	g := &guest{h: h, user: user, household: household, mac: mac, secret: secret, at: h.at[at]}
	ws, _, err := websocket.Dial(context.Background(), g.at.srv.URL+"/ui?user="+strconv.FormatInt(user, 10)+"&household="+strconv.FormatInt(household, 10), nil)
	if err != nil {
		t.Fatal(err)
	}
	ws.SetReadLimit(1 << 20)
	p := &peer{t: t, ws: ws, msgs: make(chan map[string]any, 1000), code: make(chan websocket.StatusCode, 1)}
	go func() {
		for {
			_, data, err := ws.Read(context.Background())
			if err != nil {
				p.code <- websocket.CloseStatus(err)
				close(p.msgs)
				return
			}
			g.mu.Lock()
			g.all.Write(data)
			g.mu.Unlock()
			var m map[string]any
			_ = json.Unmarshal(data, &m)
			p.msgs <- m
		}
	}()
	t.Cleanup(func() { ws.CloseNow() })
	g.panel, g.client = p, p.next("ready")["clientId"].(string)
	return g
}

func (g *guest) seen() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.all.String()
}

// pair pairs a simulated bridge of the guest at one instance and serves its socket.
func (g *guest) pair(at int) {
	g.h.t.Helper()
	g.exchange(at)
	g.serve()
}

func (g *guest) exchange(at int) {
	t := g.h.t
	t.Helper()
	scale, err := scalesim.New(scalesim.WBS13, g.mac, g.secret)
	if err != nil {
		t.Fatal(err)
	}
	g.sim = bridgesim.New(scale)
	// A ping costs the broker a few queries. Pings that come faster than a loaded machine answers them
	// queue up in front of the replies to the commands, without end.
	g.sim.PingInterval = 250 * time.Millisecond
	inv, err := g.h.at[at].b.Invite(context.Background(), g.user, g.household, g.h.at[at].srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(struct {
		bridgeproto.Invitation
		Type string `json:"type"`
	}{inv, "dexafix"})
	if err := g.sim.Pair(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
}

func (g *guest) serve() {
	t := g.h.t
	t.Helper()
	s, err := g.sim.Dial(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	g.served = make(chan error, 1)
	go func() { g.served <- s.Serve(ctx) }()
	t.Cleanup(func() { cancel(); s.Close() })
}

// run sends a command of the guest's panel and waits for its result.
func (g *guest) run(name string, params map[string]any) map[string]any {
	t := g.h.t
	t.Helper()
	g.n++
	id := g.client[len(g.client)-8:] + "-" + strconv.Itoa(g.n)
	if params == nil {
		params = map[string]any{}
	}
	c := map[string]any{"id": id, "operationId": "o-" + id, "name": name, "parameters": params, "replyTo": g.client}
	if g.device != "" {
		c["deviceId"] = g.device
	}
	if g.generation != nil {
		c["connectionGeneration"] = g.generation
	}
	raw, _ := json.Marshal(c)
	cmd, err := bridgeproto.ParseBrowserCommand(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.at.b.Command(context.Background(), Actor{UserID: g.user, Household: g.household}, cmd); err != nil {
		t.Fatal(name, err)
	}
	deadline := time.After(10 * time.Second)
	for {
		select {
		case m, open := <-g.panel.msgs:
			if !open {
				t.Fatal("the panel closed")
			}
			if m["id"] == id && (m["kind"] == "result" || m["kind"] == "error") {
				if m["kind"] == "error" {
					t.Fatal(name, m)
				}
				res, _ := m["result"].(map[string]any)
				return res
			}
		case <-deadline:
			t.Fatal("no reply to " + name)
		}
	}
}

func (g *guest) setUp() {
	found := g.run("device.scan.start", map[string]any{"model": "WBS06"})["candidates"].([]any)
	g.device = found[0].(map[string]any)["deviceId"].(string)
	g.generation = g.run("device.connect", nil)["connectionGeneration"]
	g.run("device.probe", nil)
	image := g.run("firmware.generate", map[string]any{"model": "WBS13"})
	g.run("firmware.install", map[string]any{"artifactId": image["artifactId"], "sha256": image["sha256"], "confirmation": "FLASH"})
	g.generation = g.run("bridge.describe", nil)["connectionGeneration"]
	g.run("device.probe", nil)
	g.run("device.set_server", map[string]any{"host": "yow.example", "transport": "https"})
	g.run("device.connect_wifi", map[string]any{"ssid": "home", "password": "wifi-battery-staple"})
	g.run("device.enroll", map[string]any{"approved": true, "label": "Bathroom"})
}

func (g *guest) connected() {
	g.h.t.Helper()
	for {
		m := g.panel.next("connection")
		if m["connected"] == true && m["snapshot"] != nil {
			if m["helperId"] != g.sim.HelperID {
				g.h.t.Fatal("told of another bridge:", m)
			}
			return
		}
	}
}

// short are fast clocks for the poll. The bridge's instance forgets the panels of another after three
// Syncs without word, so Sync stays long enough for a loaded machine.
var short = Timings{Fast: 2 * time.Millisecond, Medium: 5 * time.Millisecond, Idle: 10 * time.Millisecond, Sync: time.Second, Recheck: 20 * time.Millisecond}

func TestTwoUsersWithTheirOwnBridgesNeverSeeEachOthers(t *testing.T) {
	for _, instances := range []int{1, 2} {
		t.Run(strconv.Itoa(instances)+" instances", func(t *testing.T) {
			h := newHalls(t, instances, short)
			// The panels are on the first instance, opened before anybody paired; the second user's bridge is on the last.
			ann := h.guest(0, 1, "02:00:00:00:00:01", "1111111111111111")
			bob := h.guest(0, 2, "02:00:00:00:00:02", "2222222222222222")
			ann.pair(0)
			bob.pair(instances - 1)
			ann.connected()
			bob.connected()
			// At the same time, each on their own scale.
			var wg sync.WaitGroup
			for _, g := range []*guest{ann, bob} {
				wg.Go(g.setUp)
			}
			wg.Wait()
			if t.Failed() {
				t.FailNow()
			}
			h.mu.Lock()
			got := h.got
			h.mu.Unlock()
			if len(got) != 2 {
				t.Fatal(got)
			}
			for _, e := range got {
				g := map[int64]*guest{1: ann, 2: bob}[e.user]
				if e.household != g.household || e.mac != strings.ReplaceAll(g.mac, ":", "") || e.secret != g.secret {
					t.Errorf("user %d enrolled %+v", e.user, e)
				}
			}
			for g, other := range map[*guest]*guest{ann: bob, bob: ann} {
				seen := g.seen()
				for _, what := range []string{other.mac, strings.ReplaceAll(other.mac, ":", ""), other.secret, other.sim.HelperID, other.client} {
					if strings.Contains(seen, what) {
						t.Errorf("user %d saw %q of user %d", g.user, what, other.user)
					}
				}
				// The secret of the probed scale is shown to its owner's panel; the other's is not.
				st, err := g.at.b.Status(context.Background(), g.user, g.household)
				if err != nil || !st.Connected || st.HelperID != g.sim.HelperID || st.UserID != g.user || st.HouseholdID != g.household {
					t.Errorf("status of user %d: %+v %v", g.user, st, err)
				}
			}
			// Somebody without a bridge reaches neither, nor does a panel id of another user.
			cmd := command(t, "u3-h0-x", "c", "device.probe", `{}`)
			if err := h.at[0].b.Command(context.Background(), Actor{UserID: 3}, cmd); !errors.Is(err, ErrDisconnected) {
				t.Error(err)
			}
			if err := h.at[0].b.Command(context.Background(), Actor{UserID: 1, Household: 10}, command(t, bob.client, "c", "device.probe", `{}`)); !errors.Is(err, ErrNoPanel) {
				t.Error(err)
			}
			// Revoking one leaves the other.
			if err := h.at[0].b.Revoke(context.Background(), bob.sim.HelperID); err != nil {
				t.Fatal(err)
			}
			for bob.panel.next("connection")["connected"] != false {
			}
			select {
			case err := <-bob.served:
				if websocket.CloseStatus(err) != bridgeproto.CloseRevoked {
					t.Error(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("still connected")
			}
			ann.run("bridge.describe", nil)
		})
	}
}

// One person with two households has a bridge for each, live at once, and they are as far apart as
// two people's: commands, events, snapshots and enrolments stay with their household.
func TestOneUsersBridgesForTwoHouseholdsNeverSeeEachOthers(t *testing.T) {
	for _, instances := range []int{1, 2} {
		t.Run(strconv.Itoa(instances)+" instances", func(t *testing.T) {
			h := newHalls(t, instances, short)
			home := h.guestIn(0, 1, 10, "02:00:00:00:00:01", "1111111111111111")
			cabin := h.guestIn(0, 1, 11, "02:00:00:00:00:02", "2222222222222222")
			home.pair(0)
			cabin.pair(instances - 1)
			home.connected()
			cabin.connected()
			// Pairing the second ended nothing of the first, and neither does pairing it again.
			var wg sync.WaitGroup
			for _, g := range []*guest{home, cabin} {
				wg.Go(g.setUp)
			}
			wg.Wait()
			if t.Failed() {
				t.FailNow()
			}
			h.mu.Lock()
			got := h.got
			h.mu.Unlock()
			if len(got) != 2 {
				t.Fatal(got)
			}
			for _, e := range got {
				g := map[int64]*guest{10: home, 11: cabin}[e.household]
				if g == nil || e.user != 1 || e.mac != strings.ReplaceAll(g.mac, ":", "") || e.secret != g.secret {
					t.Errorf("enrolled %+v", e)
				}
			}
			for g, other := range map[*guest]*guest{home: cabin, cabin: home} {
				seen := g.seen()
				for _, what := range []string{other.mac, strings.ReplaceAll(other.mac, ":", ""), other.secret, other.sim.HelperID, other.client} {
					if strings.Contains(seen, what) {
						t.Errorf("household %d saw %q of household %d", g.household, what, other.household)
					}
				}
				st, err := g.at.b.Status(context.Background(), 1, g.household)
				if err != nil || !st.Connected || st.HelperID != g.sim.HelperID || st.HouseholdID != g.household {
					t.Errorf("status of household %d: %+v %v", g.household, st, err)
				}
			}
			// A panel of one household does not command the other's bridge, nor is there one for a third.
			for household, want := range map[int64]error{10: ErrNoPanel, 12: ErrNoPanel, 0: ErrNoPanel} {
				err := h.at[0].b.Command(context.Background(), Actor{UserID: 1, Household: household}, command(t, cabin.client, "x", "device.probe", `{}`))
				if !errors.Is(err, want) {
					t.Error(household, err)
				}
			}
			none := command(t, clientPrefix(holder{1, 12})+"x", "y", "device.probe", `{}`)
			if err := h.at[0].b.Command(context.Background(), Actor{UserID: 1, Household: 12}, none); !errors.Is(err, ErrDisconnected) {
				t.Error(err)
			}
			// Losing one household ends its bridge only.
			h.mu.Lock()
			h.left[11] = true
			h.mu.Unlock()
			select {
			case err := <-cabin.served:
				if websocket.CloseStatus(err) != bridgeproto.CloseRevoked {
					t.Error(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("still connected")
			}
			home.run("bridge.describe", nil)
			if st, err := h.at[0].b.Status(context.Background(), 1, 11); err != nil || st.HelperID != "" {
				t.Errorf("%+v %v", st, err)
			}
		})
	}
}

// A user who loses the right to a bridge loses it at the next ping, or the next look of a panel.
func TestAUserWhoLosesTheRightLosesTheBridge(t *testing.T) {
	ended := func(t *testing.T, g *guest, code websocket.StatusCode) {
		t.Helper()
		select {
		case err := <-g.served:
			if websocket.CloseStatus(err) != code {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("still connected")
		}
	}
	paired := func(t *testing.T, h *halls, user int64) bool {
		t.Helper()
		st, err := h.at[0].b.Status(context.Background(), user, 10*user)
		if err != nil {
			t.Fatal(err)
		}
		return st.HelperID != ""
	}
	quiet := short
	quiet.Recheck = time.Hour
	t.Run("at a ping", func(t *testing.T) {
		h := newHalls(t, 1, quiet)
		ann, bob := h.guest(0, 1, "02:00:00:00:00:01", "1111111111111111"), h.guest(0, 2, "02:00:00:00:00:02", "2222222222222222")
		ann.pair(0)
		bob.pair(0)
		ann.connected()
		bob.connected()
		h.set(1, true, false)
		ended(t, ann, bridgeproto.CloseRevoked)
		if paired(t, h, 1) || !paired(t, h, 2) {
			t.Fatal("the wrong pairing was revoked")
		}
		// And it cannot be taken up again, nor can a new one be connected.
		if _, err := ann.sim.Dial(context.Background()); err == nil {
			t.Fatal("connected")
		}
		bob.run("bridge.describe", nil)
	})
	t.Run("when the rights cannot be read", func(t *testing.T) {
		h := newHalls(t, 1, quiet)
		ann := h.guest(0, 1, "02:00:00:00:00:01", "1111111111111111")
		ann.pair(0)
		ann.connected()
		h.set(1, false, true)
		ended(t, ann, bridgeproto.CloseReplaced)
		if !paired(t, h, 1) {
			t.Fatal("revoked without knowing")
		}
		var status *bridgesim.StatusError
		if _, err := ann.sim.Dial(context.Background()); !errors.As(err, &status) || status.Code != http.StatusServiceUnavailable {
			t.Fatal(err)
		}
		h.at[0].b.checkRights(context.Background(), holder{1, 10}) // only logged
		if !paired(t, h, 1) {
			t.Fatal("revoked without knowing")
		}
	})
	t.Run("at the connect", func(t *testing.T) {
		h := newHalls(t, 1, quiet)
		ann := h.guest(0, 1, "02:00:00:00:00:01", "1111111111111111")
		ann.exchange(0)
		h.set(1, true, false)
		var status *bridgesim.StatusError
		if _, err := ann.sim.Dial(context.Background()); !errors.As(err, &status) || status.Code != http.StatusUnauthorized {
			t.Fatal(err)
		}
		if paired(t, h, 1) {
			t.Fatal("still paired")
		}
	})
	t.Run("at the recheck of a panel elsewhere", func(t *testing.T) {
		h := newHalls(t, 2, short)
		ann := h.guest(0, 1, "02:00:00:00:00:01", "1111111111111111")
		ann.pair(1)
		ann.connected()
		h.mu.Lock()
		h.blind = 1 // the holder of the socket does not notice
		h.mu.Unlock()
		h.set(1, true, false)
		ended(t, ann, bridgeproto.CloseRevoked)
		for ann.panel.next("connection")["connected"] != false {
		}
	})
}

// The bridge names the panel of its replies: it cannot name another user's, here or elsewhere.
func TestABridgeCannotWriteIntoAnotherUsersPanel(t *testing.T) {
	r := newRig(t, slow)
	mux := http.NewServeMux()
	mux.HandleFunc("/ui", func(w http.ResponseWriter, q *http.Request) {
		r.b.ServeUI(w, q, 8, 0, func(context.Context) bool { return true })
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	br := r.bridge("a")
	ws, _, err := websocket.Dial(context.Background(), srv.URL+"/ui", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	_, data, err := ws.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ready map[string]any
	_ = json.Unmarshal(data, &ready)
	if ready["connected"] == true {
		t.Fatal("told of another user's bridge:", ready)
	}
	other := ready["clientId"].(string)
	r.b.heard(r.line())
	before := len(r.records(dirUp))
	for _, to := range []string{other, "u8-h0-elsewhere"} {
		e := event("result", "r1", "device.probe", "result", map[string]any{})
		e["replyTo"] = to
		br.send(e)
	}
	br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "hello", "snapshot": map[string]any{"state": "mine"}})
	br.sync()
	r.b.mu.Lock()
	queued := len(r.b.uis[other].out)
	r.b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, data, err := ws.Read(ctx); err == nil || queued != 0 {
		t.Fatalf("got %s", data)
	}
	for _, rec := range r.records(dirUp)[before:] {
		if rec.To != "" {
			t.Fatal("relayed to another user's panel:", rec)
		}
	}
	// A relayed command of somebody else is not sent to this bridge.
	h := r.b.localHelper(admin.holder())
	if err := r.b.dispatch(h, Actor{UserID: 8}, command(t, other, "c", "device.probe", `{}`)); !errors.Is(err, ErrDisconnected) {
		t.Fatal(err)
	}
}

// Ids are shared by all channels: what one bridge says removes nothing of another's.
func TestOneBusyChannelTrimsNothingOfAnother(t *testing.T) {
	r := newRig(t, slow)
	ctx := context.Background()
	if err := r.b.publish(ctx, "quiet", dirUp, relayRecord{}); err != nil {
		t.Fatal(err)
	}
	for range 1000 {
		if err := r.b.publish(ctx, "h1", dirUp, relayRecord{}); err != nil {
			t.Fatal(err)
		}
	}
	for channel, want := range map[string]int{"quiet": 1, "h1": relayCap} {
		got, err := r.st.ReadRelayMessages(ctx, relayChannel(channel), dirUp, 0, 2000)
		if err != nil || len(got) != want {
			t.Error(channel, len(got), err)
		}
	}
}

func TestAUserHasTwoBridgeSocketsAtMost(t *testing.T) {
	r := newRig(t, slow)
	r.b.mu.Lock()
	r.b.sockets[admin.holder()] = MaxBridgeSocketsPerPairing
	r.b.mu.Unlock()
	if p, got := r.dial("/bridge?run=a"); p != nil || got != http.StatusServiceUnavailable {
		t.Fatal(got)
	}
}

// Every step that asks about the user's pairing or rights says when it cannot.
func TestTheRightsAndThePairingFailSafely(t *testing.T) {
	r := newRig(t, slow)
	ctx := context.Background()
	var lost atomic.Bool
	r.b.cfg.Allowed = func(context.Context, int64, int64) (bool, error) { return !lost.Load(), nil }
	gone := func() {
		t.Helper()
		wait(t, func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return r.b.helpers == 0 })
	}

	r.f.fail("BridgeOfUser", 1)
	if p, code := r.dial("/ui"); p != nil || code != http.StatusServiceUnavailable {
		t.Fatal(code)
	}
	r.f.heal()

	// A panel whose lookup fails keeps what it knows.
	ui, client := r.panel()
	r.f.fail("BridgeOfUser", 1)
	r.b.readUp(admin.holder())
	r.f.heal()

	// An enrolment of a user who lost the right in between adds nothing.
	br := r.bridge("a")
	if err := r.b.Command(ctx, admin, command(t, client, "e1", "device.enroll", `{"approved":true}`)); err != nil {
		t.Fatal(err)
	}
	lost.Store(true)
	br.send(event("result", "e1", "device.enroll", "result", map[string]any{"device": json.RawMessage(record)}))
	if m := ui.next("error"); m["error"].(map[string]any)["code"] != "enrol_failed" || len(r.got) != 0 {
		t.Fatal(m, r.got)
	}

	// A revocation that cannot be stored still closes the socket.
	r.f.fail("RevokeBridge", 1)
	br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "ping"})
	if got := br.closed(); got != bridgeproto.CloseRevoked {
		t.Fatal(got)
	}
	gone()
	// At the connect it is refused all the same.
	r.f.fail("RevokeBridge", 1)
	if p, code := r.dial("/bridge?run=a"); p != nil || code != http.StatusUnauthorized {
		t.Fatal(code)
	}
}

// A socket of an earlier pairing that was not live, and has not noticed, is closed by the new one.
func TestANewPairingClosesASocketOfTheEarlierOne(t *testing.T) {
	r := newRig(t, slow)
	ctx := context.Background()
	old := r.bridge("a")
	if err := r.reg.RevokeBridge(ctx, "h1"); err != nil {
		t.Fatal(err)
	}
	r.cred = bridgeproto.NewToken()
	r.br = yowstore.Bridge{HelperID: "h2", CredentialHash: bridgeproto.Hash(r.cred), UserID: admin.UserID, ExpiresAt: time.Now().Add(time.Hour)}
	if err := r.reg.CreateBridge(ctx, r.br); err != nil {
		t.Fatal(err)
	}
	r.bridge("b")
	if got := old.closed(); got != bridgeproto.CloseRevoked {
		t.Fatal(got)
	}
	// The id of a line never changes; its socket is read under the lock.
	if l := r.line(); l.id != "h2" || r.b.localHelper(admin.holder()) == nil {
		t.Fatal(l.id)
	}
}

// A revocation written by another instance closes the socket here.
func TestARevocationFromAnotherInstanceIsRead(t *testing.T) {
	r := newRig(t, slow)
	br := r.bridge("a")
	h := r.b.localHelper(admin.holder())
	if _, err := r.st.AppendRelayMessage(context.Background(), relayChannel("h1"), dirDown,
		string(marshal(relayRecord{Origin: "other", Type: relayRevoke, Helper: "h1"}))); err != nil {
		t.Fatal(err)
	}
	r.b.readDown(h)
	if got := br.closed(); got != bridgeproto.CloseRevoked {
		t.Fatal(got)
	}
}
