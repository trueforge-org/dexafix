package mainbackend

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/trueforge-org/dexafix/pkg/frontend"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

type countingSleepers struct {
	matstore.Registry
	n atomic.Int32
}

func (c *countingSleepers) Sleepers(ctx context.Context, id int64) ([]matstore.Sleeper, error) {
	c.n.Add(1)
	return c.Registry.Sleepers(ctx, id)
}

type sleepersNotFound struct{ matstore.Registry }

func (sleepersNotFound) Sleepers(context.Context, int64) ([]matstore.Sleeper, error) {
	return nil, matstore.ErrNotFound
}

func newSleepersNotFound(t *testing.T) (*Backend, *http.Cookie, int64) {
	t.Helper()
	s := newLiveSite(t, false)
	aliceID, alice := s.g.signUp("alice")
	s.addMat(aliceID, "001122AABBCC", "Bed")
	s.g.b.yow.mats.Registry = sleepersNotFound{s.mats}
	return s.g.b, alice, aliceID
}

type liveSite struct {
	t      *testing.T
	g      *rig
	mats   *matstore.SQL
	api    *httptest.Server
	web    *httptest.Server
	f      *frontend.Frontend
	client *apiclient.Client
}

func newLiveSite(t *testing.T, socketHandler bool) *liveSite {
	t.Helper()
	g, mats := newSleepRig(t)
	ctx := context.Background()
	for key, value := range map[string]string{
		settingWSM02Enabled:    valueEnabled,
		settingWSM02Host:       "mat.example",
		settingWSM02LiveTarget: "203.0.113.9:8446",
	} {
		if err := g.st.PutSetting(ctx, key, value); err != nil {
			t.Fatal(err)
		}
	}
	api := httptest.NewServer(g.b.InternalHandler())
	t.Cleanup(api.Close)
	c, err := apiclient.New(api.URL, nil, rigSecret)
	if err != nil {
		t.Fatal(err)
	}
	f, err := frontend.NewFrontend(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	f.DisableLimits()
	if err := f.RefreshConfig(ctx); err != nil {
		t.Fatal(err)
	}
	if socketHandler {
		f.SetSocketHandler(g.b.InternalHandler())
	}
	web := httptest.NewServer(f.Handler())
	t.Cleanup(web.Close)
	return &liveSite{t: t, g: g, mats: mats, api: api, web: web, f: f, client: c}
}

func (s *liveSite) addMat(owner int64, mac, label string, members ...int64) models.SharedDevice {
	s.t.Helper()
	ctx := context.Background()
	dev, err := s.g.st.CreateSharedDevice(ctx, models.SharedDevice{
		Kind: matbackend.DeviceKind, Label: label, TimeZone: "UTC", Enabled: true,
	})
	if err != nil {
		s.t.Fatal(err)
	}
	h, err := s.g.st.CreateHousehold(ctx, models.Household{Name: label + " home", CreatedBy: owner}, owner)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, uid := range members {
		if err := s.g.st.InviteHouseholdMember(ctx, owner, models.HouseholdMember{
			HouseholdID: h.ID, UserID: uid, State: models.HouseholdMemberActive,
		}); err != nil {
			s.t.Fatal(err)
		}
	}
	if err := s.g.st.BindSharedDevice(ctx, dev.ID, h.ID); err != nil {
		s.t.Fatal(err)
	}
	if err := s.mats.AddDevice(ctx, matstore.Device{DeviceID: dev.ID, MAC: mac, Secret: "secret-" + mac}, time.Now().Add(-48*time.Hour)); err != nil {
		s.t.Fatal(err)
	}
	if err := s.mats.SetSleeper(ctx, dev.ID, owner, time.Now().Add(-time.Hour)); err != nil {
		s.t.Fatal(err)
	}
	return dev
}

func (s *liveSite) dial(cookie string, headers ...string) (*websocket.Conn, *http.Response, error) {
	h := http.Header{}
	if cookie != "" {
		h.Set("Cookie", sessionCookie+"="+cookie)
	}
	h.Set("Origin", s.web.URL)
	for i := 0; i+1 < len(headers); i += 2 {
		h.Set(headers[i], headers[i+1])
	}
	return websocket.Dial(context.Background(), s.web.URL+"/sleep/live-socket", &websocket.DialOptions{HTTPHeader: h, HTTPClient: noRedirectClient()})
}

func (s *liveSite) dialInternal(cookie, userID string, extra map[string]string) (*websocket.Conn, *http.Response, error) {
	h := http.Header{}
	h.Set(apiclient.HeaderService, rigSecret)
	if cookie != "" {
		h.Set(apiclient.HeaderCookie, sessionCookie+"="+cookie)
	}
	h.Set(apiclient.HeaderHost, "dexa.example")
	h.Set("Origin", "http://dexa.example")
	for k, v := range extra {
		if v == "" {
			h.Del(k)
		} else {
			h.Set(k, v)
		}
	}
	url := s.api.URL + apiclient.Prefix + "/users/" + userID + "/sleep/live/socket"
	return websocket.Dial(context.Background(), url, &websocket.DialOptions{HTTPHeader: h, HTTPClient: noRedirectClient()})
}

func readLive(t *testing.T, ws *websocket.Conn) (apiclient.SleepLiveMessage, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	typ, raw, err := ws.Read(ctx)
	if err != nil {
		t.Fatalf("reading live message: %v", err)
	}
	if typ != websocket.MessageText {
		t.Fatalf("message type %v", typ)
	}
	var m apiclient.SleepLiveMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("live message is not JSON: %v: %s", err, raw)
	}
	return m, string(raw)
}

