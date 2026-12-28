package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"net/http"
	"net/http/httptest"

	"github.com/coder/websocket"

	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/wppsim"
)

// server is a tiny YOW server for one WBS13: enough to log in and take an upload.
func server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		write := func(s string) { _, _ = w.Write([]byte(s)) }
		switch r.URL.Path + " " + r.Form.Get("action") {
		case "/once get":
			write(`{"status":0,"body":{"once":"` + strings.Repeat("a", 24) + `"}}`)
		case "/session new":
			write(`{"status":0,"body":{"sessionid":"` + strings.Repeat("b", 24) + `","syp":{"utc":` + strconv.FormatInt(time.Now().Unix(), 10) + `},"ctp":{"goff":0,"dst":0,"ngoff":0},"ind":{"stp":0,"fm":7,"ws":0},"sp":{"users":[]}}}`)
		case "/v2/summary getforscale":
			write(`{"status":0,"body":[]}`)
		case "/v2/screen getbydeviceid":
			write(`{"status":0,"body":{"device":[],"user":[]}}`)
		case "/v2/screen getcontentbydeviceid":
			write(`{"status":0,"body":{"user_screens":[]}}`)
		case "/v2/measure getlastupdate":
			write(`{"status":0,"body":{"devices":[]}}`)
		case "/v2/feature getbydevice":
			write(`{"status":0,"body":{"device_features":[],"user_features":[]}}`)
		default:
			write(`{"status":0}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func call(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestAScenarioRunsAgainstAServer(t *testing.T) {
	srv := server(t)
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret")
	scenario := filepath.Join(dir, "weighin.json")
	if err := os.WriteFile(secret, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scenario, []byte(`{"steps":[{"kind":"login"},{"kind":"upload","impedance":true},{"kind":"resend"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := call("scale", "--url", srv.URL, "--model", "wbs13", "--secret-file", secret, "--scenario", scenario,
		"--firmware", "104", "--chunked", "--trailers", "--dup-headers", "--small-writes", "5")
	if code != 0 {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	var res struct {
		Model   string
		Uploads []struct{ Resend bool }
		Calls   []struct{ Path string }
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Model != "WBS13" || len(res.Uploads) != 2 || !res.Uploads[1].Resend || len(res.Calls) < 9 {
		t.Fatalf("%v %+v", err, res)
	}
	// the default scenario, the secret from the environment
	t.Setenv("YOWSIM_SECRET", "s3cret")
	if code, _, errs = call("scale", "--url", srv.URL); code != 0 {
		t.Fatal(errs)
	}
}

func TestAProblemInTheReplyIsExitStatusOne(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":0,"body":{"once":"` + strings.Repeat("a", 24) + `"}}`))
	}))
	defer srv.Close()
	t.Setenv("YOWSIM_SECRET", "s")
	// every reply is a one-time code: the session reply does not fit
	if code, out, errs := call("scale", "--url", srv.URL, "--model", "WS30"); code != 1 || !strings.Contains(errs, "problem") || !strings.Contains(out, "problems") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	// a server that is not there
	if code, _, errs := call("scale", "--url", "http://127.0.0.1:1", "--retries", "0"); code != 1 || !strings.Contains(errs, "yowsim:") {
		t.Fatalf("%d %s", code, errs)
	}
}

func TestUsageErrorsAreExitStatusTwo(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(bad, []byte(`{"steps":[{"kind":"jump"}]}`), 0o600)
	t.Setenv("YOWSIM_SECRET", "s")
	cases := map[string][]string{
		"no command":       {},
		"unknown command":  {"fly"},
		"bad flag":         {"scale", "--nope"},
		"no url":           {"scale"},
		"ftp url":          {"scale", "--url", "ftp://x"},
		"no host":          {"scale", "--url", "http://"},
		"bad model":        {"scale", "--url", "http://x", "--model", "WBS99"},
		"missing scenario": {"scale", "--url", "http://x", "--scenario", filepath.Join(dir, "none.json")},
		"bad scenario":     {"scale", "--url", "http://x", "--scenario", bad},
		"missing secret":   {"scale", "--url", "http://x", "--secret-file", filepath.Join(dir, "none")},
		"bad mac":          {"scale", "--url", "http://x", "--mac", "nope"},
		"ws30 over https":  {"scale", "--url", "https://x", "--model", "WS30"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			if code, _, errs := call(args...); code != 2 || errs == "" {
				t.Fatalf("%d %q", code, errs)
			}
		})
	}
	t.Setenv("YOWSIM_SECRET", "")
	if code, _, errs := call("scale", "--url", "http://x"); code != 2 || !strings.Contains(errs, "no secret") {
		t.Fatalf("%d %s", code, errs)
	}
}

// broker pairs any bridge and hands each socket to serve.
func broker(t *testing.T, serve func(*websocket.Conn)) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/bridge/exchange" {
			_, _ = w.Write([]byte(`{"credential":"c","helperId":"h"}`))
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		if _, _, err := conn.Read(r.Context()); err == nil { // hello
			serve(conn)
		}
	}))
	t.Cleanup(srv.Close)
	return `{"version":1,"type":"dexafix","server":"` + srv.URL + `","token":"t"}`
}

