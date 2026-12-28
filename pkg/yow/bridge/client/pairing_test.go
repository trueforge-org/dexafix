package bridgeclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var token = strings.Repeat("a", 64)

func TestOnlyAnOriginOverHTTPSOrLoopbackIsTaken(t *testing.T) {
	for in, want := range map[string]string{
		"https://scale.example.net":    "https://scale.example.net",
		"https://scale.example.net:1/": "https://scale.example.net:1",
		"http://localhost:8080/":       "http://localhost:8080",
		"http://127.0.0.1":             "http://127.0.0.1",
		"http://[::1]:80":              "http://[::1]:80",
	} {
		if u, err := serverURL(in); err != nil || u.String() != want {
			t.Error(in, u, err)
		}
	}
	for in, want := range map[string]error{
		"https://user@host": errOrigin, "https://:pw@host": errOrigin, "https://host/path": errOrigin,
		"https://host?q=1": errOrigin, "https://host#f": errOrigin, "mailto:someone": errOrigin, ":": errOrigin,
		"http://scale.example.net": errInsecure, "ftp://host": errInsecure, "": errInsecure, "https://": errNoHost,
	} {
		if _, err := serverURL(in); err != want {
			t.Error(in, err)
		}
	}
}

func TestInvitations(t *testing.T) {
	ours := `  {"version":1,"server":"https://a.example","token":"t","type":"dexafix","expiresAt":5}
`
	if in, err := ParseInvitation([]byte(ours)); err != nil || in.Type != "dexafix" || in.ExpiresAt != 5 {
		t.Fatal(in, err)
	}
	// An invitation of YOW's bridge, without a type, is refused.
	yow := `{"version":1,"server":"https://a.example","token":"t","expiresAt":5}`
	if _, err := ParseInvitation([]byte(yow)); err != errInvitation {
		t.Fatal(err)
	}
	for in, want := range map[string]error{
		`nonsense`: errInvitation, `{"version":2,"token":"t"}`: errInvitation, `{"version":1}`: errInvitation,
		`{"version":1,"token":5}`: errInvitation, `{"version":1,"token":"t","type":"other"}`: errInvitation,
		`{"version":1,"token":"t","server":"http://a.example"}`:                  errInvitation,
		`{"version":1,"token":"t","type":"dexafix","server":"http://a.example"}`: errInsecure,
	} {
		if _, err := ParseInvitation([]byte(in)); err != want {
			t.Error(in, err)
		}
	}
}

func TestExchange(t *testing.T) {
	var path, agent, accept, kind string
	var body map[string]string
	status, reply := 200, `{"credential":"cred","helperId":"help","expiresAt":9}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, agent, accept, kind = r.URL.Path, r.UserAgent(), r.Header.Get("Accept"), r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		if status == 302 {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer server.Close()
	ctx := context.Background()
	p, err := Exchange(ctx, nil, Invitation{Version: 1, Server: server.URL + "/", Token: token, Type: "dexafix"}, "UA/1")
	if err != nil || p != (Pairing{Server: server.URL, Credential: "cred", HelperID: "help", ExpiresAt: 9, Type: "dexafix"}) {
		t.Fatal(p, err)
	}
	if path != "/api/v1/bridge/exchange" || agent != "UA/1" || accept != "application/json" || kind != "application/json" ||
		body["token"] != token || len(body["attemptId"]) != 32 {
		t.Fatal(path, agent, accept, kind, body)
	}
	in := Invitation{Version: 1, Server: server.URL, Token: token, Type: "dexafix"}
	const secret = "arbitrary body with credentials"
	for _, tc := range []struct {
		status      int
		reply, want string
	}{
		{403, "error code: 1010\n", "Cloudflare blocked"},
		{401, secret, "Invitation is invalid, expired, or already used"},
		{403, secret, "Server or proxy refused pairing"},
		{409, secret, "A bridge is already paired"},
		{429, secret, "Too many pairing attempts"},
		{502, secret, "Pairing request failed (HTTP 502)"},
		{302, secret, "Pairing request failed (HTTP 302)"},
		{200, "nonsense", "did not return a bridge credential"},
		{200, `{"helperId":"h"}`, "did not return a bridge credential"},
		{200, `{"credential":"c"}`, "did not return a bridge credential"},
	} {
		status, reply = tc.status, tc.reply
		_, err := Exchange(ctx, server.Client(), in, "UA")
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), secret) {
			t.Error(tc.status, err)
		}
	}
	if _, err := Exchange(ctx, nil, Invitation{Server: "http://a.example"}, "UA"); err != errInsecure {
		t.Fatal(err)
	}
	server.Close()
	if _, err := Exchange(ctx, nil, in, "UA"); err == nil || !strings.HasPrefix(err.Error(), "Pairing request failed: ") {
		t.Fatal(err)
	}
}

func TestThePairingIsStoredForItsOwnerOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if _, err := Load(dir); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := Forget(dir); err != nil {
		t.Fatal(err)
	}
	p := Pairing{Server: "https://a.example", Credential: "cred", HelperID: "help", Type: "dexafix"}
	if err := Save(dir, p); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "pairing.json"))
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatal(info, err)
	}
	if got, err := Load(dir); err != nil || got != p {
		t.Fatal(got, err)
	}
	for content, want := range map[string]string{
		"nonsense": "cannot be read", `{"server":"https://a.example"}`: "cannot be read",
		`{"server":"https://a.example","credential":"c"}`:                 "pair again",
		`{"server":"http://a.example","credential":"c","type":"dexafix"}`: "Use HTTPS",
		`{"server":"https://a.example","credential":"c","type":"other"}`:  "pair again",
	} {
		if err := os.WriteFile(filepath.Join(dir, "pairing.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), want) {
			t.Error(content, err)
		}
	}
	if err := Forget(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "pairing.json", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if Forget(dir) == nil {
		t.Fatal("a folder was forgotten")
	}
}
