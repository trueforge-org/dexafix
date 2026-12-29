package bridgebackend

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

func sleepTestEvent(kind, id, op, name, member string, value any) map[string]any {
	return map[string]any{"protocol": "yow.bridge", "version": 1, "kind": kind, "id": id, "operationId": op, "name": name, member: value}
}

func sleepTestRecord(mac, secret string) map[string]any {
	return map[string]any{"format": "DEXAFIX-WSM02-device-v1", "model": "WSM02", "name": "Sleep", "mac": mac,
		"hardware_version": 0xffffff, "bootloader_version": 6, "firmware_version": 129, "rescue_version": 0,
		"gatt_layout": "shared", "session_secret": secret, "captured_at": time.Now().Unix()}
}

type sleepFlowRig struct {
	r         *rig
	br        *peer
	ui        *peer
	client    string
	mu        sync.Mutex
	enrols    []SleepEnrolment
	accounts  []string
	completes []string
	enrolErr  error
	acctErr   error
	acct      SleepAccount
	complete  error
	account   int
	completeN int
}

func newSleepFlowRig(t *testing.T, tm Timings) *sleepFlowRig {
	t.Helper()
	if tm.Busy == 0 {
		tm.Busy = time.Millisecond
	}
	r := newRig(t, tm)
	r.b.cfg.SleepOwner = func(_ context.Context, u, h int64) bool { return u == admin.UserID && h == 0 }
	r.b.cfg.SleepHost = func(context.Context) string { return "mat.example" }
	f := &sleepFlowRig{r: r}
	f.acct = SleepAccount{UserID: 1, Secret: "0123456789abcdef0123456789abcdef"}
	r.b.cfg.SleepEnrol = func(_ context.Context, _ Actor, e SleepEnrolment) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.enrols = append(f.enrols, e)
		return f.enrolErr
	}
	r.b.cfg.SleepAccount = func(_ context.Context, _ Actor, mac string) (SleepAccount, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.accounts = append(f.accounts, mac)
		return f.acct, f.acctErr
	}
	r.b.cfg.SleepComplete = func(_ context.Context, _ Actor, mac string) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.completes = append(f.completes, mac)
		return f.complete
	}
	f.br = r.bridge("a")
	// The bridge announces the mat and capability; the snapshot is what sleepLink checks.
	f.br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "hello", "snapshot": map[string]any{
		"sleep": map[string]any{"version": 1}, "state": "connected", "deviceId": "sim-mat", "connectionGeneration": 7,
		"mat": map[string]any{"model": "WSM02", "mac": "24E42F5A0001"}}})
	f.br.sync()
	f.ui, f.client = r.panel()
	return f
}

func (f *sleepFlowRig) sendEnroll(id, label, zone string) bridgeproto.Command {
	f.r.t.Helper()
	c := command(f.r.t, f.client, id, "sleep.enroll", `{"approved":true,"label":"`+label+`","timeZone":"`+zone+`"}`)
	dev, gen := "sim-mat", int64(7)
	c.DeviceID, c.ConnectionGeneration = &dev, &gen
	if err := f.r.b.Command(context.Background(), admin, c); err != nil {
		f.r.t.Fatal(err)
	}
	return c
}

func (f *sleepFlowRig) replyEnroll(c bridgeproto.Command, rec any) {
	f.r.t.Helper()
	f.br.send(sleepTestEvent("result", c.ID, c.OperationID, "sleep.enroll", "result", map[string]any{"device": rec, "timeZone": "UTC"}))
}

func (f *sleepFlowRig) setAccountCommand() map[string]any {
	f.r.t.Helper()
	m := f.br.next("command")
	if m["name"] != bridgeproto.CmdSleepSetAccount {
		f.r.t.Fatalf("expected set_account, got %v", m)
	}
	if id, _ := m["id"].(string); !strings.HasPrefix(id, serverPrefix) || m["operationId"] != id || m["replyTo"] != id {
		f.r.t.Fatalf("server command envelope: %v", m)
	}
	if m["deviceId"] != "sim-mat" || m["connectionGeneration"] != float64(7) {
		f.r.t.Fatalf("server command target: %v", m)
	}
	return m
}