func TestTheBridgeRunsUntilInterrupted(t *testing.T) {
	old := interrupt
	defer func() { interrupt = old }()
	ctx, cancel := context.WithCancel(context.Background())
	interrupt = func() (context.Context, context.CancelFunc) { return ctx, cancel }
	invitation := broker(t, func(conn *websocket.Conn) {
		cancel()
		_, _, _ = conn.Read(context.Background())
	})
	file := filepath.Join(t.TempDir(), "invitation.json")
	if err := os.WriteFile(file, []byte(invitation), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("YOWSIM_SECRET", "0123456789abcdef")
	code, out, errs := call("bridge", "--invitation-file", file, "--flashed")
	if code != 0 || !strings.Contains(out, `"Firmware": 103`) || !strings.Contains(errs, "connected to") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
}

func TestABridgeThatTheServerRefusesIsExitStatusOne(t *testing.T) {
	t.Setenv("YOWSIM_SECRET", "0123456789abcdef")
	t.Setenv("YOWSIM_INVITATION", broker(t, func(conn *websocket.Conn) {
		_ = conn.Close(websocket.StatusProtocolError, "Unsupported protocol")
	}))
	if code, out, errs := call("bridge"); code != 1 || !strings.Contains(out, `"Password": ""`) || !strings.Contains(errs, "yowsim:") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	t.Setenv("YOWSIM_INVITATION", `{"version":1,"type":"dexafix","server":"http://127.0.0.1:1","token":"t"}`)
	if code, _, errs := call("bridge"); code != 1 || !strings.Contains(errs, "yowsim:") {
		t.Fatalf("%d %s", code, errs)
	}
	// the real interrupt context works
	ctx, stop := interrupt()
	stop()
	<-ctx.Done()
}

func TestBridgeUsageErrorsAreExitStatusTwo(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none")
	t.Setenv("YOWSIM_SECRET", "s")
	t.Setenv("YOWSIM_INVITATION", "x")
	for name, args := range map[string][]string{
		"bad flag":           {"bridge", "--nope"},
		"bad model":          {"bridge", "--model", "WBS99"},
		"missing invitation": {"bridge", "--invitation-file", missing},
		"missing secret":     {"bridge", "--secret-file", missing},
		"bad mac":            {"bridge", "--mac", "nope"},
	} {
		if code, _, errs := call(args...); code != 2 || errs == "" {
			t.Errorf("%s: %d %q", name, code, errs)
		}
	}
	t.Setenv("YOWSIM_INVITATION", "")
	if code, _, errs := call("bridge"); code != 2 || !strings.Contains(errs, "no invitation") {
		t.Fatalf("%d %s", code, errs)
	}
}

func TestMainExitsWithTheStatusOfRun(t *testing.T) {
	var got int
	exit = func(c int) { got = c }
	defer func() { exit = os.Exit }()
	old := os.Args
	os.Args = []string{"yowsim"}
	defer func() { os.Args = old }()
	main()
	if got != 2 {
		t.Fatal(got)
	}
}

func TestTheSimulatedScaleServesUntilInterrupted(t *testing.T) {
	old := interrupt
	defer func() { interrupt = old }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	interrupt = func() (context.Context, context.CancelFunc) { return ctx, cancel }
	t.Setenv("YOWSIM_SECRET", "0123456789abcdef")
	record := filepath.Join(t.TempDir(), "record.jsonl")
	out, stdout := io.Pipe()
	var errs bytes.Buffer
	done := make(chan int)
	go func() {
		code := run([]string{"wpp", "--model", "wbs05", "--record", record}, stdout, &errs)
		_ = stdout.Close()
		done <- code
	}()
	lines := bufio.NewReader(out)
	first, err := lines.ReadString('\n')
	address, ok := strings.CutPrefix(strings.TrimSpace(first), "listening on ")
	if err != nil || !ok {
		t.Fatal(first, err, errs.String())
	}
	c, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write([]byte{'S', 0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	if hello, err := io.ReadAll(c); err != nil || !strings.Contains(string(hello), `"name":"Body+"`) {
		t.Fatal(string(hello), err)
	}
	cancel()
	rest, _ := io.ReadAll(lines)
	if code := <-done; code != 0 || !strings.Contains(string(rest), `"model": "WBS05"`) || !strings.Contains(string(rest), `"password": ""`) {
		t.Fatal(code, string(rest), errs.String())
	}
	if data, err := os.ReadFile(record); err != nil || !strings.Contains(string(data), `"event":"scan"`) {
		t.Fatal(string(data), err)
	}
}

func TestTheClassicFlagsReachTheSimulatedScale(t *testing.T) {
	t.Setenv("YOWSIM_SECRET", "")
	var got wppsim.Hello
	old := serveScale
	defer func() { serveScale = old }()
	serveScale = func(s *wppsim.Scale, l net.Listener) error {
		got = s.Hello()
		return l.Close()
	}
	code, out, errs := call("wpp", "--model", "WBS06", "--classic", "--max-write", "255", "--no-reset-echo", "--drop-first-probe")
	if code != 0 || got.MaxWrite != 255 || got.ModelCandidate != "WBS03" || !strings.Contains(out, `"firmware": 551`) {
		t.Fatal(code, got, out, errs)
	}
}

func TestSimulatedScaleErrors(t *testing.T) {
	t.Setenv("YOWSIM_SECRET", "")
	missing := filepath.Join(t.TempDir(), "none", "file")
	for name, c := range map[string]struct {
		code int
		args []string
	}{
		"bad flag":            {2, []string{"--nope"}},
		"large error command": {2, []string{"--error", "65536"}},
		"large wrong reply":   {2, []string{"--wrong-reply", "65536"}},
		"missing secret file": {2, []string{"--secret-file", missing}},
		"unwritable record":   {2, []string{"--record", missing}},
		"bad model":           {2, []string{"--model", "WS30"}},
		"bad address":         {1, []string{"--listen", "nowhere"}},
		"classic Body Smart":  {2, []string{"--classic"}},
		"write limit over LE": {2, []string{"--max-write", "255"}},
	} {
		if code, _, errs := call(append([]string{"wpp"}, c.args...)...); code != c.code || errs == "" {
			t.Errorf("%s: %d %q", name, code, errs)
		}
	}
	old := serveScale
	defer func() { serveScale = old }()
	serveScale = func(_ *wppsim.Scale, l net.Listener) error {
		_ = l.Close()
		return errors.New("accept failed")
	}
	if code, _, errs := call("wpp"); code != 1 || !strings.Contains(errs, "accept failed") {
		t.Fatalf("%d %s", code, errs)
	}
}
