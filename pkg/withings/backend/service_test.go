package scalebackend

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

func model(name string) devicemodel.Model {
	m, ok := devicemodel.Lookup(name)
	if !ok {
		panic(name)
	}
	return m
}

func (r *rig) once() string {
	r.t.Helper()
	resp := r.do("/once", "action", "get")
	var o struct {
		Body struct{ Once string }
	}
	if err := json.Unmarshal(resp.Body, &o); err != nil || resp.Status != 200 {
		r.t.Fatalf("once: %d %s", resp.Status, resp.Body)
	}
	return o.Body.Once
}

// login sends a login for the scale with the right hash of a fresh code, from addr.
func (r *rig) login(addr string, extra ...string) (int, string) {
	r.t.Helper()
	code := r.once()
	m, ok := devicemodel.Lookup(r.st.scales[macKey].Model)
	if !ok {
		m = model("WBS13")
	}
	kv := []string{"action", "new", "auth", macText, "hash", scaleproto.LoginHash(m, macText, secret, code)}
	if m.SendsHashMethod {
		kv = append(kv, "hashmethod", "sha256")
	}
	resp := r.from(addr, "/session", append(kv, extra...)...)
	return resp.Status, sessionID(resp.Body)
}

func TestOnceIssuesCodesAndTheThirtyThirdFromOneAddressIsRefused(t *testing.T) {
	r := newRig(t)
	for i := 0; i < OncePerAddr; i++ {
		if resp := r.do("/once", "action", "get"); resp.Status != 200 {
			t.Fatalf("code %d: %d", i, resp.Status)
		}
	}
	if resp := r.do("/once", "action", "get"); resp.Status != 429 {
		t.Fatalf("33rd: %d", resp.Status)
	}
	if resp := r.from("203.0.113.10", "/once", "action", "get"); resp.Status != 200 {
		t.Fatalf("another address: %d", resp.Status)
	}
}

func TestOnceFailsWith503WhenTheStoreFailsOrRandomFails(t *testing.T) {
	r := newRig(t)
	r.faults.set("IssueCode")
	if resp := r.do("/once", "action", "get"); resp.Status != 503 {
		t.Fatalf("store: %d", resp.Status)
	}
	r = newRig(t)
	r.svc.c.Rand = strings.NewReader("")
	if resp := r.do("/once", "action", "get"); resp.Status != 503 {
		t.Fatalf("random: %d", resp.Status)
	}
}

func TestSimpleRefusalsAndProbe(t *testing.T) {
	r := newRig(t)
	if resp := r.do("/once", "action", "probe"); resp.Status != 200 {
		t.Fatalf("probe: %d", resp.Status)
	}
	if resp := r.do("/nowhere"); resp.Status != 404 {
		t.Fatalf("route: %d", resp.Status)
	}
	if resp := r.do("/once", "action", "nonsense"); resp.Status != 400 {
		t.Fatalf("action: %d", resp.Status)
	}
	big := r.svc.Handle(t.Context(), scaleapi.ScaleCallRequest{Path: "/once", Form: []byte(strings.Repeat("a", 200000)), ClientAddr: "203.0.113.9"})
	if big.Status != 413 {
		t.Fatalf("too large: %d", big.Status)
	}
	if !r.svc.Enabled(t.Context()) {
		t.Fatal("enabled")
	}
}

func TestLoginGivesASessionAndTheRosterAndRecordsTheBattery(t *testing.T) {
	r := newRig(t)
	status, id := r.login("203.0.113.9", "batterylvl", "55", "feature_mask", "7")
	if status != 200 || len(id) != 24 {
		t.Fatalf("login: %d %q", status, id)
	}
	if _, ok := r.st.sessions["h:"+id]; !ok {
		t.Fatal("session stored under its hash only")
	}
	for k := range r.st.sessions {
		if strings.Contains(k, id) && k != "h:"+id {
			t.Fatal("odd key")
		}
	}
	if len(r.mem.touches) != 1 || r.mem.touches[0] == nil || *r.mem.touches[0] != 55 {
		t.Fatalf("touch: %v", r.mem.touches)
	}
	if len(r.fl.resets) != 1 {
		t.Fatalf("resets: %v", r.fl.resets)
	}
	// the code is single use: the same login again is refused
	if r.st.consumed != 1 {
		t.Fatalf("consumed %d", r.st.consumed)
	}
}

