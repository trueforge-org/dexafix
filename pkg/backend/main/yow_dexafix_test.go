package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/frontend"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	sharedbridge "github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	"github.com/trueforge-org/dexafix/pkg/store"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
)

// asOwnBridge is the address a simulated bridge, which speaks YOW's paths, is given to reach the
// DexaFix bridge's door of the server at target.
func asOwnBridge(t *testing.T, target string) string {
	t.Helper()
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{bridgeproto.PathExchange: sharedbridge.PathExchange, bridgeproto.PathSocket: sharedbridge.PathSocket}
	s := httptest.NewServer(&httputil.ReverseProxy{Rewrite: func(pr *httputil.ProxyRequest) {
		pr.SetURL(u)
		if to, ok := paths[pr.In.URL.Path]; ok {
			pr.Out.URL.Path, pr.Out.URL.RawPath = to, ""
		}
	}})
	t.Cleanup(s.Close)
	return s.URL
}

// publicAPI is the public listener of the rig's api, without its limits on the rate of one address.
func publicAPI(t *testing.T, b *Backend) string {
	t.Helper()
	s := httptest.NewServer(b.PublicHandler())
	t.Cleanup(s.Close)
	return s.URL
}

// webWith is another web process of the node, which passes /api/ on as set says.
func webWith(t *testing.T, n bridgeNode, limits bool, set func(*frontend.Frontend)) string {
	t.Helper()
	f, err := frontend.NewFrontend(n.client)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.RefreshConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !limits {
		f.DisableLimits()
	}
	set(f)
	s := httptest.NewServer(f.Handler())
	t.Cleanup(s.Close)
	t.Cleanup(f.Close)
	return s.URL
}

func upstream(t *testing.T, address string) func(*frontend.Frontend) {
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	return func(f *frontend.Frontend) { f.SetAPIUpstream(u) }
}

func setBaseURL(t *testing.T, b *Backend, address string) {
	t.Helper()
	u, err := ParseBaseURL(address)
	if err != nil {
		t.Fatal(err)
	}
	b.SetBaseURL(u)
}

func (p *bridgePerson) ownInvitation(n bridgeNode, household int64) apiclient.YOWInvitation {
	p.r.t.Helper()
	inv, err := n.client.BridgeInvite(p.ctx(), apiclient.BridgeInviteForm{HouseholdID: household, Current: testPassword, Kind: "dexafix"})
	if err != nil {
		p.r.t.Fatal(err)
	}
	return inv
}

// pairOwn pairs a simulated bridge as a DexaFix bridge through the server at address.
func (p *bridgePerson) pairOwn(n bridgeNode, b *bridgesim.Bridge, address string, household int64) {
	p.r.t.Helper()
	inv := p.ownInvitation(n, household)
	inv.Server = asOwnBridge(p.r.t, address)
	raw, _ := json.Marshal(inv)
	if err := b.Pair(context.Background(), raw); err != nil {
		p.r.t.Fatal(err)
	}
}

func TestAnInvitationForTheDexaFixBridgeNamesTheServerItself(t *testing.T) {
	r := newOwnerRig(t, nil)
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	invite := func(kind string) (apiclient.YOWInvitation, error) {
		return r.client.BridgeInvite(ann.ctx(), apiclient.BridgeInviteForm{HouseholdID: home.ID, Current: testPassword, Kind: kind})
	}
	refused := func(t *testing.T, kind, message string) {
		t.Helper()
		var e *apiclient.Error
		if _, err := invite(kind); !errors.As(err, &e) || e.Status != http.StatusBadRequest || e.Message != message {
			t.Fatalf("%v", err)
		}
	}
	refused(t, "other", msgBridgeKind)
	refused(t, "dexafix", msgBridgeBaseURL) // no base URL
	setBaseURL(t, r.b, "http://dexa.example")
	refused(t, "dexafix", msgBridgeBaseURL) // not https
	for _, base := range []string{"https://dexa.example", "http://localhost:8080", "http://127.0.0.1:8080", "http://[::1]:8080"} {
		setBaseURL(t, r.b, base)
		inv, err := invite("dexafix")
		if err != nil || inv.Server != base || inv.Type != sharedbridge.InvitationType || inv.Version != 1 || inv.Token == "" {
			t.Fatalf("%+v %v", inv, err)
		}
	}
	for _, kind := range []string{"", "yow"} {
		inv, err := invite(kind)
		if err != nil || inv.Server != ownerOrigin || inv.Type != "" {
			t.Fatalf("%+v %v", inv, err)
		}
		if raw, _ := json.Marshal(inv); strings.Contains(string(raw), "type") {
			t.Fatal(string(raw))
		}
	}
}

