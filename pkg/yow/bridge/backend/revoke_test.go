package bridgebackend

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"

	"github.com/trueforge-org/dexafix/pkg/models"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

// held keeps the first caller of LastRelayMessageID waiting: a bridge that is between the check of
// who may have it and its registration.
type held struct {
	Relay
	first            atomic.Bool
	reached, release chan struct{}
}

func (h *held) LastRelayMessageID(ctx context.Context, c, d string) (int64, error) {
	if h.first.CompareAndSwap(false, true) {
		close(h.reached)
		<-h.release
	}
	return h.Relay.LastRelayMessageID(ctx, c, d)
}

// deaf reads nothing from the relay: an instance that has not yet seen what others wrote.
type deaf struct{ Relay }

func (deaf) ReadRelayMessages(context.Context, string, string, int64, int) ([]models.RelayMessage, error) {
	return nil, nil
}

// instance is another api process on the rig's database, with the bridge's socket route.
func (r *rig) instance(tm Timings) (*Broker, *rig) {
	r.t.Helper()
	b := New(r.config(tm))
	r.t.Cleanup(b.Close)
	other := &rig{t: r.t, st: r.st, f: r.f, reg: r.reg, b: b, br: r.br, cred: r.cred}
	other.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		b.ServeBridge(w, q, r.br, r.cred, q.URL.Query().Get("run"), func() {})
	}))
	r.t.Cleanup(other.srv.Close)
	return b, other
}

// A pairing revoked while its bridge connects, before this instance knows the socket, ends it too:
// the bridge of the test sends no ping that could.
func TestABridgeRevokedWhileItConnectsDoesNotStayConnected(t *testing.T) {
	for name, another := range map[string]bool{"on this instance": false, "on another instance": true} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, quick)
			gate := &held{Relay: r.f, reached: make(chan struct{}), release: make(chan struct{})}
			r.b.cfg.Relay = gate
			revoker := r.b
			if another {
				revoker = New(r.config(quick))
				t.Cleanup(revoker.Close)
			}
			p, code := r.dial("/bridge?run=a")
			if p == nil {
				t.Fatal(code)
			}
			<-gate.reached
			if err := revoker.Revoke(context.Background(), "h1"); err != nil {
				t.Fatal(err)
			}
			close(gate.release)
			if got := p.closed(); got != bridgeproto.CloseRevoked {
				t.Fatalf("closed with %d", got)
			}
		})
	}
}

// A bridge moved to another instance, and this one has not read that yet: revoking here ends the
// socket there too.
func TestRevokingWhereAReplacedSocketStillIsEndsTheNewOne(t *testing.T) {
	r := newRig(t, slow)
	r.b.cfg.Relay = deaf{r.f} // never reads that it was replaced
	old := r.bridge("a")
	_, other := r.instance(quick)
	moved := other.bridge("a")
	if err := r.b.Revoke(context.Background(), "h1"); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]*peer{"old": old, "new": moved} {
		if got := p.closed(); got != bridgeproto.CloseRevoked {
			t.Errorf("the %s socket was closed with %d", name, got)
		}
	}
}

// A socket that another instance took over stops speaking for the bridge at once, not only when its
// close handshake is over.
func TestASocketThatWasTakenOverNoLongerStandsForTheBridge(t *testing.T) {
	r := newRig(t, quick)
	ctx := context.Background()
	// Nothing reads this socket, so the close handshake does not end while the test looks.
	ws, _, err := websocket.Dial(ctx, r.srv.URL+"/bridge?run=a", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	wait(t, func() bool { return r.b.localHelper(admin.holder()) != nil })
	client := clientPrefix(admin.holder()) + "x"
	// The commands for the bridge that still wait, apart from the notices of the instances.
	waiting := func() (ids []string) {
		for _, rec := range r.records(dirDown) {
			if rec.Type == relayCommand {
				c, err := bridgeproto.ParseCommand(rec.Message)
				if err != nil {
					t.Fatal(err)
				}
				ids = append(ids, c.ID)
			}
		}
		return ids
	}
	// A command behind the notice of the takeover, in one batch or the next.
	for _, rec := range []relayRecord{
		{Origin: "other", Type: relayTakeover},
		{Origin: "third", Type: relayCommand, Actor: admin, Message: command(t, client, "d1", "device.probe", `{}`).Encode()},
	} {
		if _, err := r.st.AppendRelayMessage(ctx, relayChannel("h1"), dirDown, string(marshal(rec))); err != nil {
			t.Fatal(err)
		}
	}
	wait(t, func() bool { return r.b.localHelper(admin.holder()) == nil })
	if err := r.b.Command(ctx, admin, command(t, client, "d2", "device.probe", `{}`)); err != nil {
		t.Fatalf("a command for the bridge on the other instance: %v", err)
	}
	// Both are left for the instance that has the bridge now.
	if got := waiting(); !slices.Equal(got, []string{"d1", "d2"}) {
		t.Fatal(got)
	}
}

// Revoking one of a person's two pairings while its bridge connects leaves the other alone, and the
// other's waiting commands too.
func TestRevokingOneHouseholdsBridgeLeavesThePersonsOther(t *testing.T) {
	for name, another := range map[string]bool{"on this instance": false, "on another instance": true} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, quick)
			ctx := context.Background()
			cred, kept := bridgeproto.NewToken(), r.br
			kept.HelperID, kept.HouseholdID = "h2", 5
			kept.CredentialHash = bridgeproto.Hash(cred)
			if err := r.reg.CreateBridge(ctx, kept); err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				r.b.ServeBridge(w, q, kept, cred, q.URL.Query().Get("run"), func() {})
			}))
			t.Cleanup(srv.Close)
			// The gate is in place before anything runs that reads it, and armed for the first bridge only.
			gate := &held{Relay: r.f, reached: make(chan struct{}), release: make(chan struct{})}
			gate.first.Store(true)
			r.b.cfg.Relay = gate
			other := &rig{t: t, b: r.b, srv: srv}
			second, code := other.dial("/bridge?run=b")
			if second == nil {
				t.Fatal(code)
			}
			second.sync()
			gate.first.Store(false)
			revoker := r.b
			if another {
				revoker = New(r.config(quick))
				t.Cleanup(revoker.Close)
			}
			first, code := r.dial("/bridge?run=a")
			if first == nil {
				t.Fatal(code)
			}
			<-gate.reached
			if err := revoker.Revoke(ctx, "h1"); err != nil {
				t.Fatal(err)
			}
			close(gate.release)
			if got := first.closed(); got != bridgeproto.CloseRevoked {
				t.Fatalf("closed with %d", got)
			}
			second.sync()
			if st, err := r.b.Status(ctx, admin.UserID, 5); err != nil || !st.Connected || st.HelperID != "h2" {
				t.Fatalf("%+v %v", st, err)
			}
			if st, err := r.b.Status(ctx, admin.UserID, 0); err != nil || st.HelperID != "" {
				t.Fatalf("%+v %v", st, err)
			}
		})
	}
}
