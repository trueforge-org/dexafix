package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type buffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// server pairs and serves sockets; connected gets a value once a socket ran its scan.
func server(t *testing.T, connected chan<- struct{}) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/bridge/exchange" {
			_, _ = io.WriteString(w, `{"credential":"secret-credential","helperId":"help"}`)
			return
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		// A scan reaches the simulated scale, which is not there: the command fails.
		scan := `{"protocol":"yow.bridge","version":1,"kind":"command","id":"s","operationId":"s","name":"device.scan.start","parameters":{"model":"WBS06"}}`
		if ws.Write(context.Background(), websocket.MessageText, []byte(scan)) != nil {
			return
		}
		for {
			_, data, err := ws.Read(context.Background())
			if err != nil {
				return
			}
			if strings.Contains(string(data), `"kind":"error"`) {
				connected <- struct{}{}
			}
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

// started runs the tool until the server has its socket, then interrupts it.
func started(t *testing.T, connected <-chan struct{}, stdin string, args ...string) string {
	t.Helper()
	var out buffer
	signals := make(chan os.Signal)
	done := make(chan int)
	go func() { done <- run(args, strings.NewReader(stdin), &out, signals) }()
	select {
	case <-connected:
	case <-time.After(20 * time.Second):
		t.Fatal("no socket: ", out.String())
	}
	signals <- syscall.SIGTERM
	select {
	case code := <-done:
		if code != 0 {
			t.Fatal(code, out.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("still running: ", out.String())
	}
	return out.String()
}

func TestItPairsFromStandardInputAndResumes(t *testing.T) {
	connected := make(chan struct{}, 10)
	address := server(t, connected)
	dir := t.TempDir()
	invitation := `{"version":1,"server":"` + address + `","token":"` + strings.Repeat("a", 64) + `","type":"dexafix"}`
	for _, out := range []string{
		started(t, connected, invitation+"\n", "--scale", "127.0.0.1:1", "--state-dir", dir),
		started(t, connected, invitation, "--scale", "127.0.0.1:1", "--state-dir", t.TempDir()), // no newline
		started(t, connected, "", "--scale", "127.0.0.1:1", "--state-dir", dir, "--resume"),
	} {
		if strings.Contains(out, "secret-credential") || strings.Contains(out, "aaaa") {
			t.Fatal("a secret is printed: ", out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "pairing.json")); err != nil {
		t.Fatal(err)
	}
}

func TestItSaysWhyItCannotStart(t *testing.T) {
	address := server(t, make(chan struct{}, 1))
	good := `{"version":1,"server":"` + address + `","token":"t","type":"dexafix"}`
	ours := []string{"--scale", "127.0.0.1:1", "--state-dir", t.TempDir()}
	for name, tc := range map[string]struct {
		args  []string
		stdin string
		code  int
		want  string
	}{
		"no scale":      {nil, "", 2, "--scale host:port is required"},
		"an argument":   {append(ours, "more"), "", 2, "there are no arguments"},
		"unknown flag":  {[]string{"--nope"}, "", 2, "flag provided but not defined"},
		"no invitation": {ours, "", 1, "Could not start: EOF"},
		"nonsense":      {ours, "x\n", 1, "Invalid pairing invitation"},
		"refused": {ours, `{"version":1,"server":"` + address + `/","token":"t"}` + "\n", 1,
			"Could not start: "},
		"cannot store":      {[]string{"--scale", "x:1", "--state-dir", filepath.Join(os.DevNull, "x")}, good, 1, "Could not start: "},
		"nothing to resume": {append(ours, "--resume"), "", 1, "pairing.json"},
	} {
		t.Run(name, func(t *testing.T) {
			var out buffer
			if code := run(tc.args, strings.NewReader(tc.stdin), &out, nil); code != tc.code || !strings.Contains(out.String(), tc.want) {
				t.Fatal(code, out.String())
			}
		})
	}
}

func TestMainExitsWithTheCodeOfRun(t *testing.T) {
	oldExit, oldArgs := exit, os.Args
	t.Cleanup(func() { exit, os.Args = oldExit, oldArgs })
	code := -1
	exit = func(c int) { code = c }
	os.Args = []string{"yowbridge"}
	main()
	if code != 2 {
		t.Fatal(code)
	}
}
