package frontend

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// adminLogsMock stands in for the backend so these page tests do not need the log storage route.
type adminLogsMock struct {
	t      *testing.T
	role   string
	stepUp bool
	logs   http.HandlerFunc
}

func (m *adminLogsMock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case apiclient.Prefix + "/session":
		role := m.role
		if role == "" {
			role = "admin"
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":1,"username":"root","role":%q}`, role)
	case apiclient.Prefix + "/admin/step-up":
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"needed":%v}`, m.stepUp)
	case apiclient.Prefix + "/admin/logs":
		if m.logs == nil {
			http.Error(w, "unexpected logs read", http.StatusInternalServerError)
			return
		}
		m.logs(w, r)
	default:
		m.t.Errorf("unexpected backend call %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	}
}

func newAdminLogsStack(t *testing.T, mock *adminLogsMock) *httptest.Server {
	t.Helper()
	mock.t = t
	backend := httptest.NewServer(mock)
	t.Cleanup(backend.Close)
	client, err := apiclient.New(backend.URL, nil, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	f, err := NewFrontend(client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	f.DisableLimits()
	web := httptest.NewServer(f.Handler())
	t.Cleanup(web.Close)
	return web
}

func adminLogsGet(t *testing.T, web *httptest.Server, path string, signedIn bool) result {
	t.Helper()
	req, err := http.NewRequest("GET", web.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if signedIn {
		req.Header.Set("Cookie", apiclient.SessionCookie+"=test")
	}
	resp, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return result{resp.StatusCode, string(body), resp.Header}
}

func TestAdminLogsShowsNewestFirstAndEscapesMessages(t *testing.T) {
	mock := &adminLogsMock{}
	mock.logs = func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.RawQuery; got != "level=warn&source=worker%3Amail" {
			t.Errorf("internal filters = %q", got)
		}
		answering(http.StatusOK, `{
			"sources":["api","worker:mail"],
			"entries":[
				{"timestamp":"2026-07-26T14:00:00+02:00","source":"worker:mail","level":"warn","message":"Newest <script>alert(1)</script>"},
				{"timestamp":"2026-07-26T11:00:00Z","source":"worker:mail","level":"warn","message":"Older event"}
			]
		}`)(w, r)
	}
	web := newAdminLogsStack(t, mock)
	res := adminLogsGet(t, web, "/admin/logs?source=worker%3Amail&level=warn&ignored=true", true)
	if res.code != http.StatusOK {
		t.Fatalf("logs: %d %s", res.code, res.body)
	}
	for _, key := range []string{"Cache-Control", "CDN-Cache-Control", "Surrogate-Control"} {
		if got := res.header.Get(key); got != "no-store" {
			t.Errorf("%s = %q, want no-store", key, got)
		}
	}
	contains(t, res.body, `<a href="/admin/logs" class="active" aria-current="page">Logs</a>`,
		`<a href="/admin/audit">Audit log</a>`, `<option value="api">api</option>`,
		`<option value="worker:mail" selected>worker:mail</option>`, `<option value="warn" selected>Warning</option>`,
		`<td>2026-07-26T12:00:00Z</td>`, `>Apply</button>`,
		`href="/admin/logs?level=warn&amp;source=worker%3Amail">Refresh</a>`,
		`Newest &lt;script&gt;alert(1)&lt;/script&gt;`, "Older event")
	if strings.Contains(res.body, `<script>alert(1)</script>`) || strings.Index(res.body, "Newest &lt;script&gt;") > strings.Index(res.body, "Older event") {
		t.Error("logs were not escaped and shown newest first")
	}
}

func TestAdminLogsLabelsEveryLevelAndAcceptsALevelOnlyFilter(t *testing.T) {
	mock := &adminLogsMock{}
	mock.logs = func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.RawQuery; got != "level=error" {
			t.Errorf("level-only filter = %q", got)
		}
		answering(http.StatusOK, `{
			"sources":["api"],
			"entries":[
				{"timestamp":"2026-07-26T12:04:00Z","source":"api","level":"error","message":"Failure"},
				{"timestamp":"2026-07-26T12:03:00Z","source":"api","level":"info","message":"Started"},
				{"timestamp":"2026-07-26T12:02:00Z","source":"api","level":"trace","message":"Other level"}
			]
		}`)(w, r)
	}
	web := newAdminLogsStack(t, mock)
	res := adminLogsGet(t, web, "/admin/logs?level=error", true)
	if res.code != http.StatusOK {
		t.Fatalf("logs: %d %s", res.code, res.body)
	}
	contains(t, res.body, `<option value="error" selected>Error</option>`, `<td>Error</td>`, `<td>Info</td>`, `<td>trace</td>`,
		`href="/admin/logs?level=error">Refresh</a>`)
}

func TestAdminLogsDistinguishesEmptyResultsFromFailures(t *testing.T) {
	t.Run("no filters", func(t *testing.T) {
		mock := &adminLogsMock{}
		mock.logs = func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RawQuery != "" {
				t.Errorf("empty filters sent as %q", r.URL.RawQuery)
			}
			answering(http.StatusOK, `{"entries":[],"sources":[]}`)(w, r)
		}
		web := newAdminLogsStack(t, mock)
		res := adminLogsGet(t, web, "/admin/logs?source=&level=", true)
		if res.code != http.StatusOK {
			t.Fatalf("empty logs: %d %s", res.code, res.body)
		}
		contains(t, res.body, "No recent log entries.", `href="/admin/logs">Refresh</a>`)
		if strings.Contains(res.body, "No recent log entries match these filters.") {
			t.Error("unfiltered empty page says filters did not match")
		}
	})
	t.Run("no results for selected source", func(t *testing.T) {
		mock := &adminLogsMock{}
		mock.logs = answering(http.StatusOK, `{"entries":[],"sources":["api"]}`)
		web := newAdminLogsStack(t, mock)
		res := adminLogsGet(t, web, "/admin/logs?source=worker%3Amail", true)
		if res.code != http.StatusOK {
			t.Fatalf("filtered logs: %d %s", res.code, res.body)
		}
		contains(t, res.body, "No recent log entries match these filters.", `<option value="worker:mail" selected>worker:mail</option>`,
			`href="/admin/logs?source=worker%3Amail">Refresh</a>`)
	})
	t.Run("backend unavailable", func(t *testing.T) {
		mock := &adminLogsMock{logs: serverError}
		web := newAdminLogsStack(t, mock)
		res := adminLogsGet(t, web, "/admin/logs", true)
		if res.code != http.StatusServiceUnavailable || res.header.Get("Retry-After") != "5" || res.header.Get("Cache-Control") != "no-store" {
			t.Fatalf("unavailable logs: %d %v %s", res.code, res.header, res.body)
		}
		contains(t, res.body, "DexaFix is temporarily unavailable")
	})
	t.Run("second step required", func(t *testing.T) {
		mock := &adminLogsMock{stepUp: true}
		web := newAdminLogsStack(t, mock)
		res := adminLogsGet(t, web, "/admin/logs", true)
		if res.code != http.StatusSeeOther || res.header.Get("Location") != "/admin/verify" || res.header.Get("Cache-Control") != "no-store" {
			t.Fatalf("logs without second step: %d %v %s", res.code, res.header, res.body)
		}
	})
	t.Run("signed out", func(t *testing.T) {
		web := newAdminLogsStack(t, &adminLogsMock{})
		res := adminLogsGet(t, web, "/admin/logs", false)
		if res.code != http.StatusSeeOther || res.header.Get("Location") != "/" {
			t.Fatalf("logs signed out: %d %v %s", res.code, res.header, res.body)
		}
	})
	t.Run("not an administrator", func(t *testing.T) {
		web := newAdminLogsStack(t, &adminLogsMock{role: "user"})
		res := adminLogsGet(t, web, "/admin/logs", true)
		if res.code != http.StatusNotFound {
			t.Fatalf("logs as ordinary user: %d %v %s", res.code, res.header, res.body)
		}
	})
}
