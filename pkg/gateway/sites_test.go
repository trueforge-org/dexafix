package gateway

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func tagFrame(tag string) func(time.Time, int, bool) []byte {
	return func(_ time.Time, status int, closeConn bool) []byte {
		c := "keep-alive"
		if closeConn {
			c = "close"
		}
		return []byte(fmt.Sprintf("HTTP/1.1 %d X\r\nX-Site: %s\r\nContent-Length: 0\r\nConnection: %s\r\n\r\n", status, tag, c))
	}
}

func tagReply(tag, body string) Reply {
	return Reply{Raw: []byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: keep-alive\r\n\r\n%s", len(body), body))}
}

func tagHandler(tag string) func(*Request) Reply {
	return func(r *Request) Reply {
		return tagReply(tag, fmt.Sprintf("%s|%s|%s|%s|%s|%s", tag, r.Method, r.URL.Path, r.Body, r.Host, r.ClientAddr))
	}
}

func lengthHandler(tag string) func(*Request) Reply {
	return func(r *Request) Reply {
		return tagReply(tag, fmt.Sprintf("%s|len=%d|%s", tag, len(r.Body), r.URL.Path))
	}
}

func namedSite(tag string, extra func(*Site)) Site {
	s := Site{
		Match: func(method, path string) bool {
			return method == http.MethodPost && (path == "/once" || path == "/session" || strings.HasPrefix(path, "/v2/"))
		},
		Handle:     tagHandler(tag),
		PlainFrame: tagFrame(tag),
	}
	if extra != nil {
		extra(&s)
	}
	return s
}

func newSitesGateway(t *testing.T, o Options, sites ...Site) *Gateway {
	t.Helper()
	if o.Match == nil {
		o.Match = match
	}
	if o.Handle == nil {
		o.Handle = echo
	}
	if o.PlainFrame == nil {
		o.PlainFrame = plainFrame
	}
	o.Sites = sites
	g := New(o)
	t.Cleanup(g.Close)
	return g
}

func sitePost(path, body, host string) string {
	return fmt.Sprintf("POST %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\nContent-Length: %d\r\n\r\n%s", path, host, len(body), body)
}

func TestANamedSiteIsSelectedByHostBeforeTheDefaultSite(t *testing.T) {
	g := newSitesGateway(t, Options{}, namedSite("B", nil))
	g.Apply(Settings{Enabled: true, Sites: []SiteSettings{{Enabled: true, Host: "Device.Test:443"}}})
	addr := listen(t, g, false)
	for _, host := range []string{"device.test", "DEVICE.TEST:80", "device.test:443"} {
		got := send(t, addr, sitePost("/once", "a=1", host))
		if !strings.HasPrefix(got, "HTTP/1.1 200 OK") || !strings.Contains(got, "B|POST|/once|a=1|") {
			t.Errorf("Host %q: %q", host, got)
		}
	}
	// The default site keeps answering every host no named site claims.
	for _, host := range []string{"scale.test", "else.test"} {
		got := send(t, addr, sitePost("/once", "a=1", host))
		if !strings.HasPrefix(got, "HTTP/1.1 200 OK") || !strings.Contains(got, "POST|a=1|") || strings.Contains(got, "B|") {
			t.Errorf("Host %q went to the wrong site: %q", host, got)
		}
	}
}

func TestSitesWithOverlappingPathsAreDispatchedByHost(t *testing.T) {
	both := func(method, path string) bool {
		return method == http.MethodPost && (path == "/once" || path == "/session" || strings.HasPrefix(path, "/v2/"))
	}
	g := newSitesGateway(t, Options{Match: both, Handle: tagHandler("SCALE")}, namedSite("B", nil))
	g.Apply(Settings{Enabled: true, Sites: []SiteSettings{{Enabled: true, Host: "device.test"}}})
	addr := listen(t, g, false)
	for _, path := range []string{"/once", "/session", "/v2/measure", "/v2/activity"} {
		for host, tag := range map[string]string{"scale.test": "SCALE", "device.test": "B"} {
			got := send(t, addr, sitePost(path, "x=1", host))
			if !strings.HasPrefix(got, "HTTP/1.1 200 OK") || !strings.Contains(got, tag+"|POST|"+path+"|x=1|") {
				t.Errorf("%s %s: %q", host, path, got)
			}
		}
	}
}

func TestADisabledOrUnmatchedNamedSiteDoesNotFallThroughToTheDefault(t *testing.T) {
	g := newSitesGateway(t, Options{}, namedSite("B", nil))
	g.Apply(Settings{Enabled: true, Sites: []SiteSettings{{Enabled: false, Host: "device.test"}}})
	addr := listen(t, g, false)
	got := send(t, addr, sitePost("/once", "", "device.test"))
	if !strings.HasPrefix(got, "HTTP/1.1 404") || !strings.Contains(got, "X-Site: B") || !strings.Contains(got, "Connection: close") {
		t.Fatalf("disabled named site: %q", got)
	}
	if got := send(t, addr, sitePost("/once", "", "scale.test")); !strings.Contains(got, "200 OK") {
		t.Fatalf("default site still works: %q", got)
	}
	g.Apply(Settings{Enabled: true, Sites: []SiteSettings{{Enabled: true, Host: "device.test"}}})
	got = send(t, addr, "GET /none HTTP/1.1\r\nHost: device.test\r\nConnection: close\r\n\r\n")
	if !strings.HasPrefix(got, "HTTP/1.1 404") || !strings.Contains(got, "X-Site: B") {
		t.Fatalf("unmatched named path: %q", got)
	}
	// The sites have their own enabled switches: the default can be off while a named site is on.
	g.Apply(Settings{Enabled: false, Sites: []SiteSettings{{Enabled: true, Host: "device.test"}}})
	if got := send(t, addr, sitePost("/once", "", "scale.test")); !strings.HasPrefix(got, "HTTP/1.1 404") || !strings.Contains(got, "Connection: close") || strings.Contains(got, "X-Site: B") {
		t.Fatalf("default off: %q", got)
	}
	if got := send(t, addr, sitePost("/once", "", "device.test")); !strings.Contains(got, "200 OK") || !strings.Contains(got, "B|POST|/once|") {
		t.Fatalf("named on: %q", got)
	}
}

func TestTheDefaultSiteHostRuleAndHostConflictsAreResolvedDeterministically(t *testing.T) {
	g := newSitesGateway(t, Options{}, namedSite("B", nil), namedSite("SECOND", nil))
	g.Apply(Settings{Enabled: true, Host: "Scale.Test:8080", Sites: []SiteSettings{
		{Enabled: true, Host: "device.test"},
		{Enabled: true, Host: "second.test"},
	}})
	addr := listen(t, g, false)
	cases := []struct{ host, tag, want string }{
		{"scale.test", "POST|", "200"},
		{"SCALE.test:80", "POST|", "200"},
		{"device.test", "B|", "200"},
		{"DEVICE.TEST:443", "B|", "200"},
		{"second.test", "SECOND|", "200"},
		{"else.test", "", "403"},
	}
	for _, tc := range cases {
		got := send(t, addr, sitePost("/once", "", tc.host))
		if !strings.HasPrefix(got, "HTTP/1.1 "+tc.want) || (tc.tag != "" && !strings.Contains(got, tc.tag)) {
			t.Errorf("Host %q: %q", tc.host, got)
		}
		if tc.want == "403" && (strings.Contains(got, "X-Site:") || !strings.Contains(got, "Connection: close")) {
			t.Errorf("default 403 framing: %q", got)
		}
	}
	// A named site that claims the default's configured host is skipped: the default keeps it.
	g.Apply(Settings{Enabled: true, Host: "shared.test", Sites: []SiteSettings{
		{Enabled: true, Host: "SHARED.TEST:80"},
		{Enabled: true, Host: "shared.test"},
	}})
	if got := send(t, addr, sitePost("/once", "", "shared.test")); !strings.Contains(got, "200 OK") || !strings.Contains(got, "POST|") || strings.Contains(got, "B") {
		t.Errorf("default host hijacked: %q", got)
	}
	// Two named sites with the same host: the first in Options.Sites wins.
	g.Apply(Settings{Enabled: true, Sites: []SiteSettings{
		{Enabled: true, Host: "same.test"},
		{Enabled: true, Host: "SAME.TEST:8080"},
	}})
	if got := send(t, addr, sitePost("/once", "", "same.test")); !strings.Contains(got, "B|") || strings.Contains(got, "SECOND|") {
		t.Errorf("first named site does not win: %q", got)
	}
	// A named site with an empty host is never selected; the default wildcard answers.
	g.Apply(Settings{Enabled: true, Sites: []SiteSettings{
		{Enabled: true, Host: ""},
		{Enabled: true, Host: "second.test"},
	}})
	if got := send(t, addr, sitePost("/once", "", "whatever.test")); !strings.Contains(got, "POST|") {
		t.Errorf("empty host named site answered: %q", got)
	}
	if got := send(t, addr, sitePost("/once", "", "second.test")); !strings.Contains(got, "SECOND|") {
		t.Errorf("second named site: %q", got)
	}
	// Settings with fewer entries than Options.Sites simply leave the extra sites off.
	g.Apply(Settings{Enabled: true, Sites: []SiteSettings{{Enabled: true, Host: "device.test"}}})
	if got := send(t, addr, sitePost("/once", "", "device.test")); !strings.Contains(got, "B|") {
		t.Errorf("first named site: %q", got)
	}
	if got := send(t, addr, sitePost("/once", "", "second.test")); !strings.Contains(got, "POST|") {
		t.Errorf("missing site entry answered: %q", got)
	}
}

func TestANamedSiteDoesNotStealADeviceHost(t *testing.T) {
	g := newSitesGateway(t, Options{}, namedSite("B", nil))
	g.Apply(Settings{Enabled: true, Host: "scale.test", Hosts: []string{"wbs13.example.com"}, Sites: []SiteSettings{{Enabled: true, Host: "WBS13.Example.com:443"}}})
	addr := listen(t, g, false)
	if got := send(t, addr, sitePost("/once", "a=1", "wbs13.example.com")); !strings.HasPrefix(got, "HTTP/1.1 200 OK") || !strings.Contains(got, "POST|") || strings.Contains(got, "B|") {
		t.Fatalf("device host went to the named site: %q", got)
	}
	if got := send(t, addr, sitePost("/once", "a=1", "scale.test")); !strings.Contains(got, "POST|") {
		t.Fatalf("default host: %q", got)
	}
	// A named site on a host that is not a device host is still selected.
	g.Apply(Settings{Enabled: true, Host: "scale.test", Hosts: []string{"wbs13.example.com"}, Sites: []SiteSettings{{Enabled: true, Host: "mat.test"}}})
	if got := send(t, addr, sitePost("/once", "a=1", "mat.test")); !strings.Contains(got, "B|") {
		t.Fatalf("named site on its own host: %q", got)
	}
	// The rule holds with no default Host too: the device host still belongs to the default site.
	g.Apply(Settings{Enabled: true, Hosts: []string{"wbs13.example.com"}, Sites: []SiteSettings{{Enabled: true, Host: "wbs13.example.com"}}})
	if got := send(t, addr, sitePost("/once", "a=1", "wbs13.example.com")); !strings.Contains(got, "POST|") || strings.Contains(got, "B|") {
		t.Fatalf("device host without Host went to the named site: %q", got)
	}
}

func TestSelectSiteHandlesMissingSettingsAndHosts(t *testing.T) {
	g := newSitesGateway(t, Options{}, namedSite("B", nil))
	if g.selectSite(nil, "device.test") != 0 {
		t.Fatal("nil settings selected a named site")
	}
	s := &Settings{Enabled: true, Sites: []SiteSettings{{Enabled: true, Host: "device.test"}}}
	if g.selectSite(s, "") != 0 || g.selectSite(s, "device.test") != 1 {
		t.Fatal("host selection is wrong")
	}
	g2 := newSitesGateway(t, Options{}, namedSite("A", nil), namedSite("B", nil))
	s2 := &Settings{Enabled: true, Sites: []SiteSettings{{Enabled: true, Host: "a.test"}}}
	if g2.selectSite(s2, "a.test") != 1 || g2.selectSite(s2, "b.test") != 0 {
		t.Fatal("a site without settings was selected")
	}
	s3 := &Settings{Enabled: true, Host: "same.test", Sites: []SiteSettings{{Enabled: true, Host: "same.test"}}}
	if g.selectSite(s3, "same.test") != 0 {
		t.Fatal("default host hijacked")
	}
}

func TestNamedSitePlainRepliesUseItsFramingAndKeepLiveConnections(t *testing.T) {
	g := newSitesGateway(t, Options{}, namedSite("B", nil))
	g.Apply(Settings{Enabled: true, Sites: []SiteSettings{{Enabled: true, Host: "device.test"}}})
	addr := listen(t, g, false)
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	br := bufio.NewReader(c)
	// An unmatched GET has no body, so the 404 keeps the connection, in the named site's framing.
	if _, err := io.WriteString(c, "GET /none HTTP/1.1\r\nHost: device.test\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != 404 || resp.Header.Get("X-Site") != "B" {
		t.Fatalf("404 framing: %v %+v", err, resp)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	// A keep-alive reply from the named handler keeps the connection too.
	if _, err := io.WriteString(c, "POST /once HTTP/1.1\r\nHost: device.test\r\nContent-Length: 1\r\n\r\nz"); err != nil {
		t.Fatal(err)
	}
	resp, err = http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(body), "B|POST|/once|z|") {
		t.Fatalf("keep-alive reply: %+v %q", resp, body)
	}
	if _, err := io.WriteString(c, "POST /once HTTP/1.1\r\nHost: device.test\r\nConnection: close\r\nContent-Length: 0\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	rest, _ := io.ReadAll(br)
	if !strings.Contains(string(rest), "B|POST|/once|") {
		t.Fatalf("close request: %q", rest)
	}
	// 400 from a head with too many fields uses the named site's framing.
	tooMany := "POST /once HTTP/1.1\r\nHost: device.test\r\nConnection: close\r\nContent-Length: 0\r\n" + strings.Repeat("X-F: 1\r\n", maxHeaders) + "\r\n"
	if got := send(t, addr, tooMany); !strings.HasPrefix(got, "HTTP/1.1 400") || !strings.Contains(got, "X-Site: B") || !strings.Contains(got, "Connection: close") {
		t.Fatalf("named 400 fields: %q", got)
	}
	// 400 from a body cut short uses the named site's framing too.
	cut, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer cut.Close()
	if _, err := io.WriteString(cut, "POST /once HTTP/1.1\r\nHost: device.test\r\nContent-Length: 10\r\n\r\nabc"); err != nil {
		t.Fatal(err)
	}
	_ = cut.(*net.TCPConn).CloseWrite()
	short, _ := io.ReadAll(cut)
	if !strings.HasPrefix(string(short), "HTTP/1.1 400") || !strings.Contains(string(short), "X-Site: B") {
		t.Fatalf("named short body: %q", short)
	}
}

func TestASiteWithoutPlainFrameOrLimitsUsesTheDefaults(t *testing.T) {
	site := Site{
		Match:  func(method, path string) bool { return method == http.MethodPost && path == "/once" },
		Handle: lengthHandler("BARE"),
	}
	g := newSitesGateway(t, Options{}, site)
	g.Apply(Settings{Enabled: true, Sites: []SiteSettings{{Enabled: true, Host: "bare.test"}}})
	addr := listen(t, g, false)
	got := send(t, addr, sitePost("/other", "", "bare.test"))
	if !strings.HasPrefix(got, "HTTP/1.1 404 X") || strings.Contains(got, "X-Site:") {
		t.Fatalf("fallback framing: %q", got)
	}
	if got := send(t, addr, sitePost("/once", "a", "bare.test")); !strings.Contains(got, "BARE|len=1|/once") {
		t.Fatalf("named reply: %q", got)
	}
	if got := send(t, addr, sitePost("/once", strings.Repeat("a", MaxBody), "bare.test")); !strings.Contains(got, "200 OK") {
		t.Fatalf("at MaxBody: %.80q", got)
	}
	if got := send(t, addr, sitePost("/once", strings.Repeat("a", MaxBody+1), "bare.test")); !strings.HasPrefix(got, "HTTP/1.1 413") || !strings.Contains(got, "Connection: close") {
		t.Fatalf("over MaxBody: %.80q", got)
	}
}

func TestTheDefaultSiteBodyCapCanDependOnThePath(t *testing.T) {
	g := newSitesGateway(t, Options{BodyCap: func(method, path string) int {
		if method == http.MethodPost && path == "/once" {
			return 4
		}
		return MaxBody
	}})
	g.Apply(on)
	addr := listen(t, g, false)
	if got := send(t, addr, post("/once", "abcd", "")); !strings.Contains(got, "200 OK") {
		t.Fatalf("at the cap: %.80q", got)
	}
	if got := send(t, addr, post("/once", "abcde", "")); !strings.HasPrefix(got, "HTTP/1.1 413") || !strings.Contains(got, "Connection: close") {
		t.Fatalf("over the cap: %.80q", got)
	}
}

func TestTheHeadLimitBeforeSettingsUsesTheDefaultFraming(t *testing.T) {
	g := newSitesGateway(t, Options{}, namedSite("B", nil))
	addr := listen(t, g, false)
	tooMany := "POST /once HTTP/1.1\r\nHost: device.test\r\nConnection: close\r\nContent-Length: 0\r\n" + strings.Repeat("X-F: 1\r\n", maxHeaders) + "\r\n"
	if got := send(t, addr, tooMany); !strings.HasPrefix(got, "HTTP/1.1 400") || !strings.Contains(got, "Connection: close") || strings.Contains(got, "X-Site: B") {
		t.Fatalf("400 before settings: %q", got)
	}
	if got := send(t, addr, sitePost("/once", "", "device.test")); !strings.HasPrefix(got, "HTTP/1.1 503") || strings.Contains(got, "X-Site: B") {
		t.Fatalf("503 before settings: %q", got)
	}
}

func TestANamedSiteBodyCapCanDependOnThePath(t *testing.T) {
	site := namedSite("B", func(s *Site) {
		s.Handle = lengthHandler("B")
		s.BodyCap = func(method, path string) int {
			if method != http.MethodPost {
				return 1
			}
			switch path {
			case "/once":
				return 8
			case "/v2/measure":
				return 16
			}
			return MaxBody
		}
	})
	g := newSitesGateway(t, Options{}, site)
	g.Apply(Settings{Enabled: true, Sites: []SiteSettings{{Enabled: true, Host: "device.test"}}})
	addr := listen(t, g, false)
	if got := send(t, addr, sitePost("/once", strings.Repeat("a", 8), "device.test")); !strings.Contains(got, "200 OK") || !strings.Contains(got, "B|len=8|/once") {
		t.Errorf("at the cap: %.80q", got)
	}
	if got := send(t, addr, sitePost("/once", strings.Repeat("a", 9), "device.test")); !strings.HasPrefix(got, "HTTP/1.1 413") || !strings.Contains(got, "X-Site: B") {
		t.Errorf("over the cap: %.80q", got)
	}
	if got := send(t, addr, sitePost("/v2/measure", strings.Repeat("a", 16), "device.test")); !strings.Contains(got, "200 OK") {
		t.Errorf("path cap accept: %.80q", got)
	}
	if got := send(t, addr, sitePost("/v2/measure", strings.Repeat("a", 17), "device.test")); !strings.HasPrefix(got, "HTTP/1.1 413") || !strings.Contains(got, "X-Site: B") {
		t.Errorf("path cap refuse: %.80q", got)
	}
	if got := send(t, addr, sitePost("/session", strings.Repeat("a", 100), "device.test")); !strings.Contains(got, "200 OK") {
		t.Errorf("default path cap: %.80q", got)
	}
	// Declared Content-Length over the cap is refused before any of the body is read.
	head, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer head.Close()
	_ = head.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(head, "POST /once HTTP/1.1\r\nHost: device.test\r\nConnection: close\r\nContent-Length: 9\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	early, err := io.ReadAll(head)
	if err != nil || !strings.HasPrefix(string(early), "HTTP/1.1 413") || !strings.Contains(string(early), "X-Site: B") {
		t.Fatalf("declared over cap: %v %q", err, early)
	}
	chunk := func(path string, n int, terminated bool) string {
		s := fmt.Sprintf("POST %s HTTP/1.1\r\nHost: device.test\r\nConnection: close\r\nTransfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n", path, n, strings.Repeat("c", n))
		if terminated {
			s += "0\r\n\r\n"
		}
		return s
	}
	if got := send(t, addr, chunk("/once", 8, true)); !strings.Contains(got, "200 OK") || !strings.Contains(got, "B|len=8|/once") {
		t.Errorf("chunked at cap: %q", got)
	}
	if got := send(t, addr, chunk("/once", 9, true)); !strings.HasPrefix(got, "HTTP/1.1 413") || !strings.Contains(got, "X-Site: B") {
		t.Errorf("chunked over cap: %q", got)
	}
	// A chunked body stops being read at the cap: no terminating chunk is needed for a 413.
	stop, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer stop.Close()
	_ = stop.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(stop, chunk("/once", 9, false)); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(stop)
	if err != nil || !strings.HasPrefix(string(got), "HTTP/1.1 413") || !strings.Contains(string(got), "X-Site: B") {
		t.Fatalf("chunked stops at cap: %v %q", err, got)
	}
}

func TestLargeBodiesShareABoundAndAnswer503AboveIt(t *testing.T) {
	site := namedSite("B", func(s *Site) {
		s.Handle = lengthHandler("B")
		s.BodyCap = func(string, string) int { return 512 * 1024 }
	})
	g := newSitesGateway(t, Options{MaxLargeBodies: 1}, site)
	g.Apply(Settings{Enabled: true, Sites: []SiteSettings{{Enabled: true, Host: "device.test"}}})
	addr := listen(t, g, false)
	first, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	_ = first.SetDeadline(time.Now().Add(5 * time.Second))
	big := MaxBody + 1
	if _, err := io.WriteString(first, fmt.Sprintf("POST /once HTTP/1.1\r\nHost: device.test\r\nConnection: close\r\nContent-Length: %d\r\n\r\n", big)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(g.large) == 1 })
	// A second large body is refused before its body is read, in the named site's framing.
	second, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	_ = second.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(second, fmt.Sprintf("POST /once HTTP/1.1\r\nHost: device.test\r\nConnection: close\r\nContent-Length: %d\r\n\r\n", big)); err != nil {
		t.Fatal(err)
	}
	refused, err := io.ReadAll(second)
	second.Close()
	if err != nil || !strings.HasPrefix(string(refused), "HTTP/1.1 503") || !strings.Contains(string(refused), "X-Site: B") || !strings.Contains(string(refused), "Connection: close") {
		t.Fatalf("over the bound: %v %q", err, refused)
	}
	// A chunked body can be large too, and counts against the same bound.
	chunked, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	_ = chunked.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(chunked, "POST /once HTTP/1.1\r\nHost: device.test\r\nConnection: close\r\nTransfer-Encoding: chunked\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	refused, err = io.ReadAll(chunked)
	chunked.Close()
	if err != nil || !strings.HasPrefix(string(refused), "HTTP/1.1 503") || !strings.Contains(string(refused), "X-Site: B") {
		t.Fatalf("chunked over the bound: %v %q", err, refused)
	}
	// Bodies within MaxBody, and requests to the default site, do not take a large-body slot.
	if got := send(t, addr, sitePost("/once", "small", "device.test")); !strings.Contains(got, "200 OK") || !strings.Contains(got, "B|len=5|/once") {
		t.Fatalf("small named body: %q", got)
	}
	if got := send(t, addr, sitePost("/once", "small", "scale.test")); !strings.Contains(got, "200 OK") {
		t.Fatalf("default body while bound is held: %q", got)
	}
	if _, err := io.WriteString(first, strings.Repeat("x", big)); err != nil {
		t.Fatal(err)
	}
	done, err := io.ReadAll(first)
	if err != nil || !strings.Contains(string(done), "200 OK") || !strings.Contains(string(done), fmt.Sprintf("B|len=%d|/once", big)) {
		t.Fatalf("first large body: %v %q", err, done)
	}
	waitFor(t, func() bool { return len(g.large) == 0 })
	if got := send(t, addr, sitePost("/once", strings.Repeat("y", big), "device.test")); !strings.Contains(got, "200 OK") {
		t.Fatalf("slot not released: %q", got)
	}
}

func TestEachSiteHasItsOwnRequestRate(t *testing.T) {
	fast := namedSite("FIRST", func(s *Site) {
		s.Rate = 1000
		s.Burst = 100
	})
	slow := namedSite("SECOND", func(s *Site) {
		s.Rate = 0.001
		s.Burst = 1
	})
	g := newSitesGateway(t, Options{Rate: 0.001, Burst: 1}, fast, slow)
	g.Apply(Settings{Enabled: true, Sites: []SiteSettings{
		{Enabled: true, Host: "fast.test"},
		{Enabled: true, Host: "slow.test"},
	}})
	addr := listen(t, g, false)
	for i := 0; i < 3; i++ {
		if got := send(t, addr, sitePost("/once", "", "fast.test")); !strings.Contains(got, "200 OK") {
			t.Fatalf("fast site request %d: %q", i, got)
		}
	}
	if got := send(t, addr, sitePost("/once", "", "slow.test")); !strings.Contains(got, "200 OK") {
		t.Fatalf("slow site first: %q", got)
	}
	if got := send(t, addr, sitePost("/once", "", "slow.test")); !strings.HasPrefix(got, "HTTP/1.1 429") || !strings.Contains(got, "X-Site: SECOND") {
		t.Fatalf("slow site limited with its framing: %q", got)
	}
	if got := send(t, addr, sitePost("/once", "", "scale.test")); !strings.Contains(got, "200 OK") {
		t.Fatalf("default site first: %q", got)
	}
	if got := send(t, addr, sitePost("/once", "", "scale.test")); !strings.HasPrefix(got, "HTTP/1.1 429") || strings.Contains(got, "X-Site:") {
		t.Fatalf("default site limited with its framing: %q", got)
	}
	if got := send(t, addr, sitePost("/once", "", "fast.test")); !strings.Contains(got, "200 OK") {
		t.Fatalf("fast site after other budgets: %q", got)
	}
}

type siteObservation struct {
	path   string
	body   string
	status int
}

func TestObservationHooksBelongToTheSiteThatMatched(t *testing.T) {
	gotNamed := make(chan siteObservation, 4)
	gotDefault := make(chan siteObservation, 4)
	site := namedSite("B", func(s *Site) {
		s.Handle = lengthHandler("B")
		s.BodyCap = func(_, path string) int {
			if path == "/small" {
				return 10
			}
			return MaxBody + 10
		}
		s.UnmatchedWanted = func(*http.Request) bool { return true }
		s.ObserveUnmatched = func(r *Request, status int) {
			gotNamed <- siteObservation{r.URL.Path, string(r.Body), status}
		}
	})
	g := newSitesGateway(t, Options{
		MaxLargeBodies:   1,
		UnmatchedWanted:  func(*http.Request) bool { return true },
		ObserveUnmatched: func(r *Request, status int) { gotDefault <- siteObservation{r.URL.Path, string(r.Body), status} },
	}, site)
	g.Apply(Settings{Enabled: true, Sites: []SiteSettings{{Enabled: true, Host: "device.test"}}})
	addr := listen(t, g, false)
	if got := send(t, addr, sitePost("/other", "action=probe", "device.test")); !strings.HasPrefix(got, "HTTP/1.1 404") || !strings.Contains(got, "X-Site: B") {
		t.Fatalf("named unmatched: %q", got)
	}
	select {
	case o := <-gotNamed:
		if o.path != "/other" || o.body != "action=probe" || o.status != http.StatusNotFound {
			t.Fatalf("named observed %+v", o)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("named unmatched was not observed")
	}
	select {
	case o := <-gotDefault:
		t.Fatalf("default observed a named request: %+v", o)
	default:
	}
	if got := send(t, addr, sitePost("/other", "action=scale", "scale.test")); !strings.HasPrefix(got, "HTTP/1.1 404") {
		t.Fatalf("default unmatched: %q", got)
	}
	select {
	case o := <-gotDefault:
		if o.path != "/other" || o.body != "action=scale" {
			t.Fatalf("default observed %+v", o)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("default unmatched was not observed")
	}
	// Over the named site's own cap: still a 404, but not observed.
	if got := send(t, addr, sitePost("/small", strings.Repeat("x", 11), "device.test")); !strings.HasPrefix(got, "HTTP/1.1 404") || !strings.Contains(got, "X-Site: B") {
		t.Fatalf("named unmatched over cap: %q", got)
	}
	select {
	case o := <-gotNamed:
		t.Fatalf("observed over cap: %+v", o)
	default:
	}
	// An unmatched large body takes a slot when free and is observed.
	big := strings.Repeat("b", MaxBody+5)
	if got := send(t, addr, sitePost("/other", big, "device.test")); !strings.HasPrefix(got, "HTTP/1.1 404") {
		t.Fatalf("named unmatched large: %q", got)
	}
	select {
	case o := <-gotNamed:
		if len(o.body) != len(big) {
			t.Fatalf("observed %d body bytes", len(o.body))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("large unmatched was not observed")
	}
	waitFor(t, func() bool { return len(g.large) == 0 })
	// While the slot is held, an unmatched large body stays a 404 and is not observed.
	hold, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	_ = hold.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(hold, fmt.Sprintf("POST /once HTTP/1.1\r\nHost: device.test\r\nConnection: close\r\nContent-Length: %d\r\n\r\n", MaxBody+1)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(g.large) == 1 })
	if got := send(t, addr, sitePost("/other", strings.Repeat("c", MaxBody+5), "device.test")); !strings.HasPrefix(got, "HTTP/1.1 404") || !strings.Contains(got, "X-Site: B") {
		t.Fatalf("unmatched while bound held: %q", got)
	}
	select {
	case o := <-gotNamed:
		t.Fatalf("observed while no slot: %+v", o)
	default:
	}
	hold.Close()
	waitFor(t, func() bool { return len(g.large) == 0 })
}

func TestAnUnreadableNamedUnmatchedBodyLeavesThe404Alone(t *testing.T) {
	observed := false
	site := namedSite("B", func(s *Site) {
		s.UnmatchedWanted = func(*http.Request) bool { return true }
		s.ObserveUnmatched = func(*Request, int) { observed = true }
	})
	g := newSitesGateway(t, Options{}, site)
	req, _ := http.NewRequest(http.MethodPost, "http://x/other", failingReader{})
	st := &g.sites[1]
	rep := g.unmatched(req, st, "127.0.0.1", false, true, MaxBody)
	if !strings.HasPrefix(string(rep.Raw), "HTTP/1.1 404") || !rep.Close || observed {
		t.Fatalf("got %q, close %v, observed %v", rep.Raw, rep.Close, observed)
	}
	if !strings.Contains(string(rep.Raw), "X-Site: B") {
		t.Fatalf("named framing: %q", rep.Raw)
	}
}