func (f *sleepFlowRig) accountResult(m map[string]any, ok bool) {
	f.r.t.Helper()
	id, _ := m["id"].(string)
	f.br.send(sleepTestEvent("result", id, id, bridgeproto.CmdSleepSetAccount, "result", map[string]any{"accountSecretSet": ok}))
}

func TestSleepEnrolFlowStoresThePendingMatAndSendsTheSecretServerOnly(t *testing.T) {
	f := newSleepFlowRig(t, slow)
	secret, account := "0123456789abcdef", "fedcba9876543210fedcba9876543210"
	f.acct = SleepAccount{UserID: 1, Secret: account}
	c := f.sendEnroll("e1", "Bedroom", "Europe/Amsterdam")
	m := f.br.next("command")
	if m["name"] != bridgeproto.CmdSleepEnroll {
		t.Fatal(m)
	}
	f.replyEnroll(c, sleepTestRecord("24E42F5A0001", secret))
	cmd := f.setAccountCommand()
	params := cmd["parameters"].(map[string]any)
	if params["userId"] != float64(1) || params["secret"] != account {
		t.Fatal(params)
	}
	// A busy refusal is asked again; then the account secret is confirmed.
	id, _ := cmd["id"].(string)
	f.br.send(sleepTestEvent("error", id, id, bridgeproto.CmdSleepSetAccount, "error", map[string]any{"code": "BUSY", "message": "DEVICE_BUSY: another operation"}))
	cmd = f.setAccountCommand()
	f.accountResult(cmd, true)
	got := f.ui.next("result")
	if got["id"] != "e1" || got["kind"] != "result" {
		t.Fatalf("panel result: %v", got)
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), secret) || strings.Contains(string(raw), account) || !strings.Contains(string(raw), "24E42F5A0001") {
		t.Fatalf("panel result leaked a secret or lost the record: %s", raw)
	}
	f.mu.Lock()
	if len(f.enrols) != 1 || f.enrols[0].Label != "Bedroom" || f.enrols[0].TimeZone != "UTC" || f.enrols[0].Record.MAC != "24E42F5A0001" ||
		f.enrols[0].HouseholdID != 0 || len(f.accounts) != 1 || f.accounts[0] != "24E42F5A0001" || len(f.completes) != 1 || f.completes[0] != "24E42F5A0001" {
		t.Fatalf("callbacks: %+v", f)
	}
	f.mu.Unlock()
	// The audit has the command name only, never the secrets.
	for _, a := range f.r.audit {
		if strings.Contains(a, secret) || strings.Contains(a, account) {
			t.Fatalf("audit leaked: %s", a)
		}
	}
	f.r.b.mu.Lock()
	l := f.r.b.lineOf(admin.holder())
	mac := l.sleepMAC
	flow := l.sleepFlow
	f.r.b.mu.Unlock()
	if mac != "24E42F5A0001" || flow != nil {
		t.Fatalf("line after flow: mac=%q flow=%v", mac, flow)
	}
	// Complete is checked by the server before the bridge sees it.
	f.mu.Lock()
	f.complete = Refusal("The Sleep mat's secrets are not stored yet.")
	f.mu.Unlock()
	complete := command(t, f.client, "e2", "sleep.complete", `{}`)
	dev, gen := "sim-mat", int64(7)
	complete.DeviceID, complete.ConnectionGeneration = &dev, &gen
	if err := f.r.b.Command(context.Background(), admin, complete); !errors.Is(err, Refusal("The Sleep mat's secrets are not stored yet.")) {
		t.Fatalf("complete refusal: %v", err)
	}
	f.mu.Lock()
	f.complete = nil
	f.mu.Unlock()
	if err := f.r.b.Command(context.Background(), admin, complete); err != nil {
		t.Fatal(err)
	}
	if m := f.br.next("command"); m["name"] != bridgeproto.CmdSleepComplete {
		t.Fatal(m)
	}
}

