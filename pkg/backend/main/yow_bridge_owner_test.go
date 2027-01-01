package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/bcrypt"

	"github.com/trueforge-org/dexafix/pkg/frontend"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	sharedbridge "github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

const ownerOrigin = "https://yow.example"

// bridgePerson is a signed-in person of the rig, who calls the api as the web process would.
type bridgePerson struct {
	r     *bridgeRig
	u     models.User
	token string
}

func (r *bridgeRig) person(name string, password bool) *bridgePerson {
	t := r.t
	t.Helper()
	ctx := context.Background()
	u, err := r.st.CreateUser(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	if password {
		hash, _ := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
		if err := r.st.PutIdentity(ctx, models.Identity{UserID: u.ID, Provider: models.ProviderLocal, Subject: localSubject(u.ID), Secret: string(hash)}); err != nil {
			t.Fatal(err)
		}
	}
	token := name + "-session-token-0123456789abcdef"
	if err := r.st.CreateSession(ctx, hashToken(token), u.ID, "password", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	return &bridgePerson{r: r, u: u, token: token}
}

// admin is the rig's administrator as a person.
func (r *bridgeRig) root() *bridgePerson {
	return &bridgePerson{r: r, u: r.admin, token: bridgeSession}
}

// household makes a household owned by the first person, with the others as plain members.
func (r *bridgeRig) household(name string, owner *bridgePerson, members ...*bridgePerson) models.Household {
	t := r.t
	t.Helper()
	ctx := context.Background()
	h, err := r.st.CreateHousehold(ctx, models.Household{Name: name, CreatedBy: owner.u.ID}, owner.u.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range members {
		r.join(h, owner, m, false)
	}
	return h
}

func (r *bridgeRig) join(h models.Household, by, m *bridgePerson, owner bool) {
	t := r.t
	t.Helper()
	if err := r.st.InviteHouseholdMember(context.Background(), by.u.ID, models.HouseholdMember{HouseholdID: h.ID, UserID: m.u.ID,
		State: models.HouseholdMemberActive, Owner: owner, InvitedBy: &by.u.ID}); err != nil {
		t.Fatal(err)
	}
	if owner {
		if err := r.st.SetHouseholdMemberOwner(context.Background(), by.u.ID, h.ID, m.u.ID, true); err != nil {
			t.Fatal(err)
		}
	}
}

func (p *bridgePerson) ctx() context.Context {
	return apiclient.WithRequest(context.Background(), apiclient.Request{Cookie: sessionCookie + "=" + p.token, ClientIP: "203.0.113.9"})
}

// of is the query of the routes of one bridge.
func of(household int64) string { return "?household=" + strconv.FormatInt(household, 10) }

// call sends a request to the internal API of node n and answers the status and the JSON.
func (p *bridgePerson) call(n bridgeNode, method, path, body string) (int, map[string]any) {
	t := p.r.t
	t.Helper()
	req, err := http.NewRequest(method, n.api.URL+apiclient.Prefix+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(apiclient.HeaderService, bridgeSecret)
	if p.token != "" {
		req.Header.Set(apiclient.HeaderCookie, sessionCookie+"="+p.token)
	}
	req.Header.Set(apiclient.HeaderClientIP, "203.0.113.9")
	resp, err := noRedirectClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

// pair pairs a bridge of the person for a household through node n; the invitation names its Base URL.
func (p *bridgePerson) pair(n bridgeNode, b *bridgesim.Bridge, householdID int64) {
	t := p.r.t
	t.Helper()
	setBaseURL(t, n.b, n.public.URL) // a reload of the settings forgets it
	inv := p.ownInvitation(n, householdID)
	if inv.Server != n.public.URL || inv.Type != sharedbridge.InvitationType {
		t.Fatal(inv)
	}
	raw, _ := json.Marshal(inv)
	if err := b.Pair(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
}

func (p *bridgePerson) header(n bridgeNode) http.Header {
	return http.Header{"Cookie": {sessionCookie + "=" + p.token}, "Origin": {n.web.URL}}
}

func (p *bridgePerson) dial(n bridgeNode, household int64, h http.Header) (*websocket.Conn, *http.Response, error) {
	return websocket.Dial(context.Background(), n.web.URL+"/bridge/ui-socket"+of(household), &websocket.DialOptions{HTTPHeader: h, HTTPClient: noRedirectClient()})
}

// panel opens the person's panel for a household through the web process of n.
func (p *bridgePerson) panel(n bridgeNode, household int64) *panel {
	t := p.r.t
	t.Helper()
	ws, _, err := p.dial(n, household, p.header(n))
	if err != nil {
		t.Fatal(err)
	}
	out := p.r.readPanel(n, ws)
	out.send = func(body string) (int, map[string]any) {
		return p.call(n, "POST", "/bridge/commands"+of(household), body)
	}
	return out
}

func (p *bridgePerson) connected(n bridgeNode, household int64) bool {
	p.r.t.Helper()
	st, err := n.client.BridgeStatus(p.ctx(), household)
	if err != nil {
		p.r.t.Fatal(err)
	}
	return st.Connected
}

// quietBridge is a simulated bridge that sends no pings of its own, so that only a hook can end it.
func (r *bridgeRig) quietBridge(p *bridgePerson, householdID int64) (*bridgesim.Bridge, *served) {
	r.t.Helper()
	sim, _ := r.bridge()
	sim.PingInterval = -1
	p.pair(r.bridgeNode, sim, householdID)
	s := r.serve(sim)
	// The lease, which says connected, is taken before the socket is. The pong of this one ping shows
	// that the api is done taking it, so that what a test changes next is not seen by that.
	s.s.Ping()
	r.wait("a pong", func() bool { return sim.Pongs() > 0 })
	if !p.connected(r.bridgeNode, householdID) {
		r.t.Fatal("the bridge is not connected")
	}
	return sim, s
}

func newOwnerRig(t *testing.T, edit func(*bridgebackend.Timings)) *bridgeRig {
	t.Helper()
	shortBridgeTimings(t, edit)
	r := newBridgeRig(t)
	r.origin(ownerOrigin)
	return r
}

func errorText(out map[string]any) string {
	s, _ := out["message"].(string)
	return s
}

// Two owners with a bridge each, at once and on two instances: each sets up their own scale, which
// lands in their own household, and neither hears anything of the other.
func TestTwoOwnersSetUpTheirScalesAndSeeNothingOfEachOther(t *testing.T) {
	r := newOwnerRig(t, nil)
	other := r.node()
	ann, ben := r.person("ann", true), r.person("ben", true)
	ha, hb := r.household("Ann's", ann), r.household("Ben's", ben)

	type setup struct {
		who       *bridgePerson
		house     models.Household
		panelAt   bridgeNode
		bridgeAt  bridgeNode
		mac, ssid string
		sim       *bridgesim.Bridge
		p         *panel
	}
	sets := []*setup{
		{who: ann, house: ha, panelAt: r.bridgeNode, bridgeAt: other, mac: "24:E4:2F:AA:00:01", ssid: "ann-network"},
		{who: ben, house: hb, panelAt: other, bridgeAt: other, mac: "24:E4:2F:BB:00:02", ssid: "ben-network"},
	}
	for _, s := range sets {
		scale, err := scalesim.New(scalesim.WBS13, s.mac, flowSecret)
		if err != nil {
			t.Fatal(err)
		}
		s.sim = bridgesim.New(scale)
		s.sim.PingInterval = 250 * time.Millisecond // as in bridgeRig.bridge
		s.sim.SetFirmware(103)                      // flashed before
		s.p = s.who.panel(s.panelAt, s.house.ID)
		s.who.pair(s.bridgeAt, s.sim, s.house.ID)
		r.serve(s.sim)
		s.p.connected()
	}
	result := func(p *panel, name string, params map[string]any, extra ...map[string]any) map[string]any {
		t.Helper()
		m := p.run(name, params, extra...)
		if m["kind"] != "result" {
			t.Fatalf("%s: %v", name, m)
		}
		res, _ := m["result"].(map[string]any)
		return res
	}
	for _, s := range sets {
		found := result(s.p, "device.scan.start", map[string]any{"model": "WBS06"})["candidates"].([]any)
		s.p.device = found[0].(map[string]any)["deviceId"].(string)
		s.p.gen = result(s.p, "device.connect", nil)["connectionGeneration"]
		result(s.p, "device.probe", nil)
		result(s.p, "device.set_server", map[string]any{"host": "yow.example", "transport": "https"}, nil)
		result(s.p, "device.connect_wifi", map[string]any{"ssid": s.ssid, "password": "wifi-battery-staple"})
		result(s.p, "device.enroll", map[string]any{"approved": true, "label": s.who.u.Username + "'s scale"}, nil)
	}
	for i, s := range sets {
		sc, err := r.reg.ScaleByMAC(context.Background(), strings.ReplaceAll(s.mac, ":", ""))
		if err != nil {
			t.Fatal(err)
		}
		dev, err := r.st.GetSharedDevice(context.Background(), sc.DeviceID)
		if err != nil || dev.HouseholdID != s.house.ID {
			t.Fatalf("%+v %v", dev, err)
		}
		not := sets[1-i]
		for _, foreign := range []string{not.sim.HelperID, strings.ReplaceAll(not.mac, ":", ""), not.ssid, not.who.u.Username + "'s scale"} {
			if strings.Contains(s.p.all(), foreign) {
				t.Errorf("%s was told %q", s.who.u.Username, foreign)
			}
		}
		st, err := s.panelAt.client.BridgeStatus(s.who.ctx(), s.house.ID)
		if err != nil || st.HelperID != s.sim.HelperID || st.HouseholdID != s.house.ID {
			t.Errorf("status: %+v %v", st, err)
		}
	}
	// The administrator sees that both exist, and may end one.
	root := r.root()
	list, err := r.client.AdminYOWBridges(root.ctx())
	if err != nil || len(list.Bridges) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	for _, x := range list.Bridges {
		if !x.Connected || x.LastPing == 0 || x.CreatedAt == 0 || x.ExpiresAt == 0 || (x.User != "ann" && x.User != "ben") || (x.Household != "Ann's" && x.Household != "Ben's") {
			t.Errorf("%+v", x)
		}
	}
	if err := r.client.AdminRevokeYOWBridge(root.ctx(), sets[0].sim.HelperID); err != nil {
		t.Fatal(err)
	}
	var apiErr *apiclient.Error
	if err := r.client.AdminRevokeYOWBridge(root.ctx(), "nobody"); !errors.As(err, &apiErr) || apiErr.Status != 404 {
		t.Fatal(err)
	}
	sets[0].p.next("connection", func(m map[string]any) bool { return m["connected"] == false })
	if !ben.connected(r.bridgeNode, hb.ID) {
		t.Error("the other bridge went too")
	}
	// An owner ends their own, once.
	if err := r.client.BridgeRevoke(ben.ctx(), hb.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.client.BridgeRevoke(ben.ctx(), hb.ID); !errors.As(err, &apiErr) || apiErr.Status != 404 {
		t.Fatal(err)
	}
	if list, err = r.client.AdminYOWBridges(root.ctx()); err != nil || len(list.Bridges) != 0 {
		t.Fatalf("revoked bridges are listed: %+v %v", list, err)
	}
}

// Every recipe of every model is offered to a set-up, with what is stored; another household's
// owner may not read it.
func TestTheRecipesRouteListsEveryRecipeWithItsStorage(t *testing.T) {
	def, newer := imagesim.New("WBS13"), imagesim.NewVersions("WBS13", imagesim.StockVersion, 101)
	set := loadRecipes(t, imagesim.Tree(def, newer), []yowprofile.Firmware{def.Pin()})
	useRecipes(t, set, []yowprofile.Firmware{def.Pin()})
	r := newOwnerRig(t, nil)
	ctx := context.Background()
	ann, elsewhere := r.person("ann", true), r.person("elsewhere", true)
	h := r.household("Home", ann, elsewhere)
	r.household("Other", elsewhere)
	if err := r.reg.PutFirmware(ctx, yowstore.Firmware{SHA256: hashOf(newer.Release), Model: "WBS13", Version: 101, Kind: yowstore.FirmwarePatched,
		Origin: yowstore.OriginPatch, Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), Data: newer.Release}); err != nil {
		t.Fatal(err)
	}
	out, err := r.client.BridgeRecipes(ann.ctx(), h.ID)
	if err != nil || len(out.Recipes) != 2 {
		t.Fatalf("%+v %v", out, err)
	}
	want := []apiclient.YOWBridgeRecipe{
		{Model: "WBS13", Code: "WBS13", ModelLabel: "Body Smart (WBS13)", Reference: "1000/yow100", Label: "YOW release 100", StockVersion: 1000,
			Version: 100, ReleaseStatus: "released", Default: true},
		{Model: "WBS13", Code: "WBS13", ModelLabel: "Body Smart (WBS13)", Reference: "1000/yow101", Label: "YOW release 101", StockVersion: 1000,
			Version: 101, ReleaseStatus: "released", Stored: true},
	}
	for i := range want {
		if out.Recipes[i] != want[i] {
			t.Errorf("recipe %d: got %+v, want %+v", i, out.Recipes[i], want[i])
		}
	}
	if _, err := r.client.BridgeRecipes(elsewhere.ctx(), h.ID); !apiclient.IsCode(err, apiclient.CodeForbidden) {
		t.Errorf("another household's owner: %v", err)
	}
	if err := r.st.ExecForTests(ctx, "DROP TABLE yow_firmware"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.client.BridgeRecipes(ann.ctx(), h.ID); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Errorf("without a store: %v", err)
	}
}

// The Sleep mat's recipe list marks the factory set-up build the wizard preselects.
func TestTheRecipeListMarksTheSleepMatSetupBuild(t *testing.T) {
	r := newOwnerRig(t, nil)
	ann := r.person("ann", true)
	h := r.household("Home", ann)
	out, err := r.client.BridgeRecipes(ann.ctx(), h.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, rec := range out.Recipes {
		if rec.Model != "WSM02" {
			if rec.Setup {
				t.Errorf("%s %s marked as Sleep mat setup", rec.Model, rec.Reference)
			}
			continue
		}
		found++
		wantSetup := rec.Reference == "6201/ot105"
		if rec.Setup != wantSetup || rec.Default != (rec.Reference == "6201/ot129") {
			t.Errorf("%s: Setup %v Default %v", rec.Reference, rec.Setup, rec.Default)
		}
	}
	if found != 2 {
		t.Fatalf("found %d Sleep mat recipes", found)
	}
}

// An owner may install any image a shipped recipe gives, YOW's or DexaFix's own, and no other.
func TestAnOwnerMayInstallAnyShippedRecipe(t *testing.T) {
	def, newer := imagesim.New("WBS13"), imagesim.NewVersions("WBS13", imagesim.StockVersion, 101)
	own := imagesim.NewVersions("WBS13", imagesim.StockVersion, 102)
	own.Recipe.Format, own.Recipe.ID, own.Recipe.Label, own.Recipe.Description = recipe.FormatRecipeV2, "mine", "Mine", "Our own image"
	set := loadRecipes(t, imagesim.Tree(def, newer, own), []yowprofile.Firmware{def.Pin()})
	useRecipes(t, set, []yowprofile.Firmware{def.Pin()})
	install := func(sha, word string) string {
		return yowOwnerRefusal(bridgeproto.Command{Name: bridgeproto.CmdFirmwareInstall,
			Parameters: json.RawMessage(`{"artifactId":"a","sha256":"` + sha + `","confirmation":"` + word + `"}`)}, ownerOrigin, nil)
	}
	for _, sha := range []string{newer.Recipe.OutputSHA256, own.Recipe.OutputSHA256, def.Recipe.OutputSHA256} {
		if why := install(sha, bridgeproto.Flash); why != "" {
			t.Errorf("%s: %s", sha, why)
		}
	}
	for _, sha := range []string{strings.Repeat("0", 64), def.Recipe.SourceSHA256} {
		if why := install(sha, bridgeproto.Flash); why != bridgeUnpinnedMsg {
			t.Errorf("%s: %s", sha, why)
		}
	}
	if why := install(newer.Recipe.OutputSHA256, bridgeproto.FlashUnknown); why != bridgeUnknownMsg {
		t.Error(why)
	}
}

func TestWhatAnOwnerMaySendToTheirBridge(t *testing.T) {
	r := newOwnerRig(t, nil)
	ann, root := r.person("ann", true), r.root()
	h := r.household("Ann's", ann)

	// Without a bridge there is nothing to send to.
	if _, err := r.client.BridgeCommand(ann.ctx(), h.ID, json.RawMessage(`{"id":"a","operationId":"b","name":"device.probe","parameters":{}}`)); !apiclient.IsCode(err, apiclient.CodeExists) {
		t.Fatal(err)
	}
	r.quietBridge(ann, h.ID)
	r.quietBridge(root, h.ID)
	p, pr := ann.panel(r.bridgeNode, h.ID), root.panel(r.bridgeNode, h.ID)
	if code, msg := deviceHostsSave(t, r.b, apiclient.DeviceHost{Model: "WBS13", Host: "wbs13.example.com"}); code != 200 {
		t.Fatalf("device hosts: %d %q", code, msg)
	}
	if r.bridgeNode.public != nil {
		setBaseURL(t, r.b, r.bridgeNode.public.URL)
	}

	var pinned yowprofile.Firmware
	for _, f := range yowprofile.Firmwares() {
		pinned = f
		break
	}
	install := func(sha, word string) map[string]any {
		return map[string]any{"artifactId": "a", "sha256": sha, "confirmation": word}
	}
	begin := map[string]any{"model": "WBS13", "size": 200, "sha256": pinned.Patched.SHA256, "filename": "f.bin"}
	for _, tc := range []struct {
		name, command string
		params        map[string]any
		why           string
	}{
		{"the secret", "device.reveal_secret", nil, bridgeAdminOnlyMsg},
		{"an upload", "artifact.begin", begin, bridgeAdminOnlyMsg},
		{"a chunk", "artifact.chunk", map[string]any{"transferId": "t", "offset": 0, "dataBase64": "eA=="}, bridgeAdminOnlyMsg},
		{"the end of an upload", "artifact.finish", map[string]any{"transferId": "t"}, bridgeAdminOnlyMsg},
		{"a discard", "artifact.discard", nil, bridgeAdminOnlyMsg},
		{"reading an image", "artifact.read", map[string]any{"artifactId": "a", "offset": 0}, bridgeAdminOnlyMsg},
		{"an unknown image", "firmware.install", install(pinned.Patched.SHA256, bridgeproto.FlashUnknown), bridgeUnknownMsg},
		{"an unpinned image", "firmware.install", install(strings.Repeat("0", 64), bridgeproto.Flash), bridgeUnpinnedMsg},
		{"a stock image", "firmware.install", install(pinned.Stock.SHA256, bridgeproto.Flash), bridgeUnpinnedMsg},
		{"another server", "device.set_server", map[string]any{"host": "evil.example", "transport": "https"}, bridgeServerHostMsg},
		{"another port", "device.set_server", map[string]any{"host": "yow.example:8443", "transport": "https"}, bridgeServerHostMsg},
		{"a device host on another transport", "device.set_server", map[string]any{"host": "wbs13.example.com", "transport": "http"}, bridgeServerHostMsg},
	} {
		if _, code, out := p.command(tc.command, tc.params, nil); code != 403 || errorText(out) != tc.why {
			t.Errorf("%s: %d %v", tc.name, code, out)
		}
	}
	for _, tc := range []struct {
		command string
		params  map[string]any
	}{
		{"firmware.install", install(pinned.Patched.SHA256, bridgeproto.Flash)},
		{"device.set_server", map[string]any{"host": "YOW.example:443", "transport": "https"}},
		{"device.set_server", map[string]any{"host": "wbs13.example.com", "transport": "https"}},
		{"device.set_server", map[string]any{"host": "WBS13.Example.com", "transport": "https"}},
		{"device.enroll", map[string]any{"approved": true}},
	} {
		if _, code, out := p.command(tc.command, tc.params, nil); code != 202 {
			t.Errorf("%s: %d %v", tc.command, code, out)
		}
	}
	// The administrator may send all of it.
	for _, tc := range []struct {
		command string
		params  map[string]any
	}{
		{"device.reveal_secret", nil},
		{"artifact.begin", begin},
		{"firmware.install", install(strings.Repeat("0", 64), bridgeproto.FlashUnknown)},
		{"device.set_server", map[string]any{"host": "evil.example", "transport": "https"}},
		{"artifact.read", map[string]any{"artifactId": "a", "offset": 0}},
	} {
		if _, code, out := pr.command(tc.command, tc.params, nil); code != 202 {
			t.Errorf("%s: %d %v", tc.command, code, out)
		}
	}
	for name, body := range map[string]string{"not JSON": `{`, "too big": `{"x":"` + strings.Repeat("x", 100<<10) + `"}`} {
		if code, out := ann.call(r.bridgeNode, "POST", "/bridge/commands"+of(h.ID), body); code != 400 {
			t.Error(name, code, out)
		}
	}
	r.origin("")
	if _, code, out := p.command("device.set_server", map[string]any{"host": "yow.example", "transport": "https"}, nil); code != 403 {
		t.Error("without an origin:", code, out)
	}
	if err := r.st.PutSetting(context.Background(), settingYowEnabled, valueDisabled); err != nil {
		t.Fatal(err)
	}
	if err := r.b.ReloadSettings(context.Background()); err != nil {
		t.Fatal(err)
	}
	if code, out := ann.call(r.bridgeNode, "POST", "/bridge/commands"+of(h.ID), `{}`); code != 400 || !strings.Contains(errorText(out), "Turn YOW scales on") {
		t.Error("switched off:", code, out)
	}
}

func TestTheServerAnOwnerMaySet(t *testing.T) {
	for _, tc := range []struct {
		origin, host, transport string
		ok                      bool
	}{
		{"https://yow.example", "yow.example", "https", true},
		{"https://yow.example:443", "YOW.example", "https", true},
		{"http://yow.example:80", "yow.example", "http", true},
		{"https://yow.example", "yow.example:443", "https", true},
		{"https://yow.example:8443", "yow.example:8443", "https", true},
		// YOW's bridge takes a host without a port only.
		{"https://yow.example:8443", "yow.example", "https", true},
		{"https://yow.example:8443", "yow.example:9443", "https", false},
		{"https://yow.example", "yow.example", "http", false},
		{"http://yow.example", "yow.example", "https", false},
		{"https://yow.example", "evil.yow.example", "https", false},
		{"https://yows.example", "yow\u017f.example", "https", false}, // the long s folds to s
		{"https://kyow.example", "\u212ayow.example", "https", false}, // the Kelvin sign to k
		{"", "", "https", false},
		{"://", "yow.example", "https", false},
	} {
		if got := yowOriginServer(tc.origin, tc.host, tc.transport); got != tc.ok {
			t.Error(tc, got)
		}
	}
}

// Design section 24.3 for the routes of the bridge.
func TestAnOwnerMayPointAScaleAtAConfiguredDeviceHost(t *testing.T) {
	hosts := map[string]string{"WBS13": "wbs13.example.com"}
	for _, tc := range []struct {
		origin, host, transport string
		ok                      bool
	}{
		{"https://yow.example", "wbs13.example.com", "https", true},
		{"https://yow.example", "WBS13.Example.com", "https", true},
		{"http://yow.example", "wbs13.example.com", "http", true},
		{"https://yow.example", "wbs13.example.com", "http", false},
		{"http://yow.example", "wbs13.example.com", "https", false},
		{"https://yow.example", "wbs04.example.com", "https", false},
		{"https://yow.example", "wbs13.example.com:443", "https", false},
		{"https://anything.example", "wbs13.example.com", "https", true},
		{"", "wbs13.example.com", "https", false},
		{"://", "wbs13.example.com", "https", false},
		{"https://yow.example", "wbs1\u017f.example.com", "https", false}, // the long s folds to s
	} {
		if got := yowDeviceServer(hosts, tc.origin, tc.host, tc.transport); got != tc.ok {
			t.Error(tc, got)
		}
	}
	if yowDeviceServer(nil, "https://yow.example", "wbs13.example.com", "https") {
		t.Error("no device hosts were configured")
	}
}

func TestWhoMayUseTheRoutesOfTheBridge(t *testing.T) {
	r := newOwnerRig(t, nil)
	root := r.root()
	owner, member, elsewhere, stranger := r.person("owner", true), r.person("member", true), r.person("elsewhere", true), r.person("stranger", true)
	h := r.household("Home", owner, member, elsewhere)
	r.household("Elsewhere", elsewhere)
	nobody := &bridgePerson{r: r}
	invite := func(p *bridgePerson, household int64) (int, map[string]any) {
		return p.call(r.bridgeNode, "POST", "/bridge/invitations", `{"household_id":`+strconv.FormatInt(household, 10)+`}`)
	}
	for _, tc := range []struct {
		name      string
		who       *bridgePerson
		household int64
		code      int
	}{
		{"nobody", nobody, h.ID, 401},
		{"a stranger", stranger, h.ID, 403},
		{"a member", member, h.ID, 403},
		{"a member who owns another", elsewhere, h.ID, 403},
		{"an owner of none of it", owner, h.ID + 1, 404},
		{"an owner naming none", owner, 0, 404},
		{"an owner", owner, h.ID, 200},
		{"an administrator", root, h.ID, 200},
		{"an administrator naming none", root, 0, 200},
		{"an administrator naming an unknown one", root, 999, 404},
	} {
		if code, out := invite(tc.who, tc.household); code != tc.code {
			t.Errorf("%s: %d %v, want %d", tc.name, code, out, tc.code)
		}
	}
	for _, tc := range []struct {
		method, path                               string
		nobody, stranger, member, ownerIs, adminIs int
	}{
		{"GET", "/bridge/status", 401, 403, 403, 200, 200},
		{"GET", "/bridge/recipes", 401, 403, 403, 200, 200},
		{"POST", "/bridge/revoke", 401, 403, 403, 404, 404},
		{"POST", "/bridge/commands", 401, 403, 403, 400, 400},
		{"GET", "/admin/yow/bridges", 401, 403, 403, 403, 200},
		{"POST", "/admin/yow/bridges/x/revoke", 401, 403, 403, 403, 404},
	} {
		for who, want := range map[*bridgePerson]int{nobody: tc.nobody, stranger: tc.stranger, member: tc.member, owner: tc.ownerIs, root: tc.adminIs} {
			path := tc.path
			if !strings.HasPrefix(path, "/admin/") {
				path += of(h.ID)
			}
			if code, out := who.call(r.bridgeNode, tc.method, path, ""); code != want {
				t.Errorf("%s %s by %q: %d %v, want %d", tc.method, tc.path, who.u.Username, code, out, want)
			}
		}
	}
	// The household of every other route is checked too, on its own.
	for _, path := range []string{"/bridge/status", "/bridge/recipes", "/bridge/revoke", "/bridge/commands"} {
		method := "POST"
		if path == "/bridge/status" || path == "/bridge/recipes" {
			method = "GET"
		}
		for _, tc := range []struct {
			name, query string
			who         *bridgePerson
			code        int
		}{
			{"a member who owns another", of(h.ID), elsewhere, 403},
			{"an owner naming none", "", owner, 404},
			{"an owner of none of it", of(h.ID + 1), owner, 404},
			{"an administrator naming an unknown one", of(999), root, 404},
			{"not a number", "?household=x", owner, 400},
			{"negative", "?household=-1", root, 400},
			{"two", of(h.ID) + "&household=0", root, 400},
		} {
			if code, out := tc.who.call(r.bridgeNode, method, path+tc.query, ""); code != tc.code {
				t.Errorf("%s %s by %s: %d %v, want %d", method, path, tc.name, code, out, tc.code)
			}
		}
	}
	if code, out := owner.call(r.bridgeNode, "POST", "/bridge/invitations", "nonsense"); code != 400 {
		t.Error(code, out)
	}
	// The socket, through the web process.
	refused := func(name string, p *bridgePerson, hdr http.Header, want int) {
		t.Helper()
		ws, resp, err := p.dial(r.bridgeNode, h.ID, hdr)
		if err == nil {
			ws.CloseNow()
			t.Errorf("%s: accepted", name)
		} else if resp == nil || resp.StatusCode != want {
			t.Errorf("%s: %v %v", name, resp, err)
		}
	}
	other := owner.header(r.bridgeNode)
	other.Set("Origin", "https://evil.example")
	refused("another origin", owner, other, 403)
	other = owner.header(r.bridgeNode)
	other.Del("Cookie")
	refused("nobody", owner, other, 303)
	refused("a session that is over", owner, http.Header{"Cookie": {sessionCookie + "=gone"}, "Origin": {r.web.URL}}, 303)
	refused("a member", member, member.header(r.bridgeNode), 403)
	if ws, resp, err := owner.dial(r.bridgeNode, -1, owner.header(r.bridgeNode)); err == nil || resp == nil || resp.StatusCode != 400 {
		t.Error("a household that is none:", ws, resp, err)
	}
	refused("the owner of another household", elsewhere, elsewhere.header(r.bridgeNode), 403)
	if res, err := http.Get(r.web.URL + "/bridge/ui-socket"); err != nil || res.StatusCode != 426 {
		t.Errorf("no upgrade: %v %v", res, err)
	}
	// The api checks on its own.
	req, _ := http.NewRequest("GET", r.api.URL+ownerBridgeUISocket+of(h.ID), nil)
	req.Header.Set(apiclient.HeaderService, bridgeSecret)
	req.Header.Set(apiclient.HeaderCookie, sessionCookie+"="+owner.token)
	req.Header.Set("Origin", "https://evil.example")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 403 {
		t.Errorf("at the api: %v %v", resp, err)
	}
}

// Ten invitations a day, counted across the households.
func TestAnOwnersInvitationsAreLimited(t *testing.T) {
	r := newOwnerRig(t, nil)
	ann := r.person("ann", true)
	a, b := r.household("A", ann), r.household("B", ann)
	for i := range maxBridgeInvitations {
		h := a
		if i%2 == 0 {
			h = b
		}
		if _, err := r.client.BridgeInvite(ann.ctx(), apiclient.BridgeInviteForm{HouseholdID: h.ID}); err != nil {
			t.Fatal(i, err)
		}
	}
	var apiErr *apiclient.Error
	_, err := r.client.BridgeInvite(ann.ctx(), apiclient.BridgeInviteForm{HouseholdID: a.ID})
	if !errors.As(err, &apiErr) || apiErr.Status != 429 || apiErr.Message != "Too many invitations today; try again tomorrow." {
		t.Fatal(err)
	}
}

func TestTheSecondFactorAtPairingAndRiskyCommands(t *testing.T) {
	r := newOwnerRig(t, nil)
	ctx := context.Background()
	ann, sso := r.person("ann", true), r.person("sso", false)
	h := r.household("Home", ann)
	r.join(h, ann, sso, true)
	enroll := json.RawMessage(`{"id":"a","operationId":"b","name":"device.enroll","parameters":{"approved":true},"replyTo":"u` + strconv.FormatInt(sso.u.ID, 10) + `-h` + strconv.FormatInt(h.ID, 10) + `-x"}`)

	// Neither a password nor a recent sign-in is asked for.
	if err := r.st.ExecForTests(ctx, "UPDATE sessions SET created_at = ?", time.Now().Add(-time.Hour).UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.client.BridgeInvite(sso.ctx(), apiclient.BridgeInviteForm{HouseholdID: h.ID}); err != nil {
		t.Fatal(err)
	}
	pairing := func(id string) {
		t.Helper()
		now := time.Now()
		if err := r.reg.PairBridge(ctx, yowstore.Bridge{HelperID: id, CredentialHash: id, UserID: sso.u.ID, HouseholdID: h.ID,
			CreatedAt: now, ExpiresAt: now.Add(bridgeproto.CredentialTTL), RunID: "run", RunLeaseUntil: now.Add(time.Minute)}, now); err != nil {
			t.Fatal(err)
		}
	}
	pairing("fresh")
	if _, err := r.client.BridgeCommand(sso.ctx(), h.ID, enroll); err != nil {
		t.Fatal("a risky command:", err)
	}

	// Two-step verification asks for a code first, at pairing and at a risky command.
	for _, p := range []*bridgePerson{ann, sso} {
		if err := r.st.PutPendingTOTP(ctx, p.u.ID, "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"); err != nil {
			t.Fatal(err)
		}
		if err := r.st.ConfirmTOTP(ctx, p.u.ID, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := r.client.BridgeInvite(p.ctx(), apiclient.BridgeInviteForm{HouseholdID: h.ID}); !apiclient.IsCode(err, apiclient.CodeStepUp) {
			t.Fatal(err)
		}
	}
	if err := r.client.BridgeRevoke(sso.ctx(), h.ID); err != nil {
		t.Fatal(err)
	}
	pairing("fresh-2")
	if _, err := r.client.BridgeCommand(sso.ctx(), h.ID, enroll); !apiclient.IsCode(err, apiclient.CodeStepUp) {
		t.Fatal(err)
	}
}

// Demoting, removing, leaving, and deleting a household or a user end the pairing at once: the
// bridges here send no ping that could.
func TestLosingTheRightEndsTheBridgeAtOnce(t *testing.T) {
	type world struct {
		r        *bridgeRig
		ann, ben *bridgePerson
		home     models.Household
	}
	members := func(w world, p *bridgePerson, f apiclient.HouseholdMembersForm) error {
		_, err := w.r.client.HouseholdMembers(p.ctx(), p.u.ID, w.home.ID, f)
		return err
	}
	for name, lose := range map[string]func(world) error{
		"a demotion": func(w world) error {
			return members(w, w.ann, apiclient.HouseholdMembersForm{Owner: &apiclient.HouseholdOwnerForm{UserID: w.ben.u.ID}})
		},
		"a removal": func(w world) error { return members(w, w.ann, apiclient.HouseholdMembersForm{Remove: w.ben.u.ID}) },
		"leaving": func(w world) error {
			_, err := w.r.client.HouseholdLeave(w.ben.ctx(), w.ben.u.ID, w.home.ID)
			return err
		},
		"the household's end": func(w world) error {
			_, err := w.r.client.DeleteHousehold(w.ann.ctx(), w.ann.u.ID, w.home.ID)
			return err
		},
		"the account's end": func(w world) error {
			code, out := w.r.root().call(w.r.bridgeNode, "DELETE", "/admin/users/"+strconv.FormatInt(w.ben.u.ID, 10), "")
			if code != 200 {
				return errors.New(errorText(out))
			}
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newOwnerRig(t, nil)
			w := world{r: r, ann: r.person("ann", true), ben: r.person("ben", true)}
			w.home = r.household("Home", w.ann)
			r.join(w.home, w.ann, w.ben, true)
			_, ben := r.quietBridge(w.ben, w.home.ID)
			_, ann := r.quietBridge(w.ann, w.home.ID)
			if err := lose(w); err != nil {
				t.Fatal(err)
			}
			if got := r.ended(ben); got != bridgeproto.CloseRevoked {
				t.Fatalf("closed with %d", got)
			}
			if name == "the household's end" {
				if got := r.ended(ann); got != bridgeproto.CloseRevoked {
					t.Fatalf("closed with %d", got)
				}
			} else if !w.ann.connected(r.bridgeNode, w.home.ID) {
				t.Error("the other owner's bridge went too")
			}
		})
	}
	t.Run("an administrator keeps theirs until they are none", func(t *testing.T) {
		r := newOwnerRig(t, nil)
		ann, second := r.person("ann", true), r.person("second", true)
		if err := r.st.SetUserRole(context.Background(), second.u.ID, models.RoleAdmin); err != nil {
			t.Fatal(err)
		}
		home := r.household("Home", ann)
		r.join(home, ann, second, true)
		_, s := r.quietBridge(second, home.ID)
		if _, err := r.client.HouseholdLeave(second.ctx(), second.u.ID, home.ID); err != nil {
			t.Fatal(err)
		}
		if !second.connected(r.bridgeNode, home.ID) {
			t.Fatal("an administrator lost the pairing by leaving")
		}
		root := r.root()
		if code, out := root.call(r.bridgeNode, "POST", "/admin/users/"+strconv.FormatInt(second.u.ID, 10)+"/role", `{"role":"user"}`); code != 200 {
			t.Fatal(code, out)
		}
		if got := r.ended(s); got != bridgeproto.CloseRevoked {
			t.Fatalf("closed with %d", got)
		}
	})
	t.Run("a command finds what a hook missed", func(t *testing.T) {
		r := newOwnerRig(t, nil)
		ctx := context.Background()
		ann, ben := r.person("ann", true), r.person("ben", true)
		home := r.household("Home", ann)
		r.join(home, ann, ben, true)
		r.household("Ben's", ben)
		_, s := r.quietBridge(ben, home.ID)
		if err := r.st.SetHouseholdMemberOwner(ctx, ann.u.ID, home.ID, ben.u.ID, false); err != nil {
			t.Fatal(err)
		}
		if code, out := ben.call(r.bridgeNode, "POST", "/bridge/commands"+of(home.ID), `{"id":"a","operationId":"b","name":"device.probe","parameters":{}}`); code != 403 || errorText(out) != householdNotOwnerMsg {
			t.Fatal(code, out)
		}
		if got := r.ended(s); got != bridgeproto.CloseRevoked {
			t.Fatalf("closed with %d", got)
		}
	})
}

// An owner's panel is closed once its person owns no household.
func TestAnOwnersPanelClosesWithTheRight(t *testing.T) {
	r := newOwnerRig(t, func(tm *bridgebackend.Timings) { tm.Recheck = 20 * time.Millisecond })
	ann, ben := r.person("ann", true), r.person("ben", true)
	home := r.household("Home", ann)
	r.join(home, ann, ben, true)
	p := ben.panel(r.bridgeNode, home.ID)
	if err := r.st.SetHouseholdMemberOwner(context.Background(), ann.u.ID, home.ID, ben.u.ID, false); err != nil {
		t.Fatal(err)
	}
	for range p.msgs {
	}
	if p.closedAs != websocket.StatusPolicyViolation {
		t.Errorf("closed with %d", p.closedAs)
	}
}

// The single process carries an owner's socket without the network.
func TestTheSingleProcessCarriesTheOwnersSocket(t *testing.T) {
	r := newOwnerRig(t, nil)
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	h := r.b.InternalHandler()
	client, err := apiclient.New("http://backend.internal", &http.Client{Transport: apiclient.InProcess(h)}, bridgeSecret)
	if err != nil {
		t.Fatal(err)
	}
	f, err := frontend.NewFrontend(client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	f.SetSocketHandler(h)
	n := r.bridgeNode
	n.web = httptest.NewServer(f.Handler())
	t.Cleanup(n.web.Close)
	ann.panel(n, home.ID)
}

// The sockets of the panels hold no slot of the api's budget.
func TestPanelSocketsAreOutsideTheBudgetOfTheApi(t *testing.T) {
	st := newBridgeRig(t).st
	b, err := NewBackend(st, testBody(st))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	for path, skipped := range map[string]bool{ownerBridgeUISocket: true, ownerBridgePrefix + "/status": false} {
		if got := b.internalBudget.Skip(httptest.NewRequest("GET", path, nil)); got != skipped {
			t.Error(path, got)
		}
	}
}

func TestOldRelayRowsAreRemovedByMaintenance(t *testing.T) {
	r := newBridgeRig(t)
	ctx := context.Background()
	old, every := relayMessageLife, relayPurgeEvery
	t.Cleanup(func() { relayMessageLife, relayPurgeEvery = old, every })
	relayPurgeEvery = 5 * time.Millisecond
	b, err := NewBackend(r.st, testBody(r.st))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	rows := func() int {
		got, err := r.st.ReadRelayMessages(ctx, "yow-bridge:h", "up", 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	relayMessageLife = time.Hour
	b.startRelayMaintenance()
	if _, err := r.st.AppendRelayMessage(ctx, "yow-bridge:h", "up", "x"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if rows() != 1 {
		t.Fatal("a row that may still be read is gone")
	}
	if err := r.st.ExecForTests(ctx, "UPDATE relay_messages SET created_at = ?", time.Now().Add(-2*time.Hour).UTC()); err != nil {
		t.Fatal(err)
	}
	r.wait("the old row to go", func() bool { return rows() == 0 })
	breakTable(t, r.st, "relay_messages")
	b.purgeRelay(ctx) // logged, no panic
}

func TestTheOwnersRoutesAnswerCleanlyWhenTheStoreFails(t *testing.T) {
	r := newOwnerRig(t, nil)
	ctx := context.Background()
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	f := &adminFaults{calls: map[string]int{}, from: map[string]int{}}
	faulty := ownerFaults{bridgeFaults{r.reg, r.st, f}}
	b, err := NewBackend(faulty, testBody(r.st), WithYOW(faulty, r.reg), WithWSM02(r.mats, r.mats))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	b.SetServiceSecrets(bridgeSecret)
	if err := b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	setBaseURL(t, b, "https://dexa.example")
	api := httptest.NewServer(b.InternalHandler())
	t.Cleanup(api.Close)
	n := r.bridgeNode
	n.api = api
	b.internalBudget = nil
	now := time.Now()
	if err := r.reg.PairBridge(ctx, yowstore.Bridge{HelperID: "h", CredentialHash: "h", UserID: ann.u.ID, HouseholdID: home.ID,
		CreatedAt: now, ExpiresAt: now.Add(time.Hour)}, now); err != nil {
		t.Fatal(err)
	}
	probe := `{"id":"a","operationId":"b","name":"device.probe","parameters":{}}`
	enroll := `{"id":"a","operationId":"b","name":"device.enroll","parameters":{"approved":true}}`
	invite := `{"household_id":` + strconv.FormatInt(home.ID, 10) + `,"current":"` + testPassword + `"}`
	root := r.root()
	for _, tc := range []struct {
		who                *bridgePerson
		fail               string
		at                 int
		method, path, body string
	}{
		{ann, "ListUserHouseholdMemberships", 1, "GET", "/bridge/status" + of(home.ID), ""},
		{ann, "GetHouseholdMember", 1, "POST", "/bridge/invitations", invite},
		{root, "GetHousehold", 1, "POST", "/bridge/invitations", invite},
		{ann, "BridgeOfUser", 1, "POST", "/bridge/commands" + of(home.ID),
			strings.Replace(probe, `{}`, `{},"replyTo":"u`+strconv.FormatInt(ann.u.ID, 10)+`-h`+strconv.FormatInt(home.ID, 10)+`-x"`, 1)},
		{ann, "GetHouseholdMember", 1, "POST", "/bridge/commands" + of(home.ID), probe},
		{root, "GetTOTP", 1, "POST", "/bridge/commands" + of(home.ID), enroll},
		{ann, "BridgeOfUser", 1, "POST", "/bridge/revoke" + of(home.ID), ""},
		{ann, "ListBridges", 1, "GET", "/bridge/status" + of(home.ID), ""},
		{ann, "GetHousehold", 1, "GET", "/bridge/status" + of(home.ID), ""},
		{root, "ListBridges", 1, "GET", "/admin/yow/bridges", ""},
		{root, "ListUsers", 1, "GET", "/admin/yow/bridges", ""},
		{root, "ListHouseholds", 1, "GET", "/admin/yow/bridges", ""},
		{root, "BridgeOfUser", 1, "GET", "/admin/yow/bridges", ""},
	} {
		f.set(tc.fail, tc.at)
		if code, out := tc.who.call(n, tc.method, tc.path, tc.body); code != 500 {
			t.Errorf("%s %s without %s: %d %v", tc.method, tc.path, tc.fail, code, out)
		}
	}
	// What ends a pairing only logs a failure: the next ping asks again.
	for _, fail := range []string{"ListBridges", "GetUser"} {
		f.set(fail, 1)
		b.yowDropBridge(ctx, ann.u.ID)
	}
	f.set("ListBridges", 1)
	b.yowRevokeUserBridge(ctx, ann.u.ID)
	for _, fail := range []string{"ListBridges", "RevokeBridge"} {
		f.set(fail, 1)
		b.yowDropHouseholdBridges(ctx, home.ID)
	}
	f.set("", 0)
	if _, err := r.reg.BridgeOfUser(ctx, ann.u.ID, home.ID, time.Now()); err != nil {
		t.Fatal("the pairing went despite the failures:", err)
	}
	// Without the YOW tables there is nothing to end.
	plain, err := NewBackend(r.st, testBody(r.st))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(plain.Close)
	plain.yowDropBridge(ctx, ann.u.ID)
	plain.yowRevokeUserBridge(ctx, ann.u.ID)
	plain.yowDropHouseholdBridges(ctx, home.ID)

	// A member of the household who is no owner of it, and a deleted one, may have no bridge.
	if ok, err := b.yowBridgeAllowed(ctx, ann.u.ID, home.ID+100); ok || err != nil {
		t.Error(ok, err)
	}
	f.set("GetHouseholdMember", 1)
	if ok, err := b.yowBridgeAllowed(ctx, ann.u.ID, home.ID); ok || err == nil {
		t.Error(ok, err)
	}
}

// ownerFaults adds the calls that the owners' routes make to those bridgeFaults fails.
type ownerFaults struct{ bridgeFaults }

func (o ownerFaults) ListUserHouseholdMemberships(ctx context.Context, id int64) ([]models.HouseholdMember, error) {
	if err := o.f.hit("ListUserHouseholdMemberships"); err != nil {
		return nil, err
	}
	return o.Store.ListUserHouseholdMemberships(ctx, id)
}

func (o ownerFaults) GetHouseholdMember(ctx context.Context, h, u int64) (models.HouseholdMember, error) {
	if err := o.f.hit("GetHouseholdMember"); err != nil {
		return models.HouseholdMember{}, err
	}
	return o.Store.GetHouseholdMember(ctx, h, u)
}

func (o ownerFaults) GetHousehold(ctx context.Context, id int64) (models.Household, error) {
	if err := o.f.hit("GetHousehold"); err != nil {
		return models.Household{}, err
	}
	return o.Store.GetHousehold(ctx, id)
}

func (o ownerFaults) ListHouseholds(ctx context.Context) ([]models.Household, error) {
	if err := o.f.hit("ListHouseholds"); err != nil {
		return nil, err
	}
	return o.Store.ListHouseholds(ctx)
}

func (o ownerFaults) ListUsers(ctx context.Context) ([]models.User, error) {
	if err := o.f.hit("ListUsers"); err != nil {
		return nil, err
	}
	return o.Store.ListUsers(ctx)
}

func (o ownerFaults) GetTOTP(ctx context.Context, id int64) (models.TOTP, error) {
	if err := o.f.hit("GetTOTP"); err != nil {
		return models.TOTP{}, err
	}
	return o.Store.GetTOTP(ctx, id)
}

func (o ownerFaults) ListBridges(ctx context.Context) ([]yowstore.Bridge, error) {
	if err := o.f.hit("ListBridges"); err != nil {
		return nil, err
	}
	return o.Registry.ListBridges(ctx)
}

var _ store.Store = ownerFaults{}

// The administrator's own panel closes when they are no administrator any more.
func TestTheAdministratorsPanelClosesWithTheRole(t *testing.T) {
	r := newOwnerRig(t, func(tm *bridgebackend.Timings) { tm.Recheck = 20 * time.Millisecond })
	second := r.person("second", true)
	if err := r.st.SetUserRole(context.Background(), second.u.ID, models.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	p := r.panel(r.bridgeNode)
	if err := r.st.SetUserRole(context.Background(), r.admin.ID, models.RoleUser); err != nil {
		t.Fatal(err)
	}
	for range p.msgs {
	}
	if p.closedAs != websocket.StatusPolicyViolation {
		t.Errorf("closed with %d", p.closedAs)
	}
}

// The other owners are told of a pairing, a change of firmware or server, and an enrolment.
func TestTheOtherOwnersAreToldWhatABridgeDoes(t *testing.T) {
	r := newOwnerRig(t, nil)
	ctx := context.Background()
	ann, ben, mem := r.person("ann", true), r.person("ben", true), r.person("mem", true)
	home := r.household("Home", ann, mem)
	r.join(home, ann, ben, true)
	notices := func(p *bridgePerson) string {
		t.Helper()
		all, err := r.st.ListDeviceNotices(ctx, p.u.ID, false, 100)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, n := range all {
			out = append(out, n.Text)
		}
		return strings.Join(out, "\n")
	}
	count := func(p *bridgePerson, text string) int { return strings.Count(notices(p), text) }
	sim, _ := r.bridge()
	sim.SetFirmware(103)
	p := ann.panel(r.bridgeNode, home.ID)
	ann.pair(r.bridgeNode, sim, home.ID)
	r.serve(sim)
	p.connected()
	if count(ben, `ann connected a setup bridge for the household "Home".`) != 1 {
		t.Fatal("pairing:", notices(ben))
	}
	found := p.run("device.scan.start", map[string]any{"model": "WBS06"})["result"].(map[string]any)["candidates"].([]any)
	p.device = found[0].(map[string]any)["deviceId"].(string)
	p.gen = p.run("device.connect", nil)["result"].(map[string]any)["connectionGeneration"]
	p.run("device.probe", nil)
	server := map[string]any{"host": "yow.example", "transport": "https"}
	p.run("device.set_server", server, nil)
	p.run("device.set_server", server, nil)
	const changed = `ann asked their setup bridge to change the server of a scale of the household "Home".`
	if count(ben, changed) != 1 {
		t.Fatal("set_server, once for the same:", notices(ben))
	}
	for _, f := range yowprofile.Firmwares() {
		p.command("firmware.install", map[string]any{"artifactId": "a", "sha256": f.Patched.SHA256, "confirmation": "FLASH"}, nil)
		break
	}
	if count(ben, `to install firmware on a scale of the household "Home".`) != 1 {
		t.Fatal("install:", notices(ben))
	}
	for range 2 {
		p.run("device.enroll", map[string]any{"approved": true, "label": "Bathroom"}, nil)
	}
	for _, want := range []string{`ann added the scale "Bathroom" to the household "Home".`, `ann set up the scale "Bathroom" of the household "Home" again.`} {
		if count(ben, want) != 1 {
			t.Fatal(want, notices(ben))
		}
	}
	if notices(ann) != "" || strings.Contains(notices(mem), "setup bridge") || strings.Contains(notices(mem), "Bathroom") {
		t.Fatal("only the other owners:", notices(ann), notices(mem))
	}
	// An administrator is not named.
	root := r.root()
	other, _ := r.bridge()
	root.pair(r.bridgeNode, other, home.ID)
	if count(ben, "An administrator connected a setup bridge") != 1 {
		t.Fatal(notices(ben))
	}
}

// The reserved sockets are the administrators'.
func TestTheReservedSocketsAreForAdministrators(t *testing.T) {
	r := newBridgeRig(t)
	ann := r.person("ann", true)
	ctx := context.Background()
	for id, want := range map[int64]bool{r.admin.ID: true, ann.u.ID: false, ann.u.ID + 99: false} {
		if got := r.b.yowBridgeReserved(ctx, id); got != want {
			t.Error(id, got)
		}
	}
}

// The rest of an upload, and reading an image, ask for the code.
func TestTheRestOfATransferAsksForTheCode(t *testing.T) {
	r := newOwnerRig(t, nil)
	ctx := context.Background()
	root := r.root()
	if err := r.st.PutPendingTOTP(ctx, root.u.ID, "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"); err != nil {
		t.Fatal(err)
	}
	if err := r.st.ConfirmTOTP(ctx, root.u.ID, 1); err != nil {
		t.Fatal(err)
	}
	for name, params := range map[string]string{
		"artifact.read":    `{"artifactId":"a","offset":0}`,
		"artifact.chunk":   `{"transferId":"t","offset":0,"dataBase64":"eA=="}`,
		"artifact.finish":  `{"transferId":"t"}`,
		"artifact.discard": `{}`,
	} {
		_, err := r.client.BridgeCommand(root.ctx(), 0, json.RawMessage(`{"id":"a","operationId":"b","name":"`+name+`","parameters":`+params+`}`))
		if !apiclient.IsCode(err, apiclient.CodeStepUp) {
			t.Error(name, err)
		}
	}
}

// What is told is best effort: a failure is only logged.
func TestTellingTheOwnersSurvivesAFailingStore(t *testing.T) {
	r := newOwnerRig(t, nil)
	ctx := context.Background()
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	f := &adminFaults{calls: map[string]int{}, from: map[string]int{}}
	faulty := ownerFaults{bridgeFaults{r.reg, r.st, f}}
	b, err := NewBackend(faulty, testBody(r.st), WithYOW(faulty, r.reg), WithWSM02(r.mats, r.mats))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	for _, fail := range []string{"GetUser", "GetHousehold"} {
		f.set(fail, 1)
		b.yowTellPaired(ctx, ann.u.ID, home.ID)
	}
	req := httptest.NewRequest("POST", "/", nil)
	cmd := bridgeproto.Command{Name: bridgeproto.CmdSetServer, Parameters: json.RawMessage(`{}`)}
	now := time.Now()
	if err := r.reg.PairBridge(ctx, yowstore.Bridge{HelperID: "h", CredentialHash: "h", UserID: ann.u.ID, HouseholdID: home.ID,
		CreatedAt: now, ExpiresAt: now.Add(time.Hour)}, now); err != nil {
		t.Fatal(err)
	}
	f.set("AddAuditEventCapped", 1)
	b.yowTellOfCommand(req, ann.u, home.ID, cmd) // told when in doubt
}

// web makes a call of the set-up wizard, through the web process of n.
func (p *bridgePerson) web(n bridgeNode, method, path, body string) (int, map[string]any) {
	t := p.r.t
	t.Helper()
	req, err := http.NewRequest(method, n.web.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = p.header(n)
	req.Header.Set("Content-Type", "application/json")
	resp, err := noRedirectClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

// An owner sets a scale up with nothing but the routes of the wizard's page.
func TestAnOwnerSetsAScaleUpThroughTheRoutesOfTheWizard(t *testing.T) {
	patched := testPins(t)
	r := newOwnerRig(t, nil)
	storeImages(t, r.reg, patched)
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	n := r.bridgeNode
	sim, _ := r.bridge()
	p := ann.panel(n, home.ID)
	p.send = func(body string) (int, map[string]any) {
		return ann.web(n, "POST", "/bridge/commands"+of(home.ID), body)
	}

	code, inv := ann.web(n, "POST", "/bridge/invitations", `{"household_id":`+strconv.FormatInt(home.ID, 10)+`}`)
	if code != 200 {
		t.Fatalf("invitation: %d %v", code, inv)
	}
	if inv["type"] != sharedbridge.InvitationType {
		t.Fatalf("the invitation: %v", inv)
	}
	raw, _ := json.Marshal(inv)
	if err := sim.Pair(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	r.serve(sim)
	p.connected()
	if code, st := ann.web(n, "GET", "/bridge/status"+of(home.ID), ""); code != 200 || st["helperId"] != sim.HelperID ||
		st["householdId"] != float64(home.ID) || st["origin"] != ownerOrigin || st["enabled"] != true {
		t.Fatalf("status: %d %v", code, st)
	}
	found := p.run("device.scan.start", map[string]any{"model": "WBS06"})["result"].(map[string]any)["candidates"].([]any)
	p.device = found[0].(map[string]any)["deviceId"].(string)
	p.gen = p.run("device.connect", nil)["result"].(map[string]any)["connectionGeneration"]
	p.run("device.probe", nil)
	image, _ := p.run("firmware.generate", map[string]any{"model": "WBS13"})["result"].(map[string]any)
	if m := p.run("firmware.install", map[string]any{"artifactId": image["artifactId"], "sha256": image["sha256"], "confirmation": "FLASH"}); m["kind"] != "result" {
		t.Fatalf("install: %v", m)
	}
	p.gen = p.run("bridge.describe", nil)["result"].(map[string]any)["connectionGeneration"] // the scale restarted
	p.run("device.probe", nil)
	enrol := map[string]any{"approved": true, "label": "Bathroom"}
	if m := p.run("device.enroll", enrol, nil); m["kind"] != "result" {
		t.Fatalf("%v", m)
	}
	if scales, err := r.reg.ListScales(context.Background()); err != nil || len(scales) != 1 {
		t.Fatalf("%+v %v", scales, err)
	} else if dev, err := r.st.GetSharedDevice(context.Background(), scales[0].DeviceID); err != nil || dev.HouseholdID != home.ID {
		t.Fatalf("%+v %v", dev, err)
	}
	if code, out := ann.web(n, "POST", "/bridge/revoke"+of(home.ID), `{}`); code != 200 {
		t.Fatalf("revoke: %d %v", code, out)
	}
}

// One person who owns two households keeps a bridge for each, both connected, on two instances:
// each sets up its own scale, and nothing of one reaches the panel of the other. Losing one
// household ends its bridge and panel only; deleting the account ends all.
func TestOnePersonKeepsABridgeForEachHousehold(t *testing.T) {
	r := newOwnerRig(t, func(tm *bridgebackend.Timings) { tm.Recheck = 20 * time.Millisecond })
	other := r.node()
	ann, ben := r.person("ann", true), r.person("ben", true)
	home, cabin := r.household("Home", ben, ann), r.household("Cabin", ann)
	if err := r.st.SetHouseholdMemberOwner(context.Background(), ben.u.ID, home.ID, ann.u.ID, true); err != nil {
		t.Fatal(err)
	}

	type setup struct {
		house     models.Household
		at        bridgeNode // of the bridge
		mac, ssid string
		sim       *bridgesim.Bridge
		served    *served
		p         *panel
	}
	sets := []*setup{
		{house: home, at: r.bridgeNode, mac: "24:E4:2F:AA:00:01", ssid: "home-network"},
		{house: cabin, at: other, mac: "24:E4:2F:BB:00:02", ssid: "cabin-network"},
	}
	for _, s := range sets {
		scale, err := scalesim.New(scalesim.WBS13, s.mac, flowSecret)
		if err != nil {
			t.Fatal(err)
		}
		s.sim = bridgesim.New(scale)
		s.sim.PingInterval = 250 * time.Millisecond
		s.sim.SetFirmware(103)
		s.p = ann.panel(r.bridgeNode, s.house.ID)
		ann.pair(s.at, s.sim, s.house.ID)
		s.served = r.serve(s.sim)
		s.p.connected()
	}
	result := func(p *panel, name string, params map[string]any, extra ...map[string]any) map[string]any {
		t.Helper()
		m := p.run(name, params, extra...)
		if m["kind"] != "result" {
			t.Fatalf("%s: %v", name, m)
		}
		res, _ := m["result"].(map[string]any)
		return res
	}
	for _, s := range sets {
		found := result(s.p, "device.scan.start", map[string]any{"model": "WBS06"})["candidates"].([]any)
		s.p.device = found[0].(map[string]any)["deviceId"].(string)
		s.p.gen = result(s.p, "device.connect", nil)["connectionGeneration"]
		result(s.p, "device.probe", nil)
		result(s.p, "device.set_server", map[string]any{"host": "yow.example", "transport": "https"}, nil)
		result(s.p, "device.connect_wifi", map[string]any{"ssid": s.ssid, "password": "wifi-battery-staple"})
		result(s.p, "device.enroll", map[string]any{"approved": true, "label": s.house.Name + " scale"}, nil)
	}
	for i, s := range sets {
		sc, err := r.reg.ScaleByMAC(context.Background(), strings.ReplaceAll(s.mac, ":", ""))
		if err != nil {
			t.Fatal(err)
		}
		dev, err := r.st.GetSharedDevice(context.Background(), sc.DeviceID)
		if err != nil || dev.HouseholdID != s.house.ID {
			t.Fatalf("%+v %v", dev, err)
		}
		not := sets[1-i]
		for _, foreign := range []string{not.sim.HelperID, strings.ReplaceAll(not.mac, ":", ""), not.ssid, not.house.Name + " scale", not.p.id} {
			if strings.Contains(s.p.all(), foreign) {
				t.Errorf("%s was told %q", s.house.Name, foreign)
			}
		}
		st, err := r.client.BridgeStatus(ann.ctx(), s.house.ID)
		if err != nil || st.HelperID != s.sim.HelperID || st.HouseholdID != s.house.ID || len(st.Paired) != 2 {
			t.Fatalf("status: %+v %v", st, err)
		}
		for _, x := range st.Paired {
			if !x.Connected || (x.HouseholdID != home.ID || x.Household != "Home") && (x.HouseholdID != cabin.ID || x.Household != "Cabin") {
				t.Errorf("paired: %+v", x)
			}
		}
		// The panel of one household commands nothing of the other's.
		body := `{"id":"x","operationId":"y","name":"device.probe","parameters":{},"replyTo":"` + not.p.id + `"}`
		if code, out := ann.call(r.bridgeNode, "POST", "/bridge/commands"+of(s.house.ID), body); code != 409 {
			t.Error("with the other panel:", code, out)
		}
	}

	// Demoted in Home: that bridge and panel go, those of the cabin stay.
	if err := r.st.SetHouseholdMemberOwner(context.Background(), ben.u.ID, home.ID, ann.u.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := r.ended(sets[0].served); got != bridgeproto.CloseRevoked {
		t.Fatalf("closed with %d", got)
	}
	for range sets[0].p.msgs {
	}
	if !ann.connected(r.bridgeNode, cabin.ID) {
		t.Fatal("the cabin's bridge went too")
	}
	result(sets[1].p, "bridge.describe", nil)
	if br, err := r.reg.ListBridges(context.Background()); err != nil || len(br) != 2 {
		t.Fatal(br, err)
	}

	// A new pairing for the cabin ends nothing of another household; deleting the account ends all.
	third := r.household("Third", ann)
	_, s := r.quietBridge(ann, third.ID)
	if !ann.connected(r.bridgeNode, cabin.ID) {
		t.Fatal("pairing a third ended the cabin's")
	}
	if code, out := r.root().call(r.bridgeNode, "DELETE", "/admin/users/"+strconv.FormatInt(ann.u.ID, 10), ""); code != 200 {
		t.Fatal(code, out)
	}
	for _, s := range []*served{sets[1].served, s} {
		if got := r.ended(s); got != bridgeproto.CloseRevoked {
			t.Fatalf("closed with %d", got)
		}
	}
}
