package frontend

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

func TestTheSleepLivePageStatesAndSocketRoute(t *testing.T) {
	fs := newScalesStack(t)
	page := func(body string) string {
		t.Helper()
		fs.fail(answering(200, body), "GET", "/users/1/pages/sleep-live")
		res := fs.get("/u/1/sleep/live")
		if res.code != http.StatusOK {
			t.Fatalf("live page: %d %s", res.code, res.body)
		}
		return res.body
	}
	contains(t, page(`{"available":false}`), "without support for Withings Sleep mats")
	contains(t, page(`{"available":true,"enabled":false}`), "Sleep mat traffic is turned off")
	contains(t, page(`{"available":true,"enabled":true,"configured":false}`), "The live stream is not configured")
	contains(t, page(`{"available":true,"enabled":true,"configured":true}`), "No Sleep mat is mapped to you")
	body := page(`{"available":true,"enabled":true,"configured":true,"mats":["Bed"]}`)
	contains(t, body, "Sleep mat live view", "experimental", "not a medical diagnosis", `id="sleep-live"`,
		`data-socket="/sleep/live-socket"`, "sleep-live.js", "Sleeper state", "Heart rate (hr2, as sent)",
		"Breathing signal (dp_norm, as sent)")

	fs.fail(answering(400, `{"code":"invalid","message":"The sleep live page is not available."}`), "GET", "/users/1/pages/sleep-live")
	res := fs.get("/u/1/sleep/live")
	if res.code != http.StatusBadRequest || !strings.Contains(res.body, "The sleep live page is not available.") {
		t.Errorf("failed page data: %d %s", res.code, res.body)
	}

	// The socket path is routed around the page body limit, but still needs an upgrade.
	if res := fs.get("/sleep/live-socket"); res.code != http.StatusUpgradeRequired {
		t.Errorf("socket without upgrade: %d %s", res.code, res.body)
	}
	// The Sleep page links to the live view.
	res = fs.get("/u/1/sleep")
	contains(t, res.body, `href="/u/1/sleep/live"`, "Live view")
}

func TestTheSleepLiveSocketIsProxiedForTheSignedInUser(t *testing.T) {
	fs := newScalesStack(t)
	base, _ := url.Parse(fs.web.URL)
	var token string
	for _, ck := range fs.c.Jar.Cookies(base) {
		if ck.Name == sessionCookie {
			token = ck.Value
		}
	}
	if token == "" {
		t.Fatal("no session cookie")
	}
	h := http.Header{"Cookie": {sessionCookie + "=" + token}, "Origin": {fs.web.URL}}
	ws, resp, err := websocket.Dial(t.Context(), fs.web.URL+sleepLiveSocketPath, &websocket.DialOptions{
		HTTPHeader: h,
		HTTPClient: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	})
	if err == nil || ws != nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("Sleep mat traffic is off: ws=%v resp=%v err=%v", ws, resp, err)
	}
	resp.Body.Close()
}