// send is a request without a bridge behind it.
func send(t *testing.T, method, address, body string, header map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, address, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := noRedirectClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func upgrade(credential string) map[string]string {
	return map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Sec-Websocket-Version": "13",
		"Sec-Websocket-Key": "dGhlIHNhbXBsZSBub25jZQ==", "Authorization": "Bearer " + credential, bridgeproto.HeaderRun: "run1"}
}

func TestACredentialAndAnInvitationWorkOnTheDoorOfTheirKindOnly(t *testing.T) {
	r := newOwnerRig(t, nil)
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	public := publicAPI(t, r.b)
	setBaseURL(t, r.b, public)
	gateway := "http://" + r.gw
	exchange := func(address, token string) (int, string) {
		return send(t, "POST", address, `{"token":"`+token+`","attemptId":"a1"}`, nil)
	}
	credentialOf := func(body string) string {
		var out bridgeproto.ExchangeResponse
		if err := json.Unmarshal([]byte(body), &out); err != nil || out.Credential == "" {
			t.Fatal(body)
		}
		return out.Credential
	}

	// An invitation of ours is unknown on the gateway, and still good here; so is YOW's the other way.
	own := ann.ownInvitation(r.bridgeNode, home.ID)
	if code, body := exchange(gateway+bridgeproto.PathExchange, own.Token); code != 401 {
		t.Fatal(code, body)
	}
	code, body := exchange(public+sharedbridge.PathExchange, own.Token)
	if code != 200 {
		t.Fatal(code, body)
	}
	ours := credentialOf(body)
	if code, body := exchange(gateway+bridgeproto.PathExchange, own.Token); code != 401 { // the retry too
		t.Fatal(code, body)
	}
	if code, body := send(t, "GET", gateway+bridgeproto.PathSocket, "", upgrade(ours)); code != 401 {
		t.Fatal(code, body)
	}

	other := r.household("Other", ann)
	yows, err := r.client.BridgeInvite(ann.ctx(), apiclient.BridgeInviteForm{HouseholdID: other.ID, Current: testPassword})
	if err != nil {
		t.Fatal(err)
	}
	if code, body := exchange(public+sharedbridge.PathExchange, yows.Token); code != 401 {
		t.Fatal(code, body)
	}
	code, body = exchange(gateway+bridgeproto.PathExchange, yows.Token)
	if code != 200 {
		t.Fatal(code, body)
	}
	theirs := credentialOf(body)
	if code, body := send(t, "GET", public+sharedbridge.PathSocket, "", upgrade(theirs)); code != 401 {
		t.Fatal(code, body)
	}

	// The rest of the door.
	noRun := upgrade(ours)
	delete(noRun, bridgeproto.HeaderRun)
	for name, c := range map[string]struct {
		method, path, body string
		header             map[string]string
		code               int
		says               string
	}{
		"no run id":         {"GET", sharedbridge.PathSocket, "", noRun, 400, "invalid run id"},
		"no upgrade":        {"GET", sharedbridge.PathSocket, "", nil, 426, "a WebSocket upgrade is required"},
		"a junk exchange":   {"POST", sharedbridge.PathExchange, "junk", nil, 401, bridgeproto.MsgBadInvitation},
		"too big":           {"POST", sharedbridge.PathExchange, strings.Repeat("x", bridgeproto.MaxExchangeBytes+1), nil, 413, "request too large"},
		"another method":    {"GET", sharedbridge.PathExchange, "", nil, 404, ""},
		"a personal token":  {"POST", sharedbridge.PathExchange, "{}", map[string]string{"Authorization": "Bearer dxf_nothing"}, 401, bridgeproto.MsgBadInvitation},
		"a page of another": {"POST", sharedbridge.PathExchange, "{}", map[string]string{"Origin": "https://evil.example"}, 403, "cross-origin"},
	} {
		t.Run(name, func(t *testing.T) {
			if code, body := send(t, c.method, public+c.path, c.body, c.header); code != c.code || !strings.Contains(body, c.says) {
				t.Fatal(code, body)
			}
		})
	}

	// Guesses of one address lock the wrong ones out of both routes, and no right one.
	wrong := upgrade(strings.Repeat("0", 64))
	for range maxBridgeFailures {
		send(t, "GET", public+sharedbridge.PathSocket, "", wrong)
	}
	if code, body := send(t, "GET", public+sharedbridge.PathSocket, "", wrong); code != 429 {
		t.Fatal(code, body)
	}
	if code, body := exchange(public+sharedbridge.PathExchange, strings.Repeat("0", 64)); code != 429 {
		t.Fatal(code, body)
	}
	noRun = upgrade(ours)
	delete(noRun, bridgeproto.HeaderRun) // answered after the credential was accepted
	if code, body := send(t, "GET", public+sharedbridge.PathSocket, "", noRun); code != 400 {
		t.Fatal(code, body)
	}
	if code, body := exchange(public+sharedbridge.PathExchange, own.Token); code != 200 {
		t.Fatal(code, body)
	}
}

