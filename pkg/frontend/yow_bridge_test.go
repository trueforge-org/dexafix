package frontend

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

func TestTheBridgeCallsAnswerInJSONWhenTheyFail(t *testing.T) {
	api, err := apiclient.New("http://backend.internal", &http.Client{Transport: apiclient.InProcess(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))}, "s")
	if err != nil {
		t.Fatal(err)
	}
	s := &Frontend{api: api}
	for name, h := range map[string]func(http.ResponseWriter, *http.Request, models.User){
		"invite": s.adminBridgeInvite, "command": s.adminBridgeCommand, "revoke": s.adminBridgeRevoke, "status": s.adminBridgeStatus,
	} {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/", strings.NewReader("{}")), models.User{})
		if w.Code != 503 || !strings.Contains(w.Body.String(), `"code":"unavailable"`) {
			t.Error(name, w.Code, w.Body.String())
		}
		if name == "status" {
			continue
		}
		w = httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/", strings.NewReader("{")), models.User{})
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
	h := s.bridgeSocket()
	ask := func(addr string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", yowBridgeSocketPath, nil)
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