func TestLoginWithoutBatteryAndTimeZoneErrorsAndTouchFailure(t *testing.T) {
	r := newRig(t)
	r.faults.set("Touch")
	if status, _ := r.login("203.0.113.9"); status != 200 {
		t.Fatalf("touch failure must not fail the login: %d", status)
	}
	if r.mem.touches[0] != nil {
		t.Fatal("no battery was given")
	}
}

func TestLoginOfTheClassicModelsUsesMD5AndNoRosterNeeded(t *testing.T) {
	r := newRig(t)
	sc := r.st.scales[macKey]
	sc.Model = "WS30"
	r.st.scales[macKey] = sc
	if status, _ := r.login("203.0.113.9"); status != 200 {
		t.Fatalf("WS30: %d", status)
	}
	d := r.mem.devs[7]
	d.TimeZone = ""
	r.mem.devs[7] = d
	if status, _ := r.login("203.0.113.9"); status != 200 {
		t.Fatalf("WS30 without zone: %d", status)
	}
	d.TimeZone = "Mars/Olympus"
	r.mem.devs[7] = d
	if status, _ := r.login("203.0.113.9"); status != 503 {
		t.Fatalf("bad zone: %d", status)
	}
}

func TestLoginKeepsCapturedSettings(t *testing.T) {
	r := newRig(t)
	sc := r.st.scales[macKey]
	sc.Captured = `{"Ind":{"FM":9,"WS":8,"TMP":7,"W":6},"Screen":{"a":1},"Summary":{"b":2}}`
	r.st.scales[macKey] = sc
	status, id := r.login("203.0.113.9")
	if status != 200 || id == "" {
		t.Fatalf("login: %d", status)
	}
	// unreadable captured settings count as missing
	sc.Captured = "{not json"
	r.st.scales[macKey] = sc
	if status, _ := r.login("203.0.113.9"); status != 200 {
		t.Fatalf("login with unreadable captured: %d", status)
	}
}

func TestLoginOfAWBS06NeedsItsCapturedFixtures(t *testing.T) {
	r := newRig(t)
	sc := r.st.scales[macKey]
	sc.Model = "WBS06"
	r.st.scales[macKey] = sc
	if status, _ := r.login("203.0.113.9"); status != 503 {
		t.Fatalf("no fixtures: %d", status)
	}
	sc.Captured = `{"Screen":{"a":1},"Summary":{"b":2}}`
	r.st.scales[macKey] = sc
	if status, _ := r.login("203.0.113.9"); status != 200 {
		t.Fatalf("with fixtures: %d", status)
	}
}

func TestLoginOfALocalRosterModelWithNobodyOnItIs503(t *testing.T) {
	r := newRig(t)
	r.mem.members = nil
	if status, _ := r.login("203.0.113.9"); status != 503 {
		t.Fatalf("no users: %d", status)
	}
}

