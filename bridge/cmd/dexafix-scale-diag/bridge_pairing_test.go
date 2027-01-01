package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	sharedbridge "github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	bridgeclient "github.com/trueforge-org/dexafix/pkg/yow/bridge/client"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/matwppsim"
)

const pairedKey = "0123456789abcdef0123456789abcdef"

func savePairing(t *testing.T, server, credential string) string {
	t.Helper()
	dir := t.TempDir()
	if err := bridgeclient.Save(dir, bridgeclient.Pairing{Server: server, Credential: credential, HelperID: "helper-1", Type: sharedbridge.InvitationType}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTheLocalBridgePairingUnlocksARegisteredMatsSettings(t *testing.T) {
	const mac = "24E42F5A1234"
	const credential = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	backend := simulatedMat(t, matwppsim.Options{
		Layout: matwppsim.LayoutModel63, Firmware: 129, MAC: "24:E4:2F:5A:12:34", Secret: "1122334455667788",
		Linked: true, AccountSecret: pairedKey, UserID: 7,
		ServerHost: "mat.example.com:443", ServerScheme: "https", SSID: "HomeNet", Password: "password123",
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != sharedbridge.PathSleepAccountKey {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+credential {
			t.Errorf("authorization header: %q", r.Header.Get("Authorization"))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if got := r.URL.Query().Get("mac"); got != mac {
			t.Errorf("mac query: %q", got)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(sharedbridge.SleepAccountKey{MAC: mac, Secret: pairedKey})
	}))
	defer srv.Close()
	dir := savePairing(t, srv.URL, credential)
	code, text := settings(t, backend, "--bridge-state-dir="+dir, "--json", "--expect-server=https://mat.example.com:443", "--expect-ssid=HomeNet")
	if code != 0 || !strings.Contains(text, `"authentication":"accepted"`) || !strings.Contains(text, `"status":"ok"`) ||
		!strings.Contains(text, `"host":"mat.example.com:443"`) || !strings.Contains(text, `"savedSsid":"HomeNet"`) {
		t.Fatalf("paired settings: %d\n%s", code, text)
	}
	for _, secret := range []string{pairedKey, "password123", credential} {
		if strings.Contains(text, secret) {
			t.Errorf("report leaked %q", secret)
		}
	}
	if bridgePairingRequested(dir) != true || bridgePairingRequested(filepath.Join(dir, "absent")) != true {
		t.Error("pairing lookup did not follow the state folder")
	}
	_, err := bridgeclient.Load(defaultBridgeStateDir())
	if bridgePairingRequested("") != (err == nil) {
		t.Error("default pairing lookup disagree")
	}
}

func TestTheBridgePairingFailureStillShowsKeyRequired(t *testing.T) {
	backend := simulatedMat(t, matwppsim.Options{Firmware: 129, Linked: true, AccountSecret: pairedKey})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"not found"}`)
	}))
	defer srv.Close()
	dir := savePairing(t, srv.URL, strings.Repeat("c", 64))
	code, text := settings(t, backend, "--bridge-state-dir="+dir)
	if code != 1 || !strings.Contains(text, "did not find this mat in the selected bridge pairing's household") || !strings.Contains(text, "key-required") {
		t.Fatalf("server refusal: %d\n%s", code, text)
	}
	code, text = settings(t, backend, "--bridge-state-dir="+filepath.Join(dir, "absent"))
	if code != 1 || !strings.Contains(text, "Could not load the bridge pairing") {
		t.Fatalf("missing pairing: %d\n%s", code, text)
	}
}

func TestTheBridgePairingIsNotAskedForAFactoryMat(t *testing.T) {
	backend := simulatedMat(t, matwppsim.Options{Firmware: 129})
	dir := savePairing(t, "http://127.0.0.1:1", strings.Repeat("c", 64))
	code, text := settings(t, backend, "--bridge-state-dir="+dir, "--json")
	if code != 0 || !strings.Contains(text, `"authentication":"not-requested"`) {
		t.Fatalf("factory mat: %d\n%s", code, text)
	}
}

func TestBridgeAccountKeyReadsOnlyAValidAnswer(t *testing.T) {
	const mac = "24E42F5A1234"
	const credential = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	bodyOK := `{"mac":"` + mac + `","secret":"` + pairedKey + `"}`
	for name, tc := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"unauthorized": {http.StatusUnauthorized, `{}`, "refused the bridge pairing"},
		"forbidden":    {http.StatusForbidden, `{}`, "may not read"},
		"not found":    {http.StatusNotFound, `{}`, "did not find this mat in the selected bridge pairing's household"},
		"too many":     {http.StatusTooManyRequests, `{}`, "too many attempts"},
		"server error": {http.StatusInternalServerError, `{}`, "HTTP 500"},
		"garbage":      {http.StatusOK, `not json`, "invalid answer"},
		"wrong mac":    {http.StatusOK, `{"mac":"24E42F5A9999","secret":"` + pairedKey + `"}`, "invalid answer"},
		"short key":    {http.StatusOK, `{"mac":"` + mac + `","secret":"short"}`, "invalid answer"},
		"too big":      {http.StatusOK, strings.Repeat(" ", 4097), "invalid answer"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer "+credential {
					t.Errorf("authorization header: %q", r.Header.Get("Authorization"))
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			key, err := bridgeAccountKey(context.Background(), bridgeclient.Pairing{Server: srv.URL, Credential: credential}, mac)
			if key != "" || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("key %q, error %v", key, err)
			}
			if strings.Contains(err.Error(), credential) || strings.Contains(err.Error(), pairedKey) {
				t.Fatalf("error leaked a secret: %v", err)
			}
		})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, bodyOK)
	}))
	defer srv.Close()
	key, err := bridgeAccountKey(context.Background(), bridgeclient.Pairing{Server: srv.URL, Credential: credential}, mac)
	if err != nil || key != pairedKey {
		t.Fatalf("good answer: %q %v", key, err)
	}
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	address := closed.URL
	closed.Close()
	if _, err := bridgeAccountKey(context.Background(), bridgeclient.Pairing{Server: address, Credential: credential}, mac); err == nil || !strings.Contains(err.Error(), "could not reach the server") {
		t.Fatalf("unreachable server: %v", err)
	}
	if _, err := bridgeAccountKey(context.Background(), bridgeclient.Pairing{Server: "http://[::1", Credential: credential}, mac); err == nil || !strings.Contains(err.Error(), "address of the pairing is invalid") {
		t.Fatalf("invalid address: %v", err)
	}
}
