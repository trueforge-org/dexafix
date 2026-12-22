package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"net/http"
	"net/http/httptest"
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
		"bridge":           {"bridge"},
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