func closeStatus(t *testing.T, ws *websocket.Conn) websocket.StatusCode {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		_, _, err := ws.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				t.Fatal("the live socket did not close in time")
			}
			return websocket.CloseStatus(err)
		}
	}
}

func liveFrame(mat string, inBed bool, hr2, dp int32, at int64) matapi.LiveFrame {
	return matapi.LiveFrame{
		Mat: mat, At: at,
		Frame: matlive.Frame{
			Version: matlive.Version1, TxSeq: 7, HR2: hr2, DPNorm: dp, PForest: 500,
			Flags: matlive.FrameFlags{InBed: inBed},
		},
	}
}

func (s *liveSite) waitSubscribers(n int) {
	s.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.g.b.sleepLive.mu.Lock()
		got := len(s.g.b.sleepLive.subs)
		s.g.b.sleepLive.mu.Unlock()
		if got == n {
			return
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("live subscribers %d, want %d", got, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSleepLivePageReportsAvailabilityAndOnlyTheUsersOwnMats(t *testing.T) {
	s := newLiveSite(t, false)
	aliceID, alice := s.g.signUp("alice")
	bobID, bob := s.g.signUp("bob")
	s.addMat(aliceID, "001122AABBCC", "Bed")
	s.addMat(bobID, "001122AABBCD", "Other bed")

	path := fmt.Sprintf("/users/%d/pages/sleep-live", aliceID)
	if rep := s.g.do("GET", path, nil); rep.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous page data: %d", rep.Code)
	}
	if rep := s.g.do("GET", path, nil, bob); rep.Code != http.StatusNotFound || rep.code(t) != apiclient.CodeNotFound {
		t.Fatalf("another user's page data: %d %s", rep.Code, rep.body())
	}
	rep := s.g.do("GET", path, nil, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("page data: %d %s", rep.Code, rep.body())
	}
	var page apiclient.SleepLivePage
	rep.decode(t, &page)
	if !page.Available || !page.Enabled || !page.Configured || len(page.Mats) != 1 || page.Mats[0] != "Bed" {
		t.Fatalf("page data: %+v", page)
	}
	if err := s.g.st.PutSetting(t.Context(), settingWSM02LiveTarget, ""); err != nil {
		t.Fatal(err)
	}
	rep = s.g.do("GET", path, nil, alice)
	page = apiclient.SleepLivePage{}
	rep.decode(t, &page)
	if !page.Enabled || page.Configured {
		t.Fatalf("without a target: %+v", page)
	}
	if err := s.g.st.PutSetting(t.Context(), settingWSM02Enabled, valueDisabled); err != nil {
		t.Fatal(err)
	}
	rep = s.g.do("GET", path, nil, alice)
	page = apiclient.SleepLivePage{}
	rep.decode(t, &page)
	if page.Enabled || len(page.Mats) != 0 {
		t.Fatalf("with traffic off: %+v", page)
	}

	plain := newRig(t)
	id, cookie := plain.signUp("carol")
	rep = plain.do("GET", fmt.Sprintf("/users/%d/pages/sleep-live", id), nil, cookie)
	page = apiclient.SleepLivePage{}
	rep.decode(t, &page)
	if page.Available || page.Enabled || page.Configured {
		t.Fatalf("without Sleep mat support: %+v", page)
	}
	if rep = plain.do("GET", fmt.Sprintf("/users/%d/sleep/live/socket", id), nil, cookie); rep.Code != http.StatusNotFound {
		t.Fatalf("socket without Sleep mat support: %d", rep.Code)
	}
}

func TestSleepLiveSocketCarriesOnlyTheUsersOwnMatAndLeavesNoSecrets(t *testing.T) {
	s := newLiveSite(t, false)
	aliceID, alice := s.g.signUp("alice")
	bobID, _ := s.g.signUp("bob")
	s.addMat(aliceID, "001122AABBCC", "Bed")
	s.addMat(bobID, "001122AABBCD", "Other bed")
	s.g.signUp("carol")
	ws, _, err := s.dial(alice.Value)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	ready, raw := readLive(t, ws)
	if ready.Type != apiclient.SleepLiveReady || len(ready.Mats) != 1 || ready.Mats[0] != "Bed" {
		t.Fatalf("ready: %+v", ready)
	}
	if strings.Contains(raw, "203.0.113.9") || strings.Contains(raw, "001122AABBCC") {
		t.Fatalf("ready message carries a secret or MAC: %s", raw)
	}
	// Another household's mat sends first; only this person's mat may reach the socket.
	s.g.b.sleepLive.publish(liveFrame("001122AABBCD", true, 99, 99, 111))
	s.g.b.sleepLive.publish(liveFrame("001122AABBCC", true, 62, -3, 1234))
	got, raw := readLive(t, ws)
	if got.Type != apiclient.SleepLiveFrame || got.Label != "Bed" || !got.InBed || got.HR2 != 62 || got.DPNorm != -3 ||
		got.PresenceScore != 500 || got.At != 1234 {
		t.Fatalf("frame: %+v", got)
	}
	if strings.Contains(raw, "001122AABBCC") || strings.Contains(raw, "203.0.113.9") {
		t.Fatalf("frame message carries a secret or MAC: %s", raw)
	}
	// A frame of an unknown mat is ignored, and a frame of another household stays ignored.
	s.g.b.sleepLive.publish(liveFrame("001122AABBCD", false, 88, 88, 222))
	s.g.b.sleepLive.publish(liveFrame("AABBCCDDEEFF", false, 77, 77, 333))
	s.g.b.sleepLive.publish(liveFrame("001122AABBCC", false, 61, -2, 4321))
	got, _ = readLive(t, ws)
	if got.At != 4321 || got.InBed || got.HR2 != 61 || got.DPNorm != -2 {
		t.Fatalf("after filtered frames: %+v", got)
	}
	if err := ws.Close(websocket.StatusNormalClosure, "done"); err != nil {
		t.Fatal(err)
	}
	s.waitSubscribers(0)
}

func TestSleepLiveSocketIsTlsOnlyExceptOnLoopbackAndChecksItsInputs(t *testing.T) {
	s := newLiveSite(t, false)
	aliceID, alice := s.g.signUp("alice")
	s.addMat(aliceID, "001122AABBCC", "Bed")
	carolID, carol := s.g.signUp("carol")

	// Non-loopback over plain HTTP is refused.
	ws, resp, err := s.dialInternal(alice.Value, fmt.Sprintf("%d", aliceID), nil)
	if err == nil || ws != nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("plain non-loopback: ws=%v resp=%v err=%v", ws, resp, err)
	}
	resp.Body.Close()
	// Secure behind the proxy is accepted.
	ws, _, err = s.dialInternal(alice.Value, fmt.Sprintf("%d", aliceID), map[string]string{apiclient.HeaderSecure: "1"})
	if err != nil {
		t.Fatalf("secure: %v", err)
	}
	ready, _ := readLive(t, ws)
	if ready.Type != apiclient.SleepLiveReady || len(ready.Mats) != 1 || ready.Mats[0] != "Bed" {
		t.Fatalf("secure ready: %+v", ready)
	}
	ws.CloseNow()
	s.waitSubscribers(0)

	// Wrong origin, no upgrade, disabled traffic, and no mapped mat each have their own refusal.
	req := func(method, path string, hdr map[string]string) int {
		t.Helper()
		r, _ := http.NewRequest(method, s.api.URL+apiclient.Prefix+path, nil)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		resp, err := noRedirectClient().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	base := map[string]string{
		apiclient.HeaderService: rigSecret, apiclient.HeaderCookie: sessionCookie + "=" + alice.Value,
		apiclient.HeaderHost: "dexa.example", apiclient.HeaderSecure: "1", "Origin": "http://dexa.example",
	}
	socket := fmt.Sprintf("/users/%d/sleep/live/socket", aliceID)
	if code := req("GET", socket, base); code != http.StatusUpgradeRequired {
		t.Errorf("no upgrade: %d", code)
	}
	cross := map[string]string{}
	for k, v := range base {
		cross[k] = v
	}
	cross["Origin"] = "http://evil.example"
	cross["Upgrade"] = "websocket"
	cross["Connection"] = "Upgrade"
	cross["Sec-Websocket-Version"] = "13"
	cross["Sec-Websocket-Key"] = "dGhlIHNhbXBsZSBub25jZQ=="
	if code := req("GET", socket, cross); code != http.StatusForbidden {
		t.Errorf("cross origin: %d", code)
	}
	ws, resp, err = s.dialInternal(carol.Value, fmt.Sprintf("%d", carolID), map[string]string{apiclient.HeaderSecure: "1"})
	if err == nil || ws != nil || resp == nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("no mapped mat: ws=%v resp=%v err=%v", ws, resp, err)
	}
	resp.Body.Close()
	if err := s.g.st.PutSetting(t.Context(), settingWSM02Enabled, valueDisabled); err != nil {
		t.Fatal(err)
	}
	ws, resp, err = s.dialInternal(alice.Value, fmt.Sprintf("%d", aliceID), map[string]string{apiclient.HeaderSecure: "1"})
	if err == nil || ws != nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("traffic off: ws=%v resp=%v err=%v", ws, resp, err)
	}
	resp.Body.Close()
	if err := s.g.st.PutSetting(t.Context(), settingWSM02Enabled, valueEnabled); err != nil {
		t.Fatal(err)
	}
}