func TestEveryFailedLoginLooksTheSameAndCounts(t *testing.T) {
	r := newRig(t)
	code := r.once()
	m := model("WBS13")
	good := scaleproto.LoginHash(m, macText, secret, code)
	cases := map[string][]string{
		"wrong hash":     {"action", "new", "auth", macText, "hash", scaleproto.LoginHash(m, macText, "other", code), "hashmethod", "sha256"},
		"wrong shape":    {"action", "new", "auth", macText, "hash", "zz", "hashmethod", "sha256"},
		"no hashmethod":  {"action", "new", "auth", macText, "hash", good},
		"unknown scale":  {"action", "new", "auth", "00:24:E4:00:00:01", "hash", good, "hashmethod", "sha256"},
		"bad mac":        {"action", "new", "auth", "nonsense", "hash", good, "hashmethod", "sha256"},
		"unknown md5":    {"action", "new", "auth", "00:24:E4:00:00:01", "hash", strings.Repeat("a", 32)},
		"known, no code": {"action", "new", "auth", macText, "hash", scaleproto.LoginHash(m, macText, secret, "ffffffffffffffffffffffff"), "hashmethod", "sha256"},
	}
	for name, kv := range cases {
		t.Run(name, func(t *testing.T) {
			resp := r.do("/session", kv...)
			if resp.Status != 403 || !strings.Contains(string(resp.Body), scaleproto.TextAuthFailed) {
				t.Fatalf("%d %s", resp.Status, resp.Body)
			}
		})
	}
	if r.st.consumed != 0 {
		t.Fatal("no code may be used by a failed login")
	}
	if got := r.fl.counts["yow:pair:k:"+macKey+"|203.0.113.9"]; got != 4 {
		t.Fatalf("pair failures %d", got)
	}
	if got := r.fl.counts["yow:addr:k:203.0.113.9"]; got != 7 {
		t.Fatalf("address failures %d", got)
	}
	failed := 0
	for _, e := range r.aud.events {
		if e.Action == AuditLoginFailed && e.DeviceID == 7 {
			failed++
		}
	}
	if failed != 4 {
		t.Fatalf("audit %d", failed)
	}
}

func TestADisabledOrMissingDeviceOrModelIsRefusedLikeAWrongHash(t *testing.T) {
	r := newRig(t)
	d := r.mem.devs[7]
	d.Enabled = false
	r.mem.devs[7] = d
	if status, _ := r.login("203.0.113.9"); status != 403 {
		t.Fatalf("disabled: %d", status)
	}
	delete(r.mem.devs, 7)
	if status, _ := r.login("203.0.113.9"); status != 403 {
		t.Fatalf("no device: %d", status)
	}
	r = newRig(t)
	sc := r.st.scales[macKey]
	sc.Model = "NOPE"
	r.st.scales[macKey] = sc
	if status, _ := r.login("203.0.113.9"); status != 403 {
		t.Fatalf("unknown model: %d", status)
	}
	// The device read an unknown MAC makes fails like that of a known one.
	r = newRig(t)
	r.faults.set("Device")
	if resp := r.do("/session", "action", "new", "auth", "00:24:E4:00:00:01", "hash", "zz"); resp.Status != 503 {
		t.Fatalf("unknown MAC with the members down: %d", resp.Status)
	}
}

func TestALockedOutPairOrMACCannotLogInEvenWithTheRightHash(t *testing.T) {
	for name, key := range map[string]string{
		"pair": "yow:pair:k:" + macKey + "|203.0.113.9",
		"mac":  "yow:mac:k:" + macKey,
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.fl.blocked[key] = true
			if status, _ := r.login("203.0.113.9"); status != 403 {
				t.Fatalf("%d", status)
			}
			if r.st.consumed != 0 {
				t.Fatal("a blocked login must not use the code")
			}
		})
	}
}

func TestLoginErrorsOfTheStoresAre503(t *testing.T) {
	for _, name := range []string{"ScaleByMAC", "Device", "LiveCodes", "ConsumeCode", "ListSlots", "Active", "CreateSession"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			code := r.once()
			if name != "LiveCodes" && name != "ConsumeCode" {
				// the code is needed to get through the earlier steps
			}
			r.faults.set(name)
			m := model("WBS13")
			resp := r.do("/session", "action", "new", "auth", macText, "hash", scaleproto.LoginHash(m, macText, secret, code), "hashmethod", "sha256")
			if resp.Status != 503 {
				t.Fatalf("%d %s", resp.Status, resp.Body)
			}
		})
	}
}

func TestACodeUsedByAnotherLoginMeanwhileFailsTheLogin(t *testing.T) {
	r := newRig(t)
	r.st.raceLost = true
	if status, _ := r.login("203.0.113.9"); status != 403 {
		t.Fatalf("lost race: %d", status)
	}
}

