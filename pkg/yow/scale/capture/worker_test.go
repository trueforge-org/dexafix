package scalecapture

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/workers/runner"
	scaleapi "github.com/trueforge-org/dexafix/pkg/yow/scale/api"
)

const (
	secret    = "0123456789abcdef"
	challenge = "fixed-challenge"
	sessionID = "session-1"
)

// scalews imitates Withings as YOW's capture code expects it. answers replaces the reply of a call
// ("once", "session", "delete", "v2/screen", "v2/summary").
type scalews struct {
	mu      sync.Mutex
	calls   []string
	queries []url.Values
	forms   map[string]url.Values
	answers map[string]http.HandlerFunc
}

func (f *scalews) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	name := strings.TrimPrefix(r.URL.Path, "/")
	if r.PostForm.Get("action") == "delete" {
		name = "delete"
	}
	f.mu.Lock()
	f.calls = append(f.calls, name)
	f.queries = append(f.queries, r.URL.Query())
	f.forms[name] = r.PostForm
	answer := f.answers[name]
	f.mu.Unlock()
	if answer != nil {
		answer(w, r)
		return
	}
	switch name {
	case "once":
		io.WriteString(w, `{"status":0,"body":{"once":"`+challenge+`"}}`)
	case "session":
		sum := sha256.Sum256([]byte(r.PostForm.Get("auth") + ":" + secret + ":" + challenge))
		if r.PostForm.Get("hash") != hex.EncodeToString(sum[:]) {
			io.WriteString(w, `{"status":100,"error":"authentication failed"}`)
			return
		}
		io.WriteString(w, `{"status":0,"body":{"sessionid":"`+sessionID+`","ctp":{"goff":0,"dst":1,"ngoff":3600},"ind":{"fm":0,"ws":0,"tmp":11,"w":1},"sp":{"users":[{"id":17,"sn":"SAM"}]}}}`)
	case "v2/screen":
		io.WriteString(w, `{"status": 0, "body": {"device": []}}`)
	case "v2/summary":
		io.WriteString(w, `{"status":0,"body":[]}`)
	default:
		io.WriteString(w, `{"status":0}`)
	}
}

func (f *scalews) called() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, " ")
}

// toServer sends the requests for Withings to a test server instead.
type toServer struct{ host string }

func (t toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = "http", t.host
	return http.DefaultTransport.RoundTrip(r)
}

func rig(t *testing.T) (*scalews, *Worker) {
	t.Helper()
	f := &scalews{forms: map[string]url.Values{}, answers: map[string]http.HandlerFunc{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	w := New(&http.Client{Transport: toServer{strings.TrimPrefix(srv.URL, "http://")}})
	w.now = func() time.Time { return time.Unix(1766000000, 0) }
	return f, w
}

func payload() scaleapi.CapturePayload {
	return scaleapi.CapturePayload{ScaleID: 1, MAC: "24E42F123456", Secret: secret, Model: "WBS06", CurrentFW: 1181}
}

func run(w *Worker, ctx context.Context, p any) (any, error) {
	data, _ := json.Marshal(p)
	job := &runner.Job{}
	job.Payload = data
	return w.Handlers()[scaleapi.KindCapture](ctx, job)
}

func TestACaptureLogsInReadsAndEndsTheSession(t *testing.T) {
	f, w := rig(t)
	out, err := run(w, context.Background(), payload())
	if err != nil {
		t.Fatal(err)
	}
	res := out.(scaleapi.CaptureResult)
	if got := f.called(); got != "once session v2/screen v2/summary delete" {
		t.Fatalf("calls: %s", got)
	}
	if string(res.Users) != `[{"id":17,"sn":"SAM"}]` || string(res.Screen) != `{"status":0,"body":{"device":[]}}` ||
		string(res.Summary) != `{"status":0,"body":[]}` || !strings.Contains(string(res.Ctp), `"ngoff":3600`) ||
		!strings.Contains(string(res.Ind), `"tmp":11`) || res.CapturedAt.Unix() != 1766000000 {
		t.Fatalf("result: %+v", res)
	}
	form := f.forms["session"]
	for k, want := range map[string]string{"action": "new", "auth": "24:e4:2f:12:34:56", "hashmethod": "sha256", "currentfw": "1181", "mfgid": "0", "duration": "300", "feature_mask": "0"} {
		if form.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, form.Get(k), want)
		}
	}
	for _, q := range f.queries {
		if q.Get("appname") != "WBS06" || q.Get("appliver") != "1181" || q.Get("apppfm") != "device" {
			t.Fatalf("query: %v", q)
		}
	}
	for name, form := range f.forms {
		if strings.Contains(form.Encode(), secret) {
			t.Errorf("%s carries the secret", name)
		}
	}
	if f.forms["delete"].Get("sessionid") != sessionID || f.forms["v2/screen"].Get("action") != "getbydeviceid" || f.forms["v2/summary"].Get("action") != "getforscale" {
		t.Fatalf("forms: %v", f.forms)
	}
}