func TestSleepLiveSocketIsBoundedAndClosesOnItsOwn(t *testing.T) {
	s := newLiveSite(t, false)
	aliceID, alice := s.g.signUp("alice")
	s.addMat(aliceID, "001122AABBCC", "Bed")

	// All subscriber places taken: the next socket is refused before the upgrade.
	var stops []func()
	for range maxSleepLiveSubscribers {
		ch, stop := s.g.b.SubscribeSleepLive()
		if ch == nil {
			t.Fatal("ran out of places too soon")
		}
		stops = append(stops, stop)
	}
	ws, resp, err := s.dial(alice.Value)
	if err == nil || ws != nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("full sink: ws=%v resp=%v err=%v", ws, resp, err)
	}
	resp.Body.Close()
	for _, stop := range stops {
		stop()
	}

	// The time limit closes the socket, and its pings keep a live client alive.
	oldMax, oldPing := sleepLiveMaxDuration, sleepLivePing
	sleepLiveMaxDuration, sleepLivePing = 40*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { sleepLiveMaxDuration, sleepLivePing = oldMax, oldPing })
	ws, _, err = s.dial(alice.Value)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	readLive(t, ws)
	if code := closeStatus(t, ws); code != websocket.StatusGoingAway {
		t.Fatalf("time limit close: %v", code)
	}
	s.waitSubscribers(0)

	// A client that stops answering pings is dropped.
	oldTimeout := sleepLiveWriteTimeout
	sleepLiveWriteTimeout = 2 * time.Millisecond
	t.Cleanup(func() { sleepLiveWriteTimeout = oldTimeout })
	ws2, _, err := s.dial(alice.Value)
	if err != nil {
		t.Fatal(err)
	}
	defer ws2.CloseNow()
	readLive(t, ws2)
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.g.b.sleepLive.mu.Lock()
		n := len(s.g.b.sleepLive.subs)
		s.g.b.sleepLive.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a silent client's live socket stayed open")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSleepLiveSocketRechecksSignInAndSleeperMapping(t *testing.T) {
	old := sleepLiveRecheck
	sleepLiveRecheck = 20 * time.Millisecond
	t.Cleanup(func() { sleepLiveRecheck = old })

	t.Run("the sleeper mapping is closed", func(t *testing.T) {
		s := newLiveSite(t, false)
		aliceID, alice := s.g.signUp("alice")
		dev := s.addMat(aliceID, "001122AABBCC", "Bed")
		ws, _, err := s.dial(alice.Value)
		if err != nil {
			t.Fatal(err)
		}
		defer ws.CloseNow()
		if _, _ = readLive(t, ws); false {
		}
		if err := s.mats.SetSleeper(t.Context(), dev.ID, 0, time.Now()); err != nil {
			t.Fatal(err)
		}
		if code := closeStatus(t, ws); code != websocket.StatusPolicyViolation {
			t.Fatalf("close: %v", code)
		}
	})

	t.Run("the session ends", func(t *testing.T) {
		s := newLiveSite(t, false)
		aliceID, alice := s.g.signUp("alice")
		s.addMat(aliceID, "001122AABBCC", "Bed")
		ws, _, err := s.dial(alice.Value)
		if err != nil {
			t.Fatal(err)
		}
		defer ws.CloseNow()
		if _, _ = readLive(t, ws); false {
		}
		if err := s.g.st.DeleteSession(t.Context(), hashToken(alice.Value)); err != nil {
			t.Fatal(err)
		}
		if code := closeStatus(t, ws); code != websocket.StatusPolicyViolation {
			t.Fatalf("close: %v", code)
		}
	})

	t.Run("the recheck fails", func(t *testing.T) {
		s := newLiveSite(t, false)
		aliceID, alice := s.g.signUp("alice")
		s.addMat(aliceID, "001122AABBCC", "Bed")
		ws, _, err := s.dial(alice.Value)
		if err != nil {
			t.Fatal(err)
		}
		defer ws.CloseNow()
		if _, _ = readLive(t, ws); false {
		}
		breakTable(t, s.g.st, "wsm02_sleepers")
		if code := closeStatus(t, ws); code != websocket.StatusInternalError {
			t.Fatalf("close: %v", code)
		}
	})
}

