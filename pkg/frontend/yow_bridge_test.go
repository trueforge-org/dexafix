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