func TestTheBodyCardioIdentifiesItself(t *testing.T) {
	f, w := rig(t)
	p := payload()
	p.Model, p.CurrentFW = "WBS04", 2231
	if _, err := run(w, context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if q := f.queries[0]; q.Get("appname") != "WBS04" || q.Get("appliver") != "2231" || f.forms["session"].Get("currentfw") != "2231" {
		t.Fatalf("%v", q)
	}
}

func reply(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

func TestEveryRefusalSaysWhetherATryLaterCanHelp(t *testing.T) {
	for name, c := range map[string]struct {
		call, body, want string
		status           int
		retry            bool
	}{
		"server error":          {"once", "", "HTTP 503", 503, true},
		"too many requests":     {"once", "", "HTTP 429", 429, true},
		"forbidden":             {"once", "", "HTTP 403", 403, false},
		"busy status":           {"once", `{"status":601}`, "busy", 200, true},
		"busy api status":       {"session", `{"status":2555}`, "busy", 200, true},
		"refused":               {"session", `{"status":100,"error":"echo ` + secret + `"}`, "status 100", 200, false},
		"no status":             {"once", `{"body":{}}`, "status none", 200, false},
		"no body":               {"once", `{"status":0}`, "refused once", 200, false},
		"body not an object":    {"once", `{"status":0,"body":1}`, "refused once", 200, false},
		"not JSON":              {"once", `<html>`, "unreadable data", 200, false},
		"body of another form":  {"once", `{"status":0,"body":{"once":1}}`, "unexpected form", 200, false},
		"no challenge":          {"once", `{"status":0,"body":{}}`, "challenge", 200, false},
		"challenge too long":    {"once", `{"status":0,"body":{"once":"` + strings.Repeat("a", 32) + `"}}`, "challenge", 200, false},
		"no session":            {"session", `{"status":0,"body":{}}`, "session of Withings", 200, false},
		"session too long":      {"session", `{"status":0,"body":{"sessionid":"` + strings.Repeat("a", 32) + `"}}`, "session of Withings", 200, false},
		"oversized":             {"once", `{"status":0,"body":{"x":"` + strings.Repeat("a", maxReply) + `"}}`, "too large", 200, false},
		"redirect is not taken": {"once", "", "HTTP 302", 302, false},
	} {
		t.Run(name, func(t *testing.T) {
			f, w := rig(t)
			f.answers[c.call] = func(rw http.ResponseWriter, r *http.Request) {
				rw.Header().Set("Location", Origin+"/elsewhere")
				rw.Header().Set("Retry-After", "7")
				reply(c.status, c.body)(rw, r)
			}
			_, err := run(w, context.Background(), payload())
			if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), secret) {
				t.Fatalf("error: %v", err)
			}
			retry, after := runner.IsRetryable(err)
			// An unreadable reply is neither: the runner counts it as temporary.
			if c.want != "unreadable data" && (retry != c.retry || runner.IsPermanent(err) == c.retry) {
				t.Fatalf("retry %v permanent %v", retry, runner.IsPermanent(err))
			}
			if c.status >= 429 && c.retry && after != 7*time.Second {
				t.Fatalf("after %v", after)
			}
			if strings.Contains(f.called(), "elsewhere") || strings.Contains(f.called(), "v2/") {
				t.Fatalf("calls: %s", f.called())
			}
		})
	}
}

func TestAFailedDisplayCallKeepsThePeople(t *testing.T) {
	for name, answer := range map[string]http.HandlerFunc{
		"http error":   reply(500, ""),
		"refused":      reply(200, `{"status":1,"body":{}}`),
		"not the form": reply(200, `nonsense`),
	} {
		t.Run(name, func(t *testing.T) {
			f, w := rig(t)
			f.answers["v2/screen"] = answer
			f.answers["delete"] = reply(500, "")
			out, err := run(w, context.Background(), payload())
			if err != nil {
				t.Fatal(err)
			}
			res := out.(scaleapi.CaptureResult)
			if res.Screen != nil || res.Summary == nil || res.Users == nil {
				t.Fatalf("%+v", res)
			}
		})
	}
}