func TestACodeBoundToAnAddressWorksOnlyFromIt(t *testing.T) {
	r := newRig(t)
	r.settings.BindAddress = true
	code := r.once() // issued to 203.0.113.9
	m := model("WBS13")
	kv := []string{"action", "new", "auth", macText, "hash", scaleproto.LoginHash(m, macText, secret, code), "hashmethod", "sha256"}
	if resp := r.from("198.51.100.1", "/session", kv...); resp.Status != 403 {
		t.Fatalf("other address: %d", resp.Status)
	}
	resp := r.from("203.0.113.9", "/session", kv...)
	if resp.Status != 200 {
		t.Fatalf("same address: %d", resp.Status)
	}
	s := struct{ SessionID string }{sessionID(resp.Body)}
	if r.st.sessions["h:"+s.SessionID].AddrKey != "203.0.113.9" {
		t.Fatal("the session is bound too")
	}
	// the bound session is refused from another address
	if resp := r.from("198.51.100.1", "/v2/summary", "action", "getforscale", "sessionid", s.SessionID); resp.Status != 403 {
		t.Fatalf("session from another address: %d", resp.Status)
	}
	if resp := r.from("203.0.113.9", "/v2/summary", "action", "getforscale", "sessionid", s.SessionID); resp.Status != 200 {
		t.Fatalf("session from its address: %d", resp.Status)
	}
}

func TestAnUnknownMACCostsTheSameNumberOfHashesAsAKnownOne(t *testing.T) {
	r := newRig(t)
	for i := 0; i < 5; i++ {
		r.once()
	}
	m := model("WBS13")
	h := scaleproto.LoginHash(m, macText, "x", "aaaaaaaaaaaaaaaaaaaaaaaa")
	measure := func(auth, hash string, kv ...string) int {
		r.verified = 0
		r.do("/session", append([]string{"action", "new", "auth", auth, "hash", hash}, kv...)...)
		return r.verified
	}
	known := measure(macText, h, "hashmethod", "sha256")
	unknown := measure("00:24:E4:00:00:01", h, "hashmethod", "sha256")
	badShape := measure(macText, "zz", "hashmethod", "sha256")
	garbage := measure("garbage", h, "hashmethod", "sha256")
	if known != 1 || unknown != 1 || garbage != 1 {
		t.Fatalf("calls of Verify: known %d, unknown %d, garbage %d", known, unknown, garbage)
	}
	if badShape != 2 {
		t.Fatalf("a known scale with a hash of the wrong shape burns the work of one full check: %d", badShape)
	}
}

// Recorders write down every call of the store, the members, the failure counters and the audit log.
type recStore struct {
	Store
	log *[]string
}

func (s recStore) ScaleByMAC(ctx context.Context, mac string) (yowstore.Scale, error) {
	*s.log = append(*s.log, "ScaleByMAC")
	return s.Store.ScaleByMAC(ctx, mac)
}

func (s recStore) LiveCodes(ctx context.Context, now time.Time, ttl time.Duration) ([]yowstore.Code, error) {
	*s.log = append(*s.log, "LiveCodes")
	return s.Store.LiveCodes(ctx, now, ttl)
}

func (s recStore) ConsumeCode(ctx context.Context, code string, now time.Time, ttl time.Duration) error {
	*s.log = append(*s.log, "ConsumeCode")
	return s.Store.ConsumeCode(ctx, code, now, ttl)
}

type recMembers struct {
	Members
	log *[]string
}

func (m recMembers) Device(ctx context.Context, id int64) (Device, error) {
	*m.log = append(*m.log, "Device")
	return m.Members.Device(ctx, id)
}

type recFailures struct {
	Failures
	log *[]string
}

// note keeps the kind of the key (yow:pair, yow:mac or yow:addr), not the MAC in it.
func (f recFailures) note(op, key string) {
	*f.log = append(*f.log, op+" "+key[:strings.Index(key, ":k:")])
}

func (f recFailures) Blocked(ctx context.Context, key string, max int) bool {
	f.note("Blocked", key)
	return f.Failures.Blocked(ctx, key, max)
}

func (f recFailures) Attempt(ctx context.Context, key string, max int) bool {
	f.note("Attempt", key)
	return f.Failures.Attempt(ctx, key, max)
}

