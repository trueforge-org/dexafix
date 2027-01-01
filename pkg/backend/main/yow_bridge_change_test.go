package mainbackend

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
)

func changeQuery(household, device int64) string {
	return of(household) + "&change=" + strconv.FormatInt(device, 10)
}

func changeResult(t *testing.T, reply map[string]any) map[string]any {
	t.Helper()
	if reply["kind"] != "result" {
		t.Fatalf("not a result: %v", reply["error"])
	}
	out, _ := reply["result"].(map[string]any)
	return out
}

func TestTheBridgeChangesAnAssociatedMatWithoutReplacingTheAccount(t *testing.T) {
	r := newOwnerRig(t, nil)
	ctx := context.Background()
	for k, v := range map[string]string{"wsm02_enabled": valueEnabled, "wsm02_host": "mat.example"} {
		if err := r.st.PutSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	owner := r.person("owner", true)
	outsider := r.person("outsider", true)
	home := r.household("Home", owner)
	elsewhere := r.household("Elsewhere", outsider)
	const mac = "24E42F5A0001"
	const key = "0123456789abcdef0123456789abcdef"
	add := func(household int64, mac, key string) int64 {
		t.Helper()
		d, err := r.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: matbackend.DeviceKind, Label: "Bed", Enabled: true, HouseholdID: household})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.mats.AddDevice(ctx, matstore.Device{DeviceID: d.ID, MAC: mac, State: matstore.StateActive, Firmware: 129, Bootloader: 6,
			Secret: flowSecret, AccountSecret: key}, time.Now()); err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	want := add(home.ID, mac, key)
	wrong := add(home.ID, "24E42F5A0002", strings.Repeat("1", 32))
	foreign := add(elsewhere.ID, "24E42F5A0003", strings.Repeat("2", 32))
	if err := r.mats.SetSleeper(ctx, want, owner.u.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	scale, err := scalesim.New(scalesim.WBS13, flowMAC, flowSecret)
	if err != nil {
		t.Fatal(err)
	}
	sim := bridgesim.New(scale)
	sim.PingInterval = 250 * time.Millisecond
	sim.AddMat(bridgesim.Mat{MAC: mac, Firmware: 129, Secret: flowSecret, AccountSecret: key, UserID: 73, SetupComplete: true, ServerHost: "mat.example", ServerTransport: "https", SSID: "OldNet"})
	// The UI socket/HTTP calls are on a different API instance from the bridge socket. The key
	// must not travel over the relay or be exposed in a UI event.
	n := r.node()
	p := owner.panel(n, home.ID)
	owner.pair(r.bridgeNode, sim, home.ID)
	r.serve(sim)
	p.connected()
	post := func(device int64) func(string) (int, map[string]any) {
		return func(body string) (int, map[string]any) {
			return owner.call(n, http.MethodPost, "/bridge/commands"+changeQuery(home.ID, device), body)
		}
	}
	if _, err := n.client.BridgeStatus(owner.ctx(), home.ID, foreign); !apiclient.IsCode(err, apiclient.CodeNotFound) {
		t.Fatalf("foreign selected device: %v", err)
	}
	// A household member who is not owner cannot read/change a device on the owner's pairing.
	member := r.person("member", true)
	r.join(home, owner, member, false)
	if _, err := n.client.BridgeStatus(member.ctx(), home.ID, want); !apiclient.IsCode(err, apiclient.CodeForbidden) {
		t.Fatalf("member was allowed to select a device: %v", err)
	}
	if st, err := n.client.BridgeStatus(r.root().ctx(), home.ID, want); err != nil || st.Change == nil || st.Change.MAC != mac {
		t.Fatalf("administrator may choose the mat without owning its household: %v", err)
	}
	p.send = post(want)
	if _, code, _ := p.command("sleep.sign_in", map[string]any{"mac": mac, "secret": key}, nil); code != 400 {
		t.Fatalf("browser submitted a server-only command: %d", code)
	}
	changeResult(t, p.run("sleep.scan.start", map[string]any{"durationSeconds": 15}))
	p.device = "sim-mat"
	p.gen = changeResult(t, p.run("sleep.connect", nil))["connectionGeneration"]
	p.next("connection", func(m map[string]any) bool {
		s, _ := m["snapshot"].(map[string]any)
		return s["state"] == "connected" && s["deviceId"] == p.device
	})
	p.send = post(wrong)
	if out := p.run("sleep.change.probe", nil); out["kind"] != "error" || !strings.Contains(errorText(out["error"].(map[string]any)), "not the selected device") {
		t.Fatal("challenge accepted for a different mat in the same household")
	}
	p.send = post(want)
	if id := changeResult(t, p.run("sleep.change.probe", nil)); id["mac"] != mac || id["model"] != "WSM02" {
		t.Fatal("did not receive the authenticated mat's public identity")
	}
	p.next("connection", func(m map[string]any) bool {
		s, _ := m["snapshot"].(map[string]any)
		return s["mat"] != nil
	})
	const wifiPassword = "new-password-123"
	changeResult(t, p.run("sleep.wifi.join", map[string]any{"ssid": "NewNet", "password": wifiPassword}))
	changeResult(t, p.run("sleep.complete", nil))
	m := sim.Mat()
	if m.AccountSecret != key || m.UserID != 73 || m.ServerHost != "mat.example" || m.SSID != "NewNet" || !m.SetupComplete {
		t.Fatal("the bridge did not change just Wi-Fi")
	}
	stored, err := r.mats.DeviceByID(ctx, want)
	if err != nil || stored.AccountSecret != key || stored.Secret != flowSecret || stored.State != matstore.StateActive {
		t.Fatalf("the mat's registry entry changed: %v", err)
	}
	sleepers, err := r.mats.Sleepers(ctx, want)
	if err != nil || len(sleepers) != 1 || sleepers[0].UserID != owner.u.ID {
		t.Fatalf("the sleeper mapping changed: %+v %v", sleepers, err)
	}
	events, err := r.st.ListAuditEvents(ctx, store.AuditFilter{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(events)
	if !strings.Contains(string(raw), "sleep.wifi.join device="+strconv.FormatInt(want, 10)) {
		t.Fatal("Wi-Fi change was not audited for the selected mat")
	}
	for _, secret := range []string{key, wifiPassword} {
		if strings.Contains(string(raw), secret) || strings.Contains(p.all(), secret) {
			t.Fatal("the audit or the panel contained a secret")
		}
	}
}

func TestTheBridgeChangesTheServerOfAnEnrolledScaleWithoutTouchingSlots(t *testing.T) {
	r := newOwnerRig(t, nil)
	ctx := context.Background()
	owner := r.person("owner", true)
	home := r.household("Home", owner)
	d, err := r.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: yowDeviceKind, Label: "Bathroom", HouseholdID: home.ID, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	mac := strings.ToUpper(strings.ReplaceAll(flowMAC, ":", ""))
	if err := r.reg.UpsertScale(ctx, yowstore.Scale{DeviceID: d.ID, MAC: mac, Model: "WBS13", Secret: flowSecret,
		FirmwareVersion: 103, BootloaderVersion: 2, OwnerHost: "old.example", OwnerTransport: "https"}); err != nil {
		t.Fatal(err)
	}
	if err := r.reg.ReplaceSlots(ctx, d.ID, []yowstore.Slot{{DeviceID: d.ID, UserID: owner.u.ID, YOWUserID: 1, ShortName: "ABC"}}); err != nil {
		t.Fatal(err)
	}
	sim, _ := r.bridge()
	sim.SetFirmware(103)
	p := owner.panel(r.bridgeNode, home.ID)
	path := "/bridge/commands" + changeQuery(home.ID, d.ID)
	p.send = func(raw string) (int, map[string]any) { return owner.call(r.bridgeNode, http.MethodPost, path, raw) }
	owner.pair(r.bridgeNode, sim, home.ID)
	r.serve(sim)
	p.connected()
	changeResult(t, p.run("device.scan.start", map[string]any{"model": "WBS13"}))
	p.device = "sim-scale"
	p.gen = changeResult(t, p.run("device.connect", nil))["connectionGeneration"]
	changeResult(t, p.run("device.probe", nil))
	p.next("connection", func(m map[string]any) bool {
		s, _ := m["snapshot"].(map[string]any)
		return s["device"] != nil
	})
	if _, code, _ := p.command("device.set_server", map[string]any{"host": "other.example", "transport": "https"}, nil); code != 409 {
		t.Fatalf("an owner can change to an unrelated server: %d", code)
	}
	if r := changeResult(t, p.run("device.set_server", map[string]any{"host": "yow.example", "transport": "https"})); r["host"] != "yow.example" {
		t.Fatal("server address did not change")
	}
	changeResult(t, p.run("device.complete_setup", nil))
	stored, err := r.reg.ScaleByDevice(ctx, d.ID)
	if err != nil || stored.Secret != flowSecret || stored.MAC != mac {
		t.Fatal("the registry identity changed")
	}
	slots, err := r.reg.ListSlots(ctx, d.ID)
	if err != nil || len(slots) != 1 || slots[0].UserID != owner.u.ID || slots[0].ShortName != "ABC" {
		t.Fatalf("the slots changed: %+v %v", slots, err)
	}
	if err := r.st.PutPendingTOTP(ctx, owner.u.ID, "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"); err != nil {
		t.Fatal(err)
	}
	if err := r.st.ConfirmTOTP(ctx, owner.u.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, code, out := p.command("device.connect_wifi", map[string]any{"ssid": "HomeNet", "password": "valid-password"}, nil); code != 403 || out["code"] != apiclient.CodeStepUp {
		t.Fatalf("Wi-Fi change did not require a recent code: %d %v", code, out)
	}
}