func TestAnUnusableJobMakesNoCall(t *testing.T) {
	f, w := rig(t)
	for name, change := range map[string]func(*scaleapi.CapturePayload){
		"no MAC":           func(p *scaleapi.CapturePayload) { p.MAC = "nope" },
		"no secret":        func(p *scaleapi.CapturePayload) { p.Secret = "" },
		"no firmware":      func(p *scaleapi.CapturePayload) { p.CurrentFW = 0 },
		"firmware too big": func(p *scaleapi.CapturePayload) { p.CurrentFW = 70000 },
	} {
		p := payload()
		change(&p)
		if _, err := run(w, context.Background(), p); !runner.IsPermanent(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := run(w, context.Background(), "not an object"); !runner.IsPermanent(err) || err.Error() != "unreadable job" {
		t.Errorf("unreadable: %v", err)
	}
	if f.called() != "" {
		t.Fatalf("calls: %s", f.called())
	}
}

// hang keeps a call open until the test ends.
func hang(t *testing.T, started func()) http.HandlerFunc {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	return func(_ http.ResponseWriter, r *http.Request) {
		if started != nil {
			started()
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}
}

func shorten(t *testing.T) {
	a, b := timeout, closeTimeout
	timeout, closeTimeout = 200*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { timeout, closeTimeout = a, b })
}

func TestASilentWithingsTimesOut(t *testing.T) {
	shorten(t)
	f, w := rig(t)
	f.answers["once"] = hang(t, nil)
	_, err := run(w, context.Background(), payload())
	if retry, _ := runner.IsRetryable(err); !retry || err.Error() != errUnreachable.Error() {
		t.Fatalf("%v", err)
	}
}

func TestACancelledJobIsNotAFailureAndStillEndsTheSession(t *testing.T) {
	for call, want := range map[string]string{"once": "once", "session": "once session", "v2/summary": "once session v2/screen v2/summary delete"} {
		t.Run(call, func(t *testing.T) {
			f, w := rig(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f.answers[call] = hang(t, cancel)
			if _, err := run(w, ctx, payload()); !errors.Is(err, context.Canceled) {
				t.Fatalf("%v", err)
			}
			if f.called() != want {
				t.Fatalf("calls: %s", f.called())
			}
		})
	}
}

func TestAReplyThatBreaksOffIsTemporary(t *testing.T) {
	f, w := rig(t)
	f.answers["once"] = func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Length", "100")
		io.WriteString(rw, "{")
	}
	_, err := run(w, context.Background(), payload())
	if retry, _ := runner.IsRetryable(err); !retry {
		t.Fatalf("%v", err)
	}
}

func TestOnlyWithingsCanBeReached(t *testing.T) {
	w := New(&http.Client{Transport: toServer{"127.0.0.1:1"}})
	for _, target := range []string{"http://scalews.withings.net/once", "https://example.com/once", "https://scalews.withings.net:8443/once"} {
		resp, err := w.http.Get(target)
		if err == nil {
			resp.Body.Close()
		}
		if !errors.Is(err, errOrigin) {
			t.Errorf("%s: %v", target, err)
		}
	}
}

func TestARequestThatCannotBeMadeIsReported(t *testing.T) {
	_, w := rig(t)
	//lint:ignore SA1012 the only way to make the request fail
	if _, err := w.post(nil, identity{}, "once", nil); !runner.IsPermanent(err) {
		t.Fatalf("%v", err)
	}
}

func TestTheDefaultClientVerifiesCertificatesAndRefusesPrivateAddresses(t *testing.T) {
	w := New(nil)
	guarded, ok := w.http.Transport.(originOnly).next.(*http.Transport)
	if !ok || (guarded.TLSClientConfig != nil && guarded.TLSClientConfig.InsecureSkipVerify) || guarded.DialContext == nil {
		t.Fatalf("transport: %#v", w.http.Transport)
	}
	if w.http.Timeout != 30*time.Second || w.http.CheckRedirect == nil || w.http.Jar != nil {
		t.Fatalf("client: %+v", w.http)
	}
	if New(&http.Client{}).http.Transport.(originOnly).next != http.DefaultTransport {
		t.Fatal("a client without a transport uses the default one")
	}
}

// A server that shows a certificate nobody vouches for gets nothing.
func TestAnUntrustedCertificateIsRefused(t *testing.T) {
	var reached bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	t.Cleanup(srv.Close)
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}}
	_, err := run(New(&http.Client{Transport: transport}), context.Background(), payload())
	if err == nil || err.Error() != errUnreachable.Error() || reached {
		t.Fatalf("%v (reached %v)", err, reached)
	}
}