func TestTheDexaFixDoorIsClosedWithYOWOffAndLimitsAnAddress(t *testing.T) {
	r := newOwnerRig(t, nil)
	public := publicAPI(t, r.b)
	// Upgrades of one address have a rate of their own.
	limited := 0
	for range 3 * publicBurst {
		if code, _ := send(t, "GET", public+sharedbridge.PathSocket, "", nil); code == 429 {
			limited++
		}
	}
	if limited == 0 {
		t.Fatal("no rate limit")
	}
	if err := r.st.PutSetting(context.Background(), settingYowEnabled, valueDisabled); err != nil {
		t.Fatal(err)
	}
	if err := r.b.ReloadSettings(context.Background()); err != nil {
		t.Fatal(err)
	}
	public = publicAPI(t, r.b)
	if code, body := send(t, "GET", public+sharedbridge.PathSocket, "", upgrade(strings.Repeat("0", 64))); code != 404 {
		t.Fatal(code, body)
	}
	if code, body := send(t, "POST", public+sharedbridge.PathExchange, "{}", nil); code != 404 {
		t.Fatal(code, body)
	}

	// A server without the YOW tables has no such door.
	without, err := NewBackend(r.st, testBody(r.st))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(without.Close)
	public = publicAPI(t, without)
	if code, body := send(t, "POST", public+sharedbridge.PathExchange, "{}", nil); code != 404 && code != 401 {
		t.Fatal(code, body)
	}
}

// The web process passes the socket on around its own limits, to the api process or to the public API
// of its own process.
func TestTheWebProcessPassesTheDexaFixSocketOn(t *testing.T) {
	r := newOwnerRig(t, nil)
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	public := publicAPI(t, r.b)
	setBaseURL(t, r.b, public)
	for name, web := range map[string]string{
		"to the api process": webWith(t, r.bridgeNode, false, upstream(t, public)),
		"in one process":     webWith(t, r.bridgeNode, false, func(f *frontend.Frontend) { f.SetAPIHandler(r.b.APIHandler()) }),
	} {
		t.Run(name, func(t *testing.T) {
			sim, _ := r.bridge()
			ann.pairOwn(r.bridgeNode, sim, web, home.ID)
			panel := ann.panel(r.bridgeNode, home.ID)
			s := r.serve(sim)
			panel.connected()
			if m := panel.run("bridge.describe", nil); m["kind"] != "result" {
				t.Fatal(m)
			}
			// Without an upgrade it is a request like any other, which the door answers.
			if code, body := send(t, "GET", web+sharedbridge.PathSocket, "", nil); code != 426 {
				t.Fatal(code, body)
			}
			s.s.Close()
			r.ended(s)
			r.wait("the lease to go", func() bool { return !ann.connected(r.bridgeNode, home.ID) })
		})
	}
	t.Run("without either there is no door", func(t *testing.T) {
		web := webWith(t, r.bridgeNode, false, func(*frontend.Frontend) {})
		if code, body := send(t, "GET", web+sharedbridge.PathSocket, "", upgrade(strings.Repeat("0", 64))); code != 404 {
			t.Fatal(code, body)
		}
	})
	t.Run("the rate of an address holds", func(t *testing.T) {
		gone := httptest.NewServer(http.NotFoundHandler())
		gone.Close()
		web := webWith(t, r.bridgeNode, true, upstream(t, gone.URL))
		codes := map[int]int{}
		for range 60 {
			code, _ := send(t, "GET", web+sharedbridge.PathSocket, "", upgrade(strings.Repeat("0", 64)))
			codes[code]++
		}
		if codes[502] == 0 || codes[429] == 0 {
			t.Fatal(codes)
		}
	})
}