func TestSleepLiveSocketWorksInTheCombinedProcess(t *testing.T) {
	s := newLiveSite(t, true)
	aliceID, alice := s.g.signUp("alice")
	s.addMat(aliceID, "001122AABBCC", "Bed")
	ws, _, err := s.dial(alice.Value)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if ready, _ := readLive(t, ws); ready.Type != apiclient.SleepLiveReady || len(ready.Mats) != 1 || ready.Mats[0] != "Bed" {
		t.Fatalf("ready: %+v", ready)
	}
	s.g.b.sleepLive.publish(liveFrame("001122AABBCC", true, 60, -1, 9))
	if got, _ := readLive(t, ws); got.Type != apiclient.SleepLiveFrame || got.HR2 != 60 || got.DPNorm != -1 {
		t.Fatalf("frame: %+v", got)
	}
}

func TestSleepLiveSocketRefusesAnonymousAndCrossOriginBrowsers(t *testing.T) {
	s := newLiveSite(t, false)
	aliceID, alice := s.g.signUp("alice")
	s.addMat(aliceID, "001122AABBCC", "Bed")
	ws, resp, err := s.dial("")
	if err == nil || ws != nil || resp == nil || resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("anonymous: ws=%v resp=%v err=%v", ws, resp, err)
	}
	resp.Body.Close()
	ws, resp, err = s.dial(alice.Value, "Origin", "https://evil.example")
	if err == nil || ws != nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross origin: ws=%v resp=%v err=%v", ws, resp, err)
	}
	resp.Body.Close()
}

