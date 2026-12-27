package frontend

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
)

func TestTheBridgeCallsAnswerInJSONWhenTheyFail(t *testing.T) {
	api, err := apiclient.New("http://backend.internal", &http.Client{Transport: apiclient.InProcess(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))}, "s")
	if err != nil {
		t.Fatal(err)
	}
	s := &Frontend{api: api}
	for name, h := range map[string]http.HandlerFunc{
		"invite": s.bridgeInvite, "command": s.bridgeCommand, "revoke": s.bridgeRevoke, "status": s.bridgeStatus,
	} {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/", strings.NewReader("{}")))
		if w.Code != 503 || !strings.Contains(w.Body.String(), `"code":"unavailable"`) {
			t.Error(name, w.Code, w.Body.String())
		}
		if name == "status" || name == "revoke" { // no body to read
			continue
		}
		w = httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/", strings.NewReader("{")))
		if w.Code != 400 {
			t.Error(name, w.Code)
		}
	}
	w := httptest.NewRecorder()
	bridgeError(w, errors.New("x"))
	if w.Code != 503 {
		t.Error(w.Code)
	}
}

// The panel's socket goes around the limits of requests, but not around the rate of an address.
func TestThePanelSocketIsRateLimitedPerAddress(t *testing.T) {
	s := &Frontend{}
	h := s.ownerBridgeSocket()
	ask := func(addr string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", ownerBridgeSocketPath, nil)
		r.RemoteAddr = addr
		h.ServeHTTP(w, r)
		return w.Code
	}
	for range frontendBurst {
		ask("192.0.2.1:1")
	}
	if got := ask("192.0.2.1:2"); got != http.StatusTooManyRequests {
		t.Fatal(got)
	}
	if got := ask("192.0.2.2:1"); got != http.StatusUpgradeRequired {
		t.Fatal("another address:", got)
	}
}

// The DexaFix bridge's upgrades that the backend has not answered are bounded; an open socket is not
// counted.
func TestTheWaitingUpgradesOfTheDexaFixBridgeAreBounded(t *testing.T) {
	var waiting sync.WaitGroup
	hold := make(chan struct{})
	s := &Frontend{}
	s.apiHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The api lifts the deadlines of a socket through the writer it is given.
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
		if r.URL.Query().Has("open") {
			if _, _, err := w.(http.Hijacker).Hijack(); err == nil {
				t.Error("a recorder cannot be taken over")
			}
		}
		waiting.Done()
		<-hold
	})
	h := s.programBridgeSocket()
	n := 0
	ask := func(ctx context.Context, query string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(ctx, "GET", bridgeapi.PathSocket+query, nil)
		n++
		r.RemoteAddr = fmt.Sprintf("192.0.2.%d:1", n%250+1)
		h.ServeHTTP(w, r)
		return w.Code
	}
	var done sync.WaitGroup
	start := func(query string) {
		waiting.Add(1)
		done.Add(1)
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", bridgeapi.PathSocket+query, nil)
		go func() { defer done.Done(); h.ServeHTTP(w, r) }()
		waiting.Wait()
	}
	// Sockets that opened hold nothing, however many there are.
	for range frontendBurst / 2 {
		start("?open")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range frontendMaxInFlight {
		waiting.Add(1)
		done.Add(1)
		n++
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", bridgeapi.PathSocket, nil)
		r.RemoteAddr = fmt.Sprintf("192.0.2.%d:1", n%250+1)
		go func() { defer done.Done(); h.ServeHTTP(w, r) }()
	}
	waiting.Wait()
	if got := ask(ctx, ""); got != http.StatusServiceUnavailable {
		t.Error(got)
	}
	close(hold)
	done.Wait()
}
