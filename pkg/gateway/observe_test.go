package gateway

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type observed struct {
	body   string
	path   string
	addr   string
	secure bool
	status int
}

func TestUnmatchedRoutesCanBeObservedWithoutChangingThe404(t *testing.T) {
	got := make(chan observed, 1)
	g := newGateway(t, Options{
		UnmatchedWanted: func(r *http.Request) bool { return r.Method == http.MethodPost },
		ObserveUnmatched: func(r *Request, status int) {
			got <- observed{string(r.Body), r.URL.Path, r.ClientAddr, r.Secure, status}
		},
	})
	g.Apply(on)
	addr := listen(t, g, false)

	without := newGateway(t, Options{})
	without.Apply(on)
	plain := listen(t, without, false)

	req := post("/v2/new", "action=probe&x=1", "")
	reply := send(t, addr, req)
	if reply != send(t, plain, req) {
		t.Fatalf("the observed 404 changed: %q", reply)
	}
	select {
	case o := <-got:
		if o.path != "/v2/new" || o.body != "action=probe&x=1" || o.addr != "127.0.0.1" || o.secure || o.status != http.StatusNotFound {
			t.Fatalf("observed %+v", o)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the unmatched request was not observed")
	}
	if n := len(got); n != 0 {
		t.Fatalf("a matched or unwanted request was observed (%d)", n)
	}
	// A GET is asked about, but the callback's Wanted says no.
	if reply := send(t, addr, "GET /other HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n"); !strings.HasPrefix(reply, "HTTP/1.1 404 ") {
		t.Fatalf("got %q", reply)
	}
	if len(got) != 0 {
		t.Fatal("a request the Wanted function refused was observed")
	}
	// A matched request never takes the unmatched path.
	if reply := send(t, addr, post("/once", "a=1", "")); !strings.HasPrefix(reply, "HTTP/1.1 200 ") {
		t.Fatalf("got %q", reply)
	}
	if len(got) != 0 {
		t.Fatal("a matched request was observed as unmatched")
	}
}

func TestAnUnmatchedBodyOverTheLimitLeavesThe404Alone(t *testing.T) {
	observed := false
	g := newGateway(t, Options{
		UnmatchedWanted:  func(*http.Request) bool { return true },
		ObserveUnmatched: func(*Request, int) { observed = true },
	})
	req, _ := http.NewRequest(http.MethodPost, "http://x/other", strings.NewReader(strings.Repeat("x", MaxBody+1)))
	rep := g.unmatched(req, &g.sites[0], "127.0.0.1", false, true, MaxBody)
	if !strings.HasPrefix(string(rep.Raw), "HTTP/1.1 404 ") || !rep.Close || observed {
		t.Fatalf("got %q, close %v, observed %v", rep.Raw, rep.Close, observed)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("cut off") }

func TestAnUnreadableUnmatchedBodyLeavesThe404Alone(t *testing.T) {
	observed := false
	g := newGateway(t, Options{
		UnmatchedWanted: func(*http.Request) bool { return true },
		ObserveUnmatched: func(*Request, int) {
			observed = true
		},
	})
	req, _ := http.NewRequest(http.MethodPost, "http://x/other", failingReader{})
	rep := g.unmatched(req, &g.sites[0], "127.0.0.1", false, true, MaxBody)
	if !strings.HasPrefix(string(rep.Raw), "HTTP/1.1 404 ") || !rep.Close || observed {
		t.Fatalf("got %q, close %v, observed %v", rep.Raw, rep.Close, observed)
	}
	req.Body = io.NopCloser(strings.NewReader("body"))
	rep = g.unmatched(req, &g.sites[0], "127.0.0.1", false, false, MaxBody)
	if !strings.HasPrefix(string(rep.Raw), "HTTP/1.1 404 ") || !observed {
		t.Fatalf("with a readable body: %q, observed %v", rep.Raw, observed)
	}
	only := newGateway(t, Options{ObserveUnmatched: func(*Request, int) { observed = true }})
	req.Body = io.NopCloser(strings.NewReader("body"))
	if rep := only.unmatched(req, &only.sites[0], "127.0.0.1", false, false, MaxBody); !strings.HasPrefix(string(rep.Raw), "HTTP/1.1 404 ") {
		t.Fatalf("without Wanted: %q", rep.Raw)
	}
}