// A DexaFix bridge never makes an image: the server sends its stored one, at once or when the workers
// have made it, and the scale is updated with it.
func TestTheDexaFixBridgeIsSentTheImageByTheServer(t *testing.T) {
	patched := testPins(t)
	r := newOwnerRig(t, func(tm *bridgebackend.Timings) { tm.Poll = 5 * time.Millisecond })
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	public := publicAPI(t, r.b)
	setBaseURL(t, r.b, public)
	sim, _ := r.bridge()
	ann.pairOwn(r.bridgeNode, sim, public, home.ID)
	panel := ann.panel(r.bridgeNode, home.ID)
	s := r.serve(sim)
	panel.connected()
	found := panel.run("device.scan.start", map[string]any{"model": "WBS06"})["result"].(map[string]any)["candidates"].([]any)
	panel.device = found[0].(map[string]any)["deviceId"].(string)
	panel.gen = panel.run("device.connect", nil)["result"].(map[string]any)["connectionGeneration"]
	panel.run("device.probe", nil)

	// The store is on although nobody set it: the download is asked for, and waited for.
	id, code, out := panel.command("firmware.generate", map[string]any{"model": "WBS13"}, nil)
	if code != 202 {
		t.Fatal(code, out)
	}
	panel.next("accepted", func(m map[string]any) bool {
		p, _ := m["progress"].(map[string]any)
		return p["stage"] == "Waiting for the server to download the stock firmware"
	})
	stock := yowstore.Firmware{SHA256: hashOf(testStock), Model: "WBS13", Version: 1311, Kind: yowstore.FirmwareStock,
		Origin: yowstore.OriginRecipe, Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), Data: testStock}
	made := stock
	made.SHA256, made.Kind, made.Origin, made.Data = hashOf(patched), yowstore.FirmwarePatched, yowstore.OriginPatch, patched
	for _, f := range []yowstore.Firmware{stock, made} {
		if err := r.reg.PutFirmware(context.Background(), f); err != nil {
			t.Fatal(err)
		}
	}
	m := panel.reply(id)
	res, _ := m["result"].(map[string]any)
	if m["kind"] != "result" || res["sha256"] != hashOf(patched) {
		t.Fatalf("%v", m)
	}
	install := map[string]any{"artifactId": res["artifactId"], "sha256": res["sha256"], "confirmation": "FLASH"}
	if m := panel.run("firmware.install", install, withPassword); m["kind"] != "result" {
		t.Fatalf("%v", m)
	}
	log := auditText(t, r.b)
	for _, want := range []string{auditYowFirmwareFetch + " mode=pinned", auditYowFirmwareSend + " sha256=" + hashOf(patched)} {
		if !strings.Contains(log, want) {
			t.Error("not in the audit log:", want)
		}
	}
	s.s.Close()
}

// What the broker asks of the firmware store for a DexaFix bridge.
func TestTheStoreTellsADexaFixBridgeHowFarItIs(t *testing.T) {
	testPins(t)
	r := newAdminRig(t)
	ctx := context.Background()
	y := yowFirmware{r.b}
	actor := bridgebackend.Actor{UserID: r.admin.ID, IP: "203.0.113.7"}
	storeOn(t, r.b, false, "90")
	if _, err := y.Want(ctx, actor, "WBS13"); !errors.Is(err, bridgebackend.ErrStoreOff) {
		t.Fatal(err)
	}
	if _, err := y.State(ctx, "WBS13"); !errors.Is(err, bridgebackend.ErrStoreOff) {
		t.Fatal(err)
	}
	storeOn(t, r.b, true, "90")
	if _, err := y.Want(ctx, actor, "WBS06"); !errors.Is(err, bridgebackend.ErrNoFirmware) {
		t.Fatal(err)
	}
	if st, err := y.State(ctx, "WBS13"); err != nil || st != (bridgebackend.FirmwareState{}) {
		t.Fatal(st, err)
	}
	if _, err := y.Want(ctx, actor, "WBS13"); err != nil {
		t.Fatal(err)
	}
	if st, err := y.State(ctx, "WBS13"); err != nil || !st.Working || st.Stock || st.Stored {
		t.Fatal(st, err)
	}
	stock := putStock(t, r, "WBS13", testStock)
	if st, err := y.State(ctx, "WBS13"); err != nil || !st.Stock || st.Stored {
		t.Fatal(stock, st, err)
	}
	breakTable(t, r.st, "yow_firmware")
	if _, err := y.State(ctx, "WBS13"); err == nil {
		t.Fatal("no error")
	}
	if _, err := y.Want(ctx, actor, "WBS13"); err == nil {
		t.Fatal("no error")
	}
	breakTable(t, r.st, "worker_jobs")
	if _, err := y.State(ctx, "WBS13"); err == nil {
		t.Fatal("no error")
	}
}

