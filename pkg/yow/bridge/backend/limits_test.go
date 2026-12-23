package bridgebackend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/coder/websocket"
)

// Commands to a bridge that reads slowly wait in a bounded queue: the same one is queued once, and
// a full queue refuses at once and leaves nothing pending.
func TestASlowBridgeIsGivenNoMoreThanItsQueueHolds(t *testing.T) {
	r := newRig(t, slow)
	h := &helperConn{out: make(chan []byte, 1), line: newLine("h", admin.UserID, 0)}
	client := clientPrefix(admin.UserID) + "x"
	first := command(t, client, "c1", "device.probe", `{}`)
	for range 3 {
		if err := r.b.dispatch(h, admin, first); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.out) != 1 {
		t.Fatal("queued more than once:", len(h.out))
	}
	enroll := command(t, client, "c2", "device.enroll", `{"approved":true}`)
	if err := r.b.dispatch(h, admin, enroll); !errors.Is(err, ErrSlowBridge) {
		t.Fatal(err)
	}
	if len(h.line.pending) != 1 || len(h.line.enrols) != 0 {
		t.Fatal("what was not queued is pending", len(h.line.pending), len(h.line.enrols))
	}
	// Another socket of the bridge did not get it, so it is sent there.
	again := &helperConn{out: make(chan []byte, 1), line: h.line}
	if err := r.b.dispatch(again, admin, first); err != nil || len(again.out) != 1 {
		t.Fatal(err, len(again.out))
	}
}

func TestTheWriterEndsWhenTheSocketIsGone(t *testing.T) {
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer close(done)
		ws, err := websocket.Accept(w, req, nil)
		if err != nil {
			t.Error(err)
			return
		}
		_ = ws.CloseNow()
		h := &helperConn{ws: ws, out: make(chan []byte, 1)}
		h.out <- []byte("{}")
		h.writeQueued(context.Background()) // returns at the failed write
	}))
	defer srv.Close()
	ws, _, err := websocket.Dial(context.Background(), srv.URL, nil)
	if err == nil {
		defer ws.CloseNow()
	}
	<-done
}

// The last sockets of an instance are kept for those Reserved names.
func TestSomeSocketsAreKeptBack(t *testing.T) {
	r := newRig(t, slow)
	var reserved bool
	r.b.cfg.Reserved = func(context.Context, int64) bool { return reserved }
	r.b.mu.Lock()
	r.b.helpers = MaxBridgeSockets - ReservedBridgeSockets
	for i := range MaxUI - ReservedUI {
		r.b.uis["u999-"+strconv.Itoa(i)] = &uiConn{user: 999, out: make(chan []byte, 1), done: make(chan struct{})}
	}
	r.b.mu.Unlock()
	if p, got := r.dial("/bridge?run=a"); p != nil || got != http.StatusServiceUnavailable {
		t.Fatal("bridge:", got)
	}
	if p, got := r.dial("/ui"); p != nil || got != http.StatusTooManyRequests {
		t.Fatal("panel:", got)
	}
	reserved = true
	r.bridge("a")
	r.panel()
	r.b.mu.Lock()
	r.b.helpers = 1
	r.b.mu.Unlock()
}
