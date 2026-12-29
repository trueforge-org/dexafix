package cmd

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// A stand-in for the api's gateway door: the config and the heartbeat answer, and the secret is checked.
func yowAPI(t *testing.T, secret string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var beats atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Dexafix-Yow") != secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/internal/v1/yow/config":
			w.Write([]byte(`{"enabled":true}`))
		case "/internal/v1/yow/heartbeat":
			beats.Add(1)
			w.Write([]byte(`{"ok":true}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &beats
}

func TestServeYowNeedsAListenerABackendAndASecret(t *testing.T) {
	err := runServe(t, "yow")
	if err == nil || !strings.Contains(err.Error(), "--yow-listen") {
		t.Errorf("no listener: %v", err)
	}
	err = runServe(t, "yow", "--yow-listen", ":0")
	if err == nil || !strings.Contains(err.Error(), "--backend-url") {
		t.Errorf("no backend URL: %v", err)
	}
	err = runServe(t, "yow", "--yow-listen", ":0", "--backend-url", "http://api:8081")
	if err == nil || !strings.Contains(err.Error(), "yow-secret-file") {
		t.Errorf("no secret: %v", err)
	}
	p := writeSecretFile(t, strings.Repeat("y", 40)+"\n")
	err = runServe(t, "yow", "--yow-listen", ":0", "--backend-url", "https://api:8081", "--yow-secret-file", p)
	if err == nil || !strings.Contains(err.Error(), "mutual TLS") {
		t.Errorf("https without certificates: %v", err)
	}
	err = runServe(t, "yow", "--yow-listen", ":0", "--backend-url", "api", "--yow-secret-file", p)
	if err == nil {
		t.Error("a backend address without a scheme")
	}
	err = runServe(t, "yow", "--yow-listen", ":0", "--backend-url", "ftp://api:8081", "--yow-secret-file", p)
	if err == nil || !strings.Contains(err.Error(), "http://host:port") {
		t.Errorf("a backend address with another scheme: %v", err)
	}
	err = runServe(t, "yow", "--yow-listen", "not an address", "--backend-url", "http://api:8081", "--yow-secret-file", p)
	if err == nil {
		t.Error("a listen address that does not parse")
	}
	err = runServe(t, "yow", "--yow-listen", ":0", "--backend-url", "http://api:8081", "--yow-secret-file", p, "--pprof")
	if err == nil || !strings.Contains(err.Error(), "--health-listen") {
		t.Errorf("pprof without a health listener: %v", err)
	}
}

func TestServeYowLiveListenerFlagIsValidatedAndAloneServes(t *testing.T) {
	flags := serveYowCmd.Flags()
	for _, name := range []string{"yow-listen", "yow-tls-listen", "yow-live-listen", "pprof", "health-listen", "backend-url", "yow-secret-file"} {
		f := flags.Lookup(name)
		old := f.Value.String()
		t.Cleanup(func() { _ = flags.Set(name, old) })
	}
	for name, value := range map[string]string{"pprof": "false", "yow-listen": "", "yow-tls-listen": "", "yow-live-listen": "", "health-listen": "", "backend-url": "", "yow-secret-file": ""} {
		_ = flags.Set(name, value)
	}
	p := writeSecretFile(t, strings.Repeat("y", 40)+"\n")
	err := runServe(t, "yow", "--yow-live-listen", ":0")
	if err == nil || !strings.Contains(err.Error(), "--backend-url") {
		t.Errorf("the live listener alone is not a listener: %v", err)
	}
	err = runServe(t, "yow", "--yow-live-listen", "not an address", "--backend-url", "http://api:8081", "--yow-secret-file", p)
	if err == nil {
		t.Error("a live UDP address that does not parse")
	}
}

func TestServeYowServesAndReportsReadyOnceItHasItsSettings(t *testing.T) {
	logs := captureLog(t)
	secret := strings.Repeat("y", 40)
	api, beats := yowAPI(t, secret)
	t.Setenv("DEXAFIX_DSN_FILE", "/nowhere")
	health, listen := freeAddr(t), freeAddr(t)
	args := []string{"serve", "yow", "--backend-url", api.URL, "--yow-secret-file", writeSecretFile(t, secret+"\n"),
		"--yow-listen", listen, "--yow-live-listen", "127.0.0.1:0", "--health-listen", health}
	stop, done := serveInBackground(t, "http://"+health+"/readyz", args...)
	resp, err := http.Post("http://"+listen+"/once", "application/x-www-form-urlencoded", strings.NewReader("action=get"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 503 && resp.StatusCode != 200 { // the fake api has no /scale: the gateway answers 503
		t.Errorf("status %d", resp.StatusCode)
	}
	if resp.Header.Get("Server") != "" {
		t.Errorf("a Server header: %q", resp.Header.Get("Server"))
	}
	for beats.Load() == 0 {
		// the heartbeat is sent at once
		if _, err := http.Get("http://" + health + "/healthz"); err != nil {
			t.Fatal(err)
		}
	}
	stop()
	if err := waitEnded(t, done); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), "ignored: the YOW gateway has no database") || !strings.Contains(logs.String(), "serving the YOW gateway") {
		t.Errorf("log:\n%s", logs.String())
	}
}

func TestServeYowWarnsAboutPlainHTTPToAPublicApi(t *testing.T) {
	logs := captureLog(t)
	secret := strings.Repeat("y", 40)
	err := runServe(t, "yow", "--yow-listen", freeAddr(t), "--backend-url", "http://203.0.113.5:1", "--yow-secret-file", writeSecretFile(t, secret+"\n"),
		"--health-listen", "not an address")
	if err == nil {
		t.Fatal("started with a health listener that cannot bind")
	}
	if !strings.Contains(logs.String(), "plain HTTP at an address that is not private") {
		t.Errorf("log:\n%s", logs.String())
	}
}

func TestServeYowOverMutualTLSFilesIsBuiltLikeTheWebClient(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mtls")
	if _, _, err := run(t, "secrets", "mtls", "--link", "yow", "--name", "127.0.0.1", "--dir", dir); err != nil {
		t.Fatal(err)
	}
	p := writeSecretFile(t, strings.Repeat("y", 40)+"\n")
	err := runServe(t, "yow", "--yow-listen", ":0", "--backend-url", "https://127.0.0.1:1", "--yow-secret-file", p,
		"--backend-ca-file", filepath.Join(dir, "yow-ca.pem"), "--backend-client-cert-file", filepath.Join(dir, "yow.pem"),
		"--backend-client-key-file", filepath.Join(dir, "yow.key"), "--health-listen", "not an address")
	if err == nil || !strings.Contains(err.Error(), "health listener") {
		t.Errorf("with the mutual TLS files the gateway starts and then stops at the health address: %v", err)
	}
}

func TestServeCombinedRunsTheYowGatewayInProcess(t *testing.T) {
	addr, yow := freeAddr(t), freeAddr(t)
	args := append([]string{"serve", "--listen", addr, "--yow-listen", yow, "--yow-live-listen", "127.0.0.1:0"}, sqliteArgs(t)...)
	stop, done := serveInBackground(t, "http://"+addr+"/healthz", args...)
	var status int
	for i := 0; i < 200 && status == 0; i++ {
		if resp, err := http.Post("http://"+yow+"/once", "application/x-www-form-urlencoded", strings.NewReader("action=get")); err == nil {
			resp.Body.Close()
			status = resp.StatusCode
		}
	}
	if status == 0 {
		t.Fatal("the YOW listener of the combined server does not answer")
	}
	stop()
	if err := waitEnded(t, done); err != nil {
		t.Fatal(err)
	}
}

func TestServeCombinedStopsWhenTheYowListenerCannotBind(t *testing.T) {
	args := append([]string{"serve", "--listen", freeAddr(t), "--yow-listen", "not an address"}, sqliteArgs(t)...)
	if _, _, err := run(t, args...); err == nil {
		t.Fatal("started with a YOW address that cannot be used")
	}
}