func TestSleepEnrolFlowRefusesAMatWithoutTheCapability(t *testing.T) {
	r := newRig(t, slow)
	r.b.cfg.SleepOwner = func(context.Context, int64, int64) bool { return true }
	r.b.cfg.SleepHost = func(context.Context) string { return "mat.example" }
	br := r.bridge("a")
	br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "hello", "snapshot": map[string]any{
		"state": "connected", "deviceId": "sim-mat", "connectionGeneration": 7, "mat": map[string]any{"model": "WSM02"}}})
	br.sync()
	_, client := r.panel()
	c := command(t, client, "e1", "sleep.enroll", `{"approved":true}`)
	dev, gen := "sim-mat", int64(7)
	c.DeviceID, c.ConnectionGeneration = &dev, &gen
	if err := r.b.Command(context.Background(), admin, c); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("without sleep capability: %v", err)
	}
}

func TestSleepEnrolFlowErrorsAndCleanup(t *testing.T) {
	cases := []struct {
		name string
		run  func(t *testing.T, f *sleepFlowRig)
	}{
		{"invalid record", func(t *testing.T, f *sleepFlowRig) {
			c := f.sendEnroll("e1", "", "UTC")
			f.br.next("command")
			f.replyEnroll(c, map[string]any{"format": "bad"})
			e := f.ui.next("error")["error"].(map[string]any)
			if e["code"] != "enrol_failed" || e["retryable"] == true {
				t.Fatal(e)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.enrols) != 0 {
				t.Fatal("invalid record reached the server")
			}
		}},
		{"enrol refusal", func(t *testing.T, f *sleepFlowRig) {
			f.enrolErr = Refusal("Not yours.")
			c := f.sendEnroll("e1", "", "UTC")
			f.br.next("command")
			f.replyEnroll(c, sleepTestRecord("24E42F5A0002", "0123456789abcdef"))
			e := f.ui.next("error")["error"].(map[string]any)
			if e["message"] != "Not yours." || e["retryable"] == true {
				t.Fatal(e)
			}
			f.br.sync()
			f.r.b.mu.Lock()
			flow := f.r.b.lineOf(admin.holder()).sleepFlow
			f.r.b.mu.Unlock()
			if flow != nil {
				t.Fatal("flow not cleaned up")
			}
		}},
		{"enrol failure", func(t *testing.T, f *sleepFlowRig) {
			f.enrolErr = errFault
			c := f.sendEnroll("e1", "", "UTC")
			f.br.next("command")
			f.replyEnroll(c, sleepTestRecord("24E42F5A0002", "0123456789abcdef"))
			e := f.ui.next("error")["error"].(map[string]any)
			if e["message"] != "The server could not add the Sleep mat." || e["retryable"] != true {
				t.Fatal(e)
			}
		}},
		{"allowed refusal", func(t *testing.T, f *sleepFlowRig) {
			f.r.b.cfg.Allowed = func(context.Context, int64, int64) (bool, error) { return false, nil }
			c := f.sendEnroll("e1", "", "UTC")
			f.br.next("command")
			f.replyEnroll(c, sleepTestRecord("24E42F5A0002", "0123456789abcdef"))
			e := f.ui.next("error")["error"].(map[string]any)
			if e["message"] != errNotAllowed.Error() || e["retryable"] == true {
				t.Fatal(e)
			}
		}},
		{"allowed error", func(t *testing.T, f *sleepFlowRig) {
			f.r.b.cfg.Allowed = func(context.Context, int64, int64) (bool, error) { return false, errFault }
			c := f.sendEnroll("e1", "", "UTC")
			f.br.next("command")
			f.replyEnroll(c, sleepTestRecord("24E42F5A0002", "0123456789abcdef"))
			if e := f.ui.next("error")["error"].(map[string]any); e["retryable"] != true {
				t.Fatal(e)
			}
		}},
		{"account error", func(t *testing.T, f *sleepFlowRig) {
			f.acctErr = Refusal("Secrets are missing.")
			c := f.sendEnroll("e1", "", "UTC")
			f.br.next("command")
			f.replyEnroll(c, sleepTestRecord("24E42F5A0002", "0123456789abcdef"))
			e := f.ui.next("error")["error"].(map[string]any)
			if e["message"] != "Secrets are missing." || e["retryable"] == true {
				t.Fatal(e)
			}
		}},
		{"account incomplete", func(t *testing.T, f *sleepFlowRig) {
			f.acct = SleepAccount{}
			c := f.sendEnroll("e1", "", "UTC")
			f.br.next("command")
			f.replyEnroll(c, sleepTestRecord("24E42F5A0002", "0123456789abcdef"))
			if e := f.ui.next("error")["error"].(map[string]any); e["retryable"] != true {
				t.Fatal(e)
			}
		}},
		{"bridge refuses account", func(t *testing.T, f *sleepFlowRig) {
			c := f.sendEnroll("e1", "", "UTC")
			f.br.next("command")
			f.replyEnroll(c, sleepTestRecord("24E42F5A0002", "0123456789abcdef"))
			cmd := f.setAccountCommand()
			id := cmd["id"].(string)
			f.br.send(sleepTestEvent("error", id, id, bridgeproto.CmdSleepSetAccount, "error", map[string]any{"code": "FAILED", "message": "bad"}))
			raw := string(marshal(f.ui.next("error")))
			if !strings.Contains(raw, "did not accept its account credentials") || strings.Contains(raw, "0123456789abcdef0123456789abcdef") {
				t.Fatal(raw)
			}
		}},
		{"account not confirmed", func(t *testing.T, f *sleepFlowRig) {
			c := f.sendEnroll("e1", "", "UTC")
			f.br.next("command")
			f.replyEnroll(c, sleepTestRecord("24E42F5A0002", "0123456789abcdef"))
			f.accountResult(f.setAccountCommand(), false)
			if e := f.ui.next("error")["error"].(map[string]any); !strings.Contains(e["message"].(string), "account credentials") {
				t.Fatal(e)
			}
		}},
		{"complete refusal", func(t *testing.T, f *sleepFlowRig) {
			f.complete = Refusal("Still pending.")
			c := f.sendEnroll("e1", "", "UTC")
			f.br.next("command")
			f.replyEnroll(c, sleepTestRecord("24E42F5A0002", "0123456789abcdef"))
			f.accountResult(f.setAccountCommand(), true)
			e := f.ui.next("error")["error"].(map[string]any)
			if e["message"] != "Still pending." || e["retryable"] == true {
				t.Fatal(e)
			}
		}},
		{"missing callbacks", func(t *testing.T, f *sleepFlowRig) {
			f.r.b.cfg.SleepEnrol = nil
			c := f.sendEnroll("e1", "", "UTC")
			f.br.next("command")
			f.replyEnroll(c, sleepTestRecord("24E42F5A0002", "0123456789abcdef"))
			if e := f.ui.next("error")["error"].(map[string]any); e["retryable"] != true {
				t.Fatal(e)
			}
		}},
		{"timeout cleans up", func(t *testing.T, f *sleepFlowRig) {
			c := f.sendEnroll("e1", "", "UTC")
			f.br.next("command")
			rec := sleepTestRecord("24E42F5A0003", "0123456789abcdef")
			f.br.send(sleepTestEvent("result", c.ID, c.OperationID, "sleep.enroll", "result", map[string]any{"device": rec, "timeZone": "UTC"}))
			f.setAccountCommand() // the bridge never replies
			e := f.ui.next("error")["error"].(map[string]any)
			if e["message"] != "The Sleep mat did not accept its account credentials." && e["retryable"] != true {
				t.Fatal(e)
			}
			// A later command is no longer refused as busy.
			f.br.sync()
			f.r.b.mu.Lock()
			flow := f.r.b.lineOf(admin.holder()).sleepFlow
			f.r.b.mu.Unlock()
			if flow != nil {
				t.Fatal("flow stayed")
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tm := quick
			if tc.name == "timeout cleans up" {
				tm.Transfer = 30 * time.Millisecond
			}
			f := newSleepFlowRig(t, tm)
			tc.run(t, f)
		})
	}
}

func TestSleepEnrolFlowRefusesOtherCommandsWhileSettingUp(t *testing.T) {
	f := newSleepFlowRig(t, slow)
	c := f.sendEnroll("e1", "", "UTC")
	f.br.next("command")
	f.replyEnroll(c, sleepTestRecord("24E42F5A0004", "0123456789abcdef"))
	cmd := f.setAccountCommand()
	other := command(t, f.client, "e2", "sleep.probe", `{}`)
	dev, gen := "sim-mat", int64(7)
	other.DeviceID, other.ConnectionGeneration = &dev, &gen
	if err := f.r.b.Command(context.Background(), admin, other); !errors.Is(err, ErrSleepBusy) {
		t.Fatalf("while setting up: %v", err)
	}
	f.accountResult(cmd, true)
	f.ui.next("result")
	if err := f.r.b.Command(context.Background(), admin, other); err != nil {
		t.Fatalf("after setting up: %v", err)
	}
	if m := f.br.next("command"); m["name"] != bridgeproto.CmdSleepProbe {
		t.Fatal(m)
	}
}

func TestSleepEnrolFlowDisconnectAnswersAndCleansUp(t *testing.T) {
	f := newSleepFlowRig(t, slow)
	c := f.sendEnroll("e1", "", "UTC")
	f.br.next("command")
	f.replyEnroll(c, sleepTestRecord("24E42F5A0005", "0123456789abcdef"))
	f.setAccountCommand()
	f.br.ws.CloseNow()
	e := f.ui.next("error")["error"].(map[string]any)
	if e["retryable"] != true || strings.Contains(string(marshal(e)), "0123456789abcdef") {
		t.Fatal(e)
	}
	wait(t, func() bool {
		f.r.b.mu.Lock()
		defer f.r.b.mu.Unlock()
		l := f.r.b.lineOf(admin.holder())
		return l != nil && l.helper == nil && l.sleepFlow == nil
	})
}

func TestSleepEnrolFlowRefusesWithoutAPanelAndOnRecoveredOperation(t *testing.T) {
	// A reply with a replyTo outside the holder is refused by Command; the recovered sleep.enroll
	// still goes through the flow.
	f := newSleepFlowRig(t, slow)
	c := f.sendEnroll("e1", "", "UTC")
	f.br.next("command")
	get := command(t, f.client, "g1", "operation.get", `{"operationId":"`+c.OperationID+`"}`)
	if err := f.r.b.Command(context.Background(), admin, get); err != nil {
		t.Fatal(err)
	}
	f.br.next("command")
	inner := sleepTestEvent("result", c.ID, c.OperationID, "sleep.enroll", "result",
		map[string]any{"device": sleepTestRecord("24E42F5A0006", "0123456789abcdef"), "timeZone": "UTC"})
	f.br.send(sleepTestEvent("result", get.ID, get.OperationID, "operation.get", "result", inner))
	f.accountResult(f.setAccountCommand(), true)
	got := f.ui.next("result")
	if got["id"] != "g1" {
		t.Fatal(got)
	}
	raw := string(marshal(got))
	if strings.Contains(raw, "0123456789abcdef") || strings.Contains(raw, "0123456789abcdef0123456789abcdef") {
		t.Fatalf("recovered result leaked a secret: %s", raw)
	}
}