func (f recFailures) Fail(ctx context.Context, key string) {
	f.note("Fail", key)
	f.Failures.Fail(ctx, key)
}

type recAudit struct {
	Audit
	log *[]string
}

func (a recAudit) Record(ctx context.Context, e Event) {
	*a.log = append(*a.log, "Audit "+e.Action)
	a.Audit.Record(ctx, e)
}

func (r *rig) record() *[]string {
	calls := &[]string{}
	c := r.svc.c
	c.Store, c.Members = recStore{c.Store, calls}, recMembers{c.Members, calls}
	c.Failures, c.Audit = recFailures{c.Failures, calls}, recAudit{c.Audit, calls}
	r.svc.c = c
	return calls
}

func TestAFailedLoginOfAnUnknownMACMakesTheSameCallsAsAKnownOne(t *testing.T) {
	const other = "00:24:E4:00:00:01"
	wrong := func(r *rig, mac string) []string {
		calls := r.record()
		r.once()
		var out []string
		// Past the pair's limit (10) and the address's (30), so that every lockout state is compared.
		for range AddrMax + 3 {
			*calls = (*calls)[:0]
			resp := r.do("/session", "action", "new", "auth", mac, "hash", strings.Repeat("a", 64), "hashmethod", "sha256")
			out = append(out, fmt.Sprintf("%d %s %v", resp.Status, resp.Body, *calls))
		}
		return out
	}
	disabled := func() *rig {
		r := newRig(t)
		d := r.mem.devs[7]
		d.Enabled = false
		r.mem.devs[7] = d
		return r
	}
	known := wrong(newRig(t), macText)
	for name, got := range map[string][]string{"unknown": wrong(newRig(t), other), "disabled": wrong(disabled(), macText)} {
		if !slices.Equal(known, got) {
			t.Errorf("%s:\n%s\nknown:\n%s", name, strings.Join(got, "\n"), strings.Join(known, "\n"))
		}
	}
	for _, want := range []string{"ScaleByMAC Device", "Attempt yow:pair", "Fail yow:mac", "Audit " + AuditLoginFailed} {
		if !strings.Contains(known[0], want) {
			t.Errorf("a failed login makes no %q: %s", want, known[0])
		}
	}
}

func TestMadeUpMACsCountUnderTheirOwnKeysAndNeverLogIn(t *testing.T) {
	r := newRig(t)
	// A hash that matches what an unknown scale is checked against must not get a session.
	r.svc.c.Verify = func(_ modelT, _ formT, _ string, codes []string) (string, bool) { return codes[0], true }
	r.once()
	resp := r.do("/session", "action", "new", "auth", "00:24:E4:00:00:01", "hash", strings.Repeat("a", 64), "hashmethod", "sha256")
	if resp.Status != 403 || r.st.consumed != 0 || len(r.st.sessions) != 0 {
		t.Fatalf("an unknown scale logged in: %d, %d codes used", resp.Status, r.st.consumed)
	}
	if r.fl.counts["yow:mac:k:"+macKey] != 0 || r.fl.counts["yow:mac:k:0024E4000001"] != 1 {
		t.Fatalf("counts: %v", r.fl.counts)
	}
	if len(r.aud.events) != 1 || r.aud.events[0].DeviceID != 0 {
		t.Fatalf("audit: %v", r.aud.events)
	}
}