func TestSleepLiveMatsSkipsDisabledForeignAndUnmappedMats(t *testing.T) {
	s := newLiveSite(t, false)
	aliceID, alice := s.g.signUp("alice")
	ctx := t.Context()
	disabled := s.addMat(aliceID, "001122AABBCC", "Disabled")
	if err := s.g.st.UpdateSharedDevice(ctx, disabled.ID, "Disabled", "UTC", false); err != nil {
		t.Fatal(err)
	}
	bobID, _ := s.g.signUp("bob")
	s.addMat(bobID, "001122AABBCD", "Bob's")
	// A mat row of a shared device that is not a Sleep mat, and one with no household.
	scaleDev, err := s.g.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: "yow-scale", Label: "Scale", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.mats.AddDevice(ctx, matstore.Device{DeviceID: scaleDev.ID, MAC: "001122AABCCE"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	loose, err := s.g.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: matbackend.DeviceKind, Label: "Loose", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.mats.AddDevice(ctx, matstore.Device{DeviceID: loose.ID, MAC: "001122AABCCF"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.mats.SetSleeper(ctx, loose.ID, aliceID, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	rep := s.g.do("GET", fmt.Sprintf("/users/%d/pages/sleep-live", aliceID), nil, alice)
	var page apiclient.SleepLivePage
	rep.decode(t, &page)
	if len(page.Mats) != 0 {
		t.Fatalf("mats: %+v", page)
	}
}

func TestSleepLiveSleepersNotFoundMeansNoMats(t *testing.T) {
	b, alice, aliceID := newSleepersNotFound(t)
	rep := httptest.NewRecorder()
	b.internalSleepLivePage(rep, httptest.NewRequest("GET", "/", nil).WithContext(t.Context()), models.User{ID: aliceID})
	if rep.Code != http.StatusOK {
		t.Fatalf("page: %d %s", rep.Code, rep.Body.String())
	}
	var page apiclient.SleepLivePage
	if err := json.Unmarshal(rep.Body.Bytes(), &page); err != nil || len(page.Mats) != 0 {
		t.Fatalf("page: %v %+v", err, page)
	}
	_ = alice
}

func TestSleepLivePageReportsLiveTargetReadFailure(t *testing.T) {
	e := newYowEnv(t)
	if err := e.st.PutSetting(t.Context(), settingWSM02Enabled, valueEnabled); err != nil {
		t.Fatal(err)
	}
	e.f.failOn("GetSetting:" + settingWSM02LiveTarget)
	rec := httptest.NewRecorder()
	e.b.internalSleepLivePage(rec, httptest.NewRequest("GET", "/", nil), models.User{ID: 1})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
}

func TestAdminPageReportsLiveTargetReadFailure(t *testing.T) {
	e := newYowEnv(t)
	e.f.failOn("GetSetting:" + settingWSM02LiveTarget)
	rec := httptest.NewRecorder()
	e.b.internalAdminPage(rec, httptest.NewRequest("GET", "/", nil), models.User{ID: 1, Role: models.RoleAdmin})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
}

func TestSleepLiveSessionCheckNeedsATokenAndTheSameUser(t *testing.T) {
	s := newLiveSite(t, false)
	aliceID, alice := s.g.signUp("alice")
	if s.g.b.sleepLiveSessionOK(t.Context(), "", aliceID) {
		t.Fatal("empty token accepted")
	}
	if s.g.b.sleepLiveSessionOK(t.Context(), "not-a-session", aliceID) {
		t.Fatal("unknown session accepted")
	}
	if !s.g.b.sleepLiveSessionOK(t.Context(), alice.Value, aliceID) {
		t.Fatal("the signed-in session was refused")
	}
	if err := s.g.st.CreateSession(t.Context(), hashToken("token"), aliceID, "password", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if !s.g.b.sleepLiveSessionOK(t.Context(), "token", aliceID) {
		t.Fatal("valid session refused")
	}
	if s.g.b.sleepLiveSessionOK(t.Context(), "token", aliceID+1) {
		t.Fatal("another user's session accepted")
	}
}

func TestSleepLiveSocketAcceptsBadHandshakeAsAnError(t *testing.T) {
	s := newLiveSite(t, false)
	aliceID, alice := s.g.signUp("alice")
	s.addMat(aliceID, "001122AABBCC", "Bed")
	r, _ := http.NewRequest("GET", s.api.URL+apiclient.Prefix+fmt.Sprintf("/users/%d/sleep/live/socket", aliceID), nil)
	for k, v := range map[string]string{
		apiclient.HeaderService: rigSecret, apiclient.HeaderCookie: sessionCookie + "=" + alice.Value,
		apiclient.HeaderHost: "dexa.example", apiclient.HeaderSecure: "1", "Origin": "http://dexa.example",
		"Connection": "Upgrade", "Upgrade": "websocket",
	} {
		r.Header.Set(k, v)
	}
	resp, err := noRedirectClient().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed upgrade: %d", resp.StatusCode)
	}
	s.waitSubscribers(0)
}

func TestSleepLiveSocketStaysOpenAcrossAValidRecheck(t *testing.T) {
	old := sleepLiveRecheck
	sleepLiveRecheck = 2 * time.Millisecond
	t.Cleanup(func() { sleepLiveRecheck = old })
	s := newLiveSite(t, false)
	counting := &countingSleepers{Registry: s.mats}
	s.g.b.yow.mats.Registry = counting
	aliceID, alice := s.g.signUp("alice")
	s.addMat(aliceID, "001122AABBCC", "Bed")
	ws, _, err := s.dial(alice.Value)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	readLive(t, ws)
	deadline := time.Now().Add(5 * time.Second)
	for counting.n.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the live view did not recheck its rights")
		}
		time.Sleep(2 * time.Millisecond)
	}
	s.g.b.sleepLive.publish(liveFrame("001122AABBCC", true, 63, 1, 77))
	if got, _ := readLive(t, ws); got.Type != apiclient.SleepLiveFrame || got.HR2 != 63 {
		t.Fatalf("frame after recheck: %+v", got)
	}
}

func TestSleepLiveSocketWriteFailureCloses(t *testing.T) {
	old := sleepLiveWriteTimeout
	sleepLiveWriteTimeout = time.Nanosecond
	t.Cleanup(func() { sleepLiveWriteTimeout = old })
	s := newLiveSite(t, false)
	aliceID, alice := s.g.signUp("alice")
	s.addMat(aliceID, "001122AABBCC", "Bed")
	ws, _, err := s.dial(alice.Value)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	s.waitSubscribers(0)
}

func TestSleepLivePageAndSocketReportStoreFailures(t *testing.T) {
	for name, table := range map[string]string{
		"settings": "app_settings", "devices": "wsm02_devices", "shared devices": "shared_devices",
		"sleepers": "wsm02_sleepers", "members": "household_members",
	} {
		t.Run(name, func(t *testing.T) {
			s := newLiveSite(t, false)
			aliceID, alice := s.g.signUp("alice")
			s.addMat(aliceID, "001122AABBCC", "Bed")
			breakTable(t, s.g.st, table)
			rep := s.g.do("GET", fmt.Sprintf("/users/%d/pages/sleep-live", aliceID), nil, alice)
			if rep.Code != http.StatusInternalServerError {
				t.Fatalf("page data: %d %s", rep.Code, rep.body())
			}
			ws, resp, err := s.dialInternal(alice.Value, fmt.Sprintf("%d", aliceID), map[string]string{apiclient.HeaderSecure: "1"})
			if err == nil || ws != nil || resp == nil || resp.StatusCode != http.StatusInternalServerError {
				t.Fatalf("socket: ws=%v resp=%v err=%v", ws, resp, err)
			}
			resp.Body.Close()
		})
	}
}

func TestSleepLiveSocketsHoldNoInternalBudgetSlot(t *testing.T) {
	e := newYowEnv(t)
	b := e.b
	for path, skipped := range map[string]bool{
		apiclient.Prefix + "/users/1/sleep/live/socket": true,
		apiclient.Prefix + "/users/1/sleep":             false,
	} {
		if got := b.internalBudget.Skip(httptest.NewRequest("GET", path, nil)); got != skipped {
			t.Errorf("%s: skipped %v, want %v", path, got, skipped)
		}
	}
}
