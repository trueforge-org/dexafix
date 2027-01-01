package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
)

// The Sleep mat setup through the bridge: the browser sends sleep.enroll, the server stores the
// pending mat and sends the account secret itself, then the browser completes the mat.
func TestAnAlreadyPatchedSleepMatIsSetUpThroughTheBridgeAndStaysPending(t *testing.T) {
	r := newOwnerRig(t, nil)
	ctx := context.Background()
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	for k, v := range map[string]string{"wsm02_enabled": valueEnabled, "wsm02_host": "mat.example"} {
		if err := r.st.PutSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	scale, err := scalesim.New(scalesim.WBS13, flowMAC, flowSecret)
	if err != nil {
		t.Fatal(err)
	}
	const matMAC, matSecret = "24E42F5A0001", "0123456789abcdef"
	sim := bridgesim.New(scale)
	sim.PingInterval = 250 * time.Millisecond
	sim.AddMat(bridgesim.Mat{MAC: matMAC, Secret: matSecret, Firmware: 129})
	p := ann.panel(r.bridgeNode, home.ID)
	ann.pair(r.bridgeNode, sim, home.ID)
	r.serve(sim)
	p.connected()
	st, err := r.bridgeNode.client.BridgeStatus(ann.ctx(), home.ID)
	if err != nil || !st.WSM02Enabled || st.WSM02Host != "mat.example" {
		t.Fatalf("setup status: %+v %v", st, err)
	}
	result := func(m map[string]any) map[string]any {
		t.Helper()
		if m["kind"] != "result" {
			t.Fatalf("not a result: %v", m)
		}
		res, _ := m["result"].(map[string]any)
		return res
	}
	found := result(p.run("sleep.scan.start", map[string]any{"durationSeconds": 15}))["candidates"].([]any)
	if len(found) != 1 {
		t.Fatalf("candidates: %v", found)
	}
	p.device = found[0].(map[string]any)["deviceId"].(string)
	p.gen = result(p.run("sleep.connect", nil))["connectionGeneration"]
	identity := result(p.run("sleep.probe", nil))
	if identity["model"] != "WSM02" || identity["mac"] != matMAC {
		t.Fatalf("identity: %v", identity)
	}
	// Completing before the mat is enrolled is refused with the server's own message.
	if _, code, out := p.command("sleep.complete", nil, nil); code != 409 || errorText(out) != string(yowSleepNoDeviceMsg) {
		t.Fatalf("complete before enrol: %d %v", code, out)
	}
	result(p.run("sleep.set_server", map[string]any{"host": "mat.example", "transport": "https"}))
	result(p.run("sleep.wifi.join", map[string]any{"ssid": "HomeNet", "password": "wifi-password-123"}))
	enrolled := result(p.run("sleep.enroll", map[string]any{"approved": true, "label": "Bedroom", "timeZone": "Europe/Amsterdam"}))
	device, ok := enrolled["device"].(map[string]any)
	if !ok || device["mac"] != matMAC || device["session_secret"] != nil {
		t.Fatalf("browser enrol result: %v", enrolled)
	}
	d, err := r.mats.DeviceByMAC(ctx, matMAC)
	if err != nil || d.State != matstore.StatePending || d.Secret != matSecret || len(d.AccountSecret) != 32 {
		t.Fatalf("stored mat: %+v %v", d, err)
	}
	dev, err := r.st.GetSharedDevice(ctx, d.DeviceID)
	if err != nil || dev.Kind != matbackend.DeviceKind || dev.HouseholdID != home.ID || dev.Label != "Bedroom" || dev.TimeZone != "Europe/Amsterdam" || !dev.Enabled {
		t.Fatalf("shared device: %+v %v", dev, err)
	}
	if m := sim.Mat(); m.AccountSecret != d.AccountSecret || m.UserID != 1 || m.SetupComplete {
		t.Fatalf("mat after enrol: %+v account=%q", m, d.AccountSecret)
	}
	if raw := p.all(); strings.Contains(raw, matSecret) || strings.Contains(raw, d.AccountSecret) || strings.Contains(raw, "wifi-password-123") {
		t.Fatalf("the panel was told a secret: %s", raw)
	}
	// The status names the mats of this household alone, with their last check-in.
	mine := func(lastSeen int64) {
		t.Helper()
		st, err := r.bridgeNode.client.BridgeStatus(ann.ctx(), home.ID)
		if err != nil || len(st.Mats) != 1 || st.Mats[0] != (apiclient.YOWBridgeMat{MAC: matMAC, LastSeen: lastSeen}) {
			t.Fatalf("mats: %+v %v", st.Mats, err)
		}
	}
	other := r.household("Other", r.person("ben", true))
	theirs, err := r.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: matbackend.DeviceKind, Label: "Theirs", Enabled: true, HouseholdID: other.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.mats.AddDevice(ctx, matstore.Device{DeviceID: theirs.ID, MAC: "24E42F5A0002", Secret: matSecret, State: matstore.StatePending}, time.Now()); err != nil {
		t.Fatal(err)
	}
	mine(0)
	result(p.run("sleep.complete", nil))
	seen := time.Unix(1_800_000_000, 0)
	if err := r.st.TouchSharedDevice(ctx, d.DeviceID, nil, seen); err != nil {
		t.Fatal(err)
	}
	mine(seen.Unix())
	if m := sim.Mat(); !m.SetupComplete {
		t.Fatalf("mat after complete: %+v", m)
	}
	// The mat is still pending until its first verified login.
	if d, err = r.mats.DeviceByID(ctx, d.DeviceID); err != nil || d.State != matstore.StatePending {
		t.Fatalf("mat before login: %+v %v", d, err)
	}
	events, err := r.st.ListAuditEvents(ctx, store.AuditFilter{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(events)
	for _, secret := range []string{matSecret, d.AccountSecret, "wifi-password-123"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("the audit holds %q", secret)
		}
	}
}

func TestSleepBridgeCallbacksCheckTheHouseholdAndMissingMat(t *testing.T) {
	r := newSleepEnrolRig(t)
	ctx := context.Background()
	rec := sleepEnrolRecord("24E42F5A0020", "0123456789abcdef")
	err := r.b.yowBridgeSleepEnrol(ctx, r.actor(r.owner, r.home.ID), bridgebackend.SleepEnrolment{Record: rec, HouseholdID: r.home.ID + 1})
	var refusal bridgebackend.Refusal
	if !errors.As(err, &refusal) || refusal != yowSleepNotOwnerMsg {
		t.Fatalf("household mismatch: %v", err)
	}
	if _, err := r.b.yowBridgeSleepAccount(ctx, r.actor(r.owner, r.home.ID), rec.MAC); !errors.As(err, &refusal) || refusal != yowSleepNoDeviceMsg {
		t.Fatalf("missing mat: %v", err)
	}
}

type matListFault struct{ matstore.Registry }

func (matListFault) ListDevices(context.Context) ([]matstore.Device, error) {
	return nil, errors.New("mats")
}

type householdDevicesFault struct{ store.Store }

func (householdDevicesFault) ListHouseholdDevices(context.Context, int64) ([]models.SharedDevice, error) {
	return nil, errors.New("devices")
}

func TestTheBridgeStatusNamesSleepMatsOnlyForAHouseholdWhileTheyAreOn(t *testing.T) {
	r := newSleepEnrolRig(t)
	ctx := context.Background()
	if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), sleepEnrolRecord("24E42F5A0030", "0123456789abcdef"), "", ""); err != nil {
		t.Fatal(err)
	}
	status := func(household int64) (apiclient.YOWBridgeStatus, error) {
		return r.b.yowBridgeState(ctx, r.owner.ID, household)
	}
	if st, err := status(r.home.ID); err != nil || len(st.Mats) != 1 || st.Mats[0].LastSeen != 0 {
		t.Fatalf("household: %+v %v", st.Mats, err)
	}
	if st, err := status(0); err != nil || len(st.Mats) != 0 {
		t.Fatalf("no household: %+v %v", st.Mats, err)
	}
	reg := r.b.yow.mats.Registry
	r.b.yow.mats.Registry = matListFault{reg}
	if _, err := status(r.home.ID); err == nil {
		t.Fatal("mat list error ignored")
	}
	r.b.yow.mats.Registry = reg
	r.b.store = householdDevicesFault{r.st}
	if _, err := status(r.home.ID); err == nil {
		t.Fatal("device list error ignored")
	}
	r.b.store = r.st
	if err := r.st.PutSetting(ctx, "wsm02_enabled", "0"); err != nil {
		t.Fatal(err)
	}
	if st, err := status(r.home.ID); err != nil || len(st.Mats) != 0 {
		t.Fatalf("mats off: %+v %v", st.Mats, err)
	}
}