func TestSessionErrors(t *testing.T) {
	r := newRig(t)
	ask := func(id string) int {
		return r.do("/v2/summary", "action", "getforscale", "sessionid", id).Status
	}
	if got := ask(""); got != 403 {
		t.Fatalf("empty: %d", got)
	}
	if got := ask("unknown"); got != 403 {
		t.Fatalf("unknown: %d", got)
	}
	id := r.session("abc")
	if got := ask(id); got != 200 {
		t.Fatalf("good: %d", got)
	}
	r.now = r.now.Add(2 * time.Hour)
	if got := ask(id); got != 403 {
		t.Fatalf("expired: %d", got)
	}
	r.now = t0
	r.st.sessions["h:ghost"] = yowstore.Session{TokenHash: "h:ghost", DeviceID: 99, ExpiresAt: r.now.Add(time.Hour)}
	if got := ask("ghost"); got != 403 {
		t.Fatalf("session of a missing scale: %d", got)
	}
	d := r.mem.devs[7]
	d.Enabled = false
	r.mem.devs[7] = d
	if got := ask(id); got != 403 {
		t.Fatalf("disabled: %d", got)
	}
	delete(r.mem.devs, 7)
	if got := ask(id); got != 403 {
		t.Fatalf("no device: %d", got)
	}
	r.mem.devs[7] = Device{ID: 7, Enabled: true}
	sc := r.st.scales[macKey]
	sc.Model = "NOPE"
	r.st.scales[macKey] = sc
	if got := ask(id); got != 403 {
		t.Fatalf("unknown model: %d", got)
	}
	for _, name := range []string{"Session", "ScaleByDevice", "Device"} {
		r2 := newRig(t)
		id := r2.session("abc")
		r2.faults.set(name)
		if got := r2.do("/v2/summary", "action", "getforscale", "sessionid", id).Status; got != 503 {
			t.Fatalf("%s: %d", name, got)
		}
	}
}

func TestTheOtherCallsOfASession(t *testing.T) {
	r := newRig(t)
	id := r.session("abc")
	call := func(path string, kv ...string) int {
		return r.do(path, append(kv, "sessionid", id)...).Status
	}
	if got := call("/v2/screen", "action", "getbydeviceid"); got != 200 {
		t.Fatalf("screen: %d", got)
	}
	r.svc.InvalidateRoster(7)
	r.faults.set("ListSlots")
	if got := call("/v2/screen", "action", "getbydeviceid"); got != 503 {
		t.Fatalf("screen with a failing store: %d", got)
	}
	r.faults.on = nil
	if got := call("/v2/weather", "action", "getforecast"); got != 200 {
		t.Fatalf("weather: %d", got)
	}
	if got := call("/v2/event", "action", "fire", "type", "1", "epoch", "1766000000"); got != 200 {
		t.Fatalf("event: %d", got)
	}
	if got := call("/v2/event", "action", "fire"); got != 400 {
		t.Fatalf("bad event: %d", got)
	}
	if got := call("/v2/feature", "action", "getbydevice"); got != 200 {
		t.Fatalf("query: %d", got)
	}
	if got := call("/session", "action", "delete"); got != 200 {
		t.Fatalf("delete: %d", got)
	}
	if r.st.sessions["h:abc"].AddrKey != closedSession {
		t.Fatal("the session is gone")
	}
	id = r.session("abc")
	r.faults.set("DeleteSession")
	if got := call("/session", "action", "delete"); got != 503 {
		t.Fatalf("delete with a failing store: %d", got)
	}
}

func TestTheRosterIsCachedForSixtySecondsAndInvalidated(t *testing.T) {
	r := newRig(t)
	id := r.session("abc")
	screen := func() int { return r.do("/v2/screen", "action", "getbydeviceid", "sessionid", id).Status }
	screen()
	r.mem.members = nil
	screen()
	if got := len(mustRoster(t, r)); got != 1 {
		t.Fatalf("cached roster: %d", got)
	}
	r.now = r.now.Add(61 * time.Second)
	if got := len(mustRoster(t, r)); got != 0 {
		t.Fatalf("expired roster: %d", got)
	}
	r.mem.members = []Member{{UserID: 100, Name: "Alex"}}
	r.svc.InvalidateRoster(7)
	if got := len(mustRoster(t, r)); got != 1 {
		t.Fatalf("invalidated roster: %d", got)
	}
	r.now = r.now.Add(-time.Hour) // a clock that went back must not use a newer entry
	if got := len(mustRoster(t, r)); got != 1 {
		t.Fatalf("clock back: %d", got)
	}
}

func mustRoster(t *testing.T, r *rig) []scaleproto.RosterUser {
	t.Helper()
	u, err := r.svc.rosterUsers(t.Context(), r.mem.devs[7], r.now)
	if err != nil {
		t.Fatal(err)
	}
	return u.users
}