// takeAll takes every free place of the public budget and returns what gives them back.
func takeAll(b *Backend) (release func()) {
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	var taken []func()
	for {
		r, ok := b.publicGate().Acquire(ended)
		if !ok {
			return func() {
				for _, r := range taken {
					r()
				}
			}
		}
		taken = append(taken, r)
	}
}

// ask is an upgrade of the DexaFix door, or an exchange, from an address.
func askFrom(h http.Handler, addr, method, path, body string, header map[string]string) int {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = addr
	for k, v := range header {
		r.Header.Set(k, v)
	}
	h.ServeHTTP(w, r)
	return w.Code
}

// What comes before the upgrade uses the database, so it has a place of the public budget, also in the
// single process, which has no budget in front of the api.
func TestAnUpgradeOfTheDexaFixBridgeWaitsForThePublicBudget(t *testing.T) {
	r := newOwnerRig(t, nil)
	h := r.b.APIHandler()
	ask := func() int {
		return askFrom(h, "192.0.2.1:1", "GET", sharedbridge.PathSocket, "", upgrade(strings.Repeat("0", 64)))
	}
	release := takeAll(r.b)
	for range maxBridgeFailures + 1 {
		if code := askFrom(h, "192.0.2.1:1", "GET", sharedbridge.PathSocket, "", nil); code != 426 {
			t.Fatal("without an upgrade nothing is taken:", code)
		}
	}
	if code := ask(); code != 503 {
		t.Fatal("with the budget full:", code)
	}
	release()
	if code := ask(); code != 401 {
		t.Fatal("with a free place:", code)
	}
}

// An open socket keeps no place of the public budget.
func TestTheSocketOfTheDexaFixBridgeGivesItsPlaceBack(t *testing.T) {
	r := newOwnerRig(t, nil)
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	r.b.publicSlots = 1
	api := httptest.NewServer(r.b.APIHandler())
	t.Cleanup(api.Close)
	setBaseURL(t, r.b, api.URL)
	sim, _ := r.bridge()
	ann.pairOwn(r.bridgeNode, sim, api.URL, home.ID)
	panel := ann.panel(r.bridgeNode, home.ID)
	s := r.serve(sim)
	panel.connected()
	release, ok := r.b.publicGate().Acquire(context.Background())
	if !ok {
		t.Fatal("the open socket holds the only place")
	}
	release()
	s.s.Close()
	r.ended(s)
}

// An IPv6 client usually has a whole /64, so its wrong guesses are counted for that; the audit record
// keeps the address.
func TestWrongBridgeCredentialsAreCountedPerIPv6Subnet(t *testing.T) {
	r := newOwnerRig(t, nil)
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	setBaseURL(t, r.b, "https://dexa.example")
	h := r.b.APIHandler()
	ask := func(addr string) int {
		return askFrom(h, addr, "GET", sharedbridge.PathSocket, "", upgrade(strings.Repeat("0", 64)))
	}
	for i := range maxBridgeFailures {
		if code := ask(fmt.Sprintf("[2001:db8:1:2::%x]:1", i+1)); code != 401 {
			t.Fatal(i, code)
		}
	}
	if code := ask("[2001:db8:1:2:ffff::1]:1"); code != 429 {
		t.Fatal("the same /64:", code)
	}
	if code := ask("[2001:db8:1:3::1]:1"); code != 401 {
		t.Fatal("another /64:", code)
	}
	own := ann.ownInvitation(r.bridgeNode, home.ID)
	if code := askFrom(h, "[2001:db8:9::7]:1", "POST", sharedbridge.PathExchange, `{"token":"`+own.Token+`","attemptId":"a1"}`, nil); code != 200 {
		t.Fatal(code)
	}
	events, err := r.st.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if e.Action == auditYowPair && e.IP == "2001:db8:9::7" {
			return
		}
	}
	t.Fatalf("%+v", events)
}