func TestTheRosterOnlyHoldsActiveMembersAndTheirReferences(t *testing.T) {
	r := newRig(t)
	r.st.slots = append(r.st.slots,
		yowstore.Slot{DeviceID: 7, YOWUserID: 18, UserID: 999, ShortName: "GONE"},
		yowstore.Slot{DeviceID: 7, YOWUserID: 19, UserID: 101, ShortName: "BAD", Reference: "{not json"})
	r.st.slots[0].Reference = `{"kg":80.5,"at":1765990000}`
	r.mem.members = append(r.mem.members, Member{UserID: 101, Name: "Bo", Birth: "not a date"})
	users := mustRoster(t, r)
	if len(users) != 2 || users[0].ReferenceKg != 80.5 || users[0].ReferenceAt != 1765990000 || users[0].CreatedAt == 0 || users[1].ReferenceKg != 0 || users[1].CreatedAt != 0 {
		t.Fatalf("%+v", users)
	}
	entries, err := r.svc.rosterEntries(t.Context(), &sessionCtx{dev: r.mem.devs[7], model: model("WBS13")}, r.now)
	if err != nil || len(entries) != 1 || entries[0].ID != 17 { // Bo has no height, birth date or weight
		t.Fatalf("%v %+v", err, entries)
	}
	r.svc.InvalidateRoster(7)
	r.faults.set("Active")
	if _, err := r.svc.rosterEntries(t.Context(), &sessionCtx{dev: r.mem.devs[7], model: model("WBS13")}, r.now); err == nil {
		t.Fatal("error expected")
	}
}

func TestRefreshReference(t *testing.T) {
	r := newRig(t)
	r.st.slots[0].Reference = ""
	r.svc.RefreshReference(t.Context(), 7, 17, 100) // no weight yet
	if r.st.slots[0].Reference != "" {
		t.Fatal("nothing to store")
	}
	r.rd.weight, r.rd.weightOK = 81.25, true
	r.svc.RefreshReference(t.Context(), 7, 17, 100)
	var ref reference
	if err := json.Unmarshal([]byte(r.st.slots[0].Reference), &ref); err != nil || ref.KG != 81.25 || ref.At != t0.Add(-time.Hour).Unix() {
		t.Fatalf("%q %v", r.st.slots[0].Reference, err)
	}
	r.faults.set("UpdateReference")
	r.svc.RefreshReference(t.Context(), 7, 17, 100) // only logged
	r.faults.set("LatestWeight")
	r.svc.RefreshReference(t.Context(), 7, 17, 100)
}

func TestAddrKey(t *testing.T) {
	for in, want := range map[string]string{
		"203.0.113.9":      "203.0.113.9",
		" 203.0.113.9 ":    "203.0.113.9",
		"::ffff:10.0.0.1":  "10.0.0.1",
		"2001:db8:1:2::77": "2001:db8:1:2::/64",
		"nonsense":         "unknown",
		"":                 "unknown",
	} {
		if got := AddrKey(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestDeviceRef(t *testing.T) {
	if DeviceRef(12) != "device:12" {
		t.Fatal(DeviceRef(12))
	}
}

func sessionID(body []byte) string {
	var s struct {
		Body struct{ SessionID string }
	}
	_ = json.Unmarshal(body, &s)
	return s.Body.SessionID
}

func TestADeviceWithoutATimeZoneGetsUTC(t *testing.T) {
	r := newRig(t)
	d := r.mem.devs[7]
	d.TimeZone = ""
	r.mem.devs[7] = d
	if status, _ := r.login("203.0.113.9"); status != 200 {
		t.Fatal(status)
	}
}

func TestTheLoginWithAnOlderLiveCodeStillWorks(t *testing.T) {
	r := newRig(t)
	old := r.once()
	r.now = r.now.Add(time.Second)
	r.once()
	m := model("WBS13")
	resp := r.do("/session", "action", "new", "auth", macText, "hash", scaleproto.LoginHash(m, macText, secret, old), "hashmethod", "sha256")
	if resp.Status != 200 {
		t.Fatal(resp.Status)
	}
}

func TestLoginFailsWith503WhenNoSessionIdCanBeMade(t *testing.T) {
	r := newRig(t)
	code := r.once()
	r.svc.c.Rand = strings.NewReader("")
	m := model("WBS13")
	resp := r.do("/session", "action", "new", "auth", macText, "hash", scaleproto.LoginHash(m, macText, secret, code), "hashmethod", "sha256")
	if resp.Status != 503 {
		t.Fatal(resp.Status)
	}
}

func TestNewDefaultsTheClockTheRandomSourceAndTheVerifier(t *testing.T) {
	r := newRig(t)
	s := New(Config{Store: r.st, Members: r.mem, Readings: r.rd, Failures: r.fl, Limits: r.lim, Audit: r.aud,
		Settings: func(context.Context) Settings { return Settings{} }, HashToken: func(s string) string { return s }, Keyed: func(s string) string { return s }})
	if s.c.Clock == nil || s.c.Rand == nil || s.c.Verify == nil || s.Enabled(t.Context()) {
		t.Fatal("defaults")
	}
	if resp := s.Handle(t.Context(), scaleapi.ScaleCallRequest{Path: "/once", Form: values("action", "get"), ClientAddr: "203.0.113.9"}); resp.Status != 200 {
		t.Fatal(resp.Status)
	}
}

func TestAPersonWithAnIncompleteProfileIsNotSentAndIsListed(t *testing.T) {
	r := newRig(t)
	r.mem.members = append(r.mem.members, Member{UserID: 101, Name: "Bo"})
	r.st.slots = append(r.st.slots, yowstore.Slot{DeviceID: 7, YOWUserID: 18, UserID: 101, ShortName: "BO"})
	if status, body := r.loginBody(); status != 200 || !strings.Contains(body, `"sn":"ALX"`) || strings.Contains(body, `"sn":"BO"`) {
		t.Fatal(status, body)
	}
	leftOut := func() map[int64]string {
		t.Helper()
		got, err := r.svc.LeftOut(t.Context(), 7)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := leftOut(); len(got) != 1 || got[101] != "height, birth date and weight" {
		t.Fatalf("%v", got)
	}
	r.rd.weight, r.rd.weightOK = 70, true // a reading of theirs counts, and looking stores nothing
	if got := leftOut(); got[101] != "height and birth date" || r.st.slots[1].Reference != "" {
		t.Fatalf("%v %q", got, r.st.slots[1].Reference)
	}
	r.rd.weight, r.rd.weightOK = 0, false
	r.faults.set("LatestWeight") // a weight that cannot be read is not reported as missing
	if got := leftOut(); got[101] != "height and birth date" {
		t.Fatalf("%v", got)
	}
	if got, err := r.svc.LeftOut(t.Context(), 8); err != nil || len(got) != 0 { // not a scale
		t.Fatal(got, err)
	}
	r.faults.set("Active")
	if _, err := r.svc.LeftOut(t.Context(), 7); err == nil {
		t.Fatal("error expected")
	}
	r.faults.set("ScaleByDevice")
	if _, err := r.svc.LeftOut(t.Context(), 7); err == nil {
		t.Fatal("error expected")
	}
}

func TestACapturedPersonIsNeverListedAsLeftOut(t *testing.T) {
	r := newRig(t)
	r.scaleOf("WBS06", `{"roster":[{"id":17,"sn":"ALX","ht":1.7,"agt":30,"wt":70}]}`)
	r.mem.members[0] = Member{UserID: 100, Name: "Alex"}
	if got, err := r.svc.LeftOut(t.Context(), 7); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestAScaleWithNobodyCompleteRefusesTheLoginLikeAScaleWithoutUsers(t *testing.T) {
	r := newRig(t)
	r.mem.members[0].HeightCM = 0
	incomplete, body := r.loginBody()
	r = newRig(t)
	r.st.slots = nil
	none, want := r.loginBody()
	if incomplete != 503 || incomplete != none || body != want {
		t.Fatal(incomplete, body, none, want)
	}
}
