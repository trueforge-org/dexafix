package bridgebackend

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

func TestSleepEnrolHelpers(t *testing.T) {
	for in, want := range map[string]string{
		"24E42F5A0001": "24E42F5A0001", "24:e4:2f:5a:00:01": "24E42F5A0001",
		" 24e42f5a0001 ": "24E42F5A0001", "24E42F5A000": "", "24E42F5A00GG": "", "24E42F5A00012": "",
	} {
		if got := sleepMAC(in); got != want {
			t.Errorf("sleepMAC(%q) = %q, want %q", in, got, want)
		}
	}
	dev, gen := "sim-mat", int64(7)
	good := json.RawMessage(`{"sleep":{"version":1},"state":"connected","deviceId":"sim-mat","connectionGeneration":7,"mat":{"model":"WSM02","mac":"24E42F5A0001"}}`)
	for name, tc := range map[string]struct {
		raw  json.RawMessage
		dev  *string
		gen  *int64
		want bool
	}{
		"good":             {good, &dev, &gen, true},
		"empty":            {nil, &dev, &gen, false},
		"bad json":         {json.RawMessage(`{`), &dev, &gen, false},
		"no sleep":         {json.RawMessage(`{"state":"connected"}`), &dev, &gen, false},
		"not connected":    {json.RawMessage(`{"sleep":{"version":1},"state":"disconnected"}`), &dev, &gen, false},
		"wrong device":     {good, new(string), &gen, false},
		"nil device":       {good, nil, &gen, false},
		"wrong generation": {good, &dev, new(int64), false},
		"nil generation":   {good, &dev, nil, false},
		"no mat":           {json.RawMessage(`{"sleep":{"version":1},"state":"connected","deviceId":"sim-mat","connectionGeneration":7}`), &dev, &gen, false},
		"wrong mat":        {json.RawMessage(`{"sleep":{"version":1},"state":"connected","deviceId":"sim-mat","connectionGeneration":7,"mat":{"model":"WBS13"}}`), &dev, &gen, false}} {
		if got := sleepLinked(tc.raw, tc.dev, tc.gen); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}

	b := &Broker{t: Timings{}.withDefaults(), lines: map[string]*line{}}
	h := &helperConn{}
	if b.sleepMACFor(h) != "" {
		t.Fatal("a helper without a line found a MAC")
	}
	l := &line{id: "h1", helper: h, sleeps: map[string]sleepWanted{}}
	h.line = l
	b.lines["h1"] = l
	l.snapshot = json.RawMessage(`{"mat":{"model":"WSM02","mac":"24:e4:2f:5a:00:01"}}`)
	if got := b.sleepMACFor(h); got != "24E42F5A0001" {
		t.Fatalf("probed MAC: %q", got)
	}
	l.snapshot = json.RawMessage(`{"mat":{"model":"WSM02","mac":"bad"}}`)
	if got := b.sleepMACFor(h); got != "" {
		t.Fatalf("bad MAC: %q", got)
	}
	l.snapshot = json.RawMessage(`not json`)
	if got := b.sleepMACFor(h); got != "" {
		t.Fatalf("bad snapshot: %q", got)
	}
	if got := b.sleepMACFor(&helperConn{line: l}); got != "" {
		t.Fatalf("another socket: %q", got)
	}
	l.sleepProbed = "24E42F5A0002"
	if got := b.sleepMACFor(h); got != "24E42F5A0002" {
		t.Fatalf("probed MAC on the line: %q", got)
	}
	l.sleepProbed = ""

	// startSleepEnrol's own refusals, including the time zone fallback.
	got := bridgeproto.SleepEnrolment{Record: bridgeproto.SleepRecord{MAC: "24E42F5A0001"}}
	if err := b.startSleepEnrol(h, l, sleepWanted{timeZone: "Europe/Amsterdam"}, got, bridgeproto.BrowserEvent{}, "u1"); err == nil {
		t.Fatal("missing callbacks accepted")
	}
	b.cfg.SleepEnrol = func(context.Context, Actor, SleepEnrolment) error { return nil }
	b.cfg.SleepAccount = func(context.Context, Actor, string) (SleepAccount, error) {
		return SleepAccount{UserID: 1, Secret: strings.Repeat("a", 32)}, nil
	}
	b.cfg.SleepComplete = func(context.Context, Actor, string) error { return nil }
	b.closed = true
	if err := b.startSleepEnrol(h, l, sleepWanted{timeZone: "Europe/Amsterdam"}, got, bridgeproto.BrowserEvent{}, "u1"); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("closed broker: %v", err)
	}
	b.closed = false
	l.helper = &helperConn{}
	if err := b.startSleepEnrol(h, l, sleepWanted{}, got, bridgeproto.BrowserEvent{}, "u1"); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("wrong helper: %v", err)
	}
	l.helper = h
	l.sleepFlow = &sleepFlow{}
	if err := b.startSleepEnrol(h, l, sleepWanted{}, got, bridgeproto.BrowserEvent{}, "u1"); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("flow already running: %v", err)
	}
	l.sleepFlow = nil

	// execute refuses a context that already ended.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &sleepFlow{b: b, h: h, l: l, ctx: ctx, cancel: cancel, replies: make(chan bridgeproto.Event, 1)}
	if out := f.execute(sleepWanted{}); out.Kind != bridgeproto.KindError {
		t.Fatalf("cancelled execute: %+v", out)
	}
}

func TestSleepSetAccountBranches(t *testing.T) {
	base := func(t *testing.T) (*Broker, *line, *helperConn, *sleepFlow) {
		t.Helper()
		b := &Broker{t: Timings{}.withDefaults(), lines: map[string]*line{}}
		h := &helperConn{out: make(chan []byte, 4)}
		l := &line{id: "h1", helper: h, sleeps: map[string]sleepWanted{}}
		h.line = l
		b.lines["h1"] = l
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		f := &sleepFlow{b: b, h: h, l: l, ctx: ctx, cancel: cancel, replies: make(chan bridgeproto.Event, 1)}
		l.sleepFlow = f
		l.snapshot = json.RawMessage(`{"sleep":{"version":1},"state":"connected","deviceId":"sim-mat","connectionGeneration":7,"mat":{"model":"WSM02","mac":"24E42F5A0001"}}`)
		return b, l, h, f
	}
	acct := SleepAccount{UserID: 1, Secret: strings.Repeat("a", 32)}
	sw := sleepWanted{deviceID: strPtr("sim-mat"), generation: int64Ptr(7)}

	t.Run("cancelled before sending", func(t *testing.T) {
		b, _, _, f := base(t)
		f.ctx, f.cancel = context.WithCancel(context.Background())
		f.cancel()
		if _, err := b.sleepSetAccount(f, sw, acct); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
	t.Run("closed broker", func(t *testing.T) {
		b, _, _, f := base(t)
		b.closed = true
		if _, err := b.sleepSetAccount(f, sw, acct); !errors.Is(err, ErrDisconnected) {
			t.Fatal(err)
		}
	})
	t.Run("link changed", func(t *testing.T) {
		b, l, _, f := base(t)
		l.snapshot = json.RawMessage(`{"state":"disconnected"}`)
		if _, err := b.sleepSetAccount(f, sw, acct); !errors.Is(err, ErrDisconnected) {
			t.Fatal(err)
		}
	})
	t.Run("write failed", func(t *testing.T) {
		b, _, h, f := base(t)
		h.gone.Store(true)
		if _, err := b.sleepSetAccount(f, sw, acct); !errors.Is(err, ErrDisconnected) {
			t.Fatal(err)
		}
	})
	t.Run("busy then cancelled", func(t *testing.T) {
		b, l, h, f := base(t)
		b.t.Busy = time.Hour
		done := make(chan error, 1)
		go func() {
			_, err := b.sleepSetAccount(f, sw, acct)
			done <- err
		}()
		var rawCmd []byte
		select {
		case rawCmd = <-h.out:
		case <-time.After(3 * time.Second):
			t.Fatal("no command")
		}
		var c struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(rawCmd, &c)
		raw, _ := json.Marshal(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "error", "id": c.ID, "operationId": c.ID,
			"name": bridgeproto.CmdSleepSetAccount, "error": map[string]any{"code": "BUSY", "message": "DEVICE_BUSY: another operation"}})
		e, err := bridgeproto.ParseEvent(raw)
		if err != nil {
			t.Fatal(err)
		}
		b.reply(l, e)
		f.cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("still waiting")
		}
	})
}

func strPtr(s string) *string { return &s }
func int64Ptr(n int64) *int64 { return &n }

func TestSleepEnrolFlowCancelsOnRevokeReconnectAndBridgeError(t *testing.T) {
	t.Run("revoke", func(t *testing.T) {
		f := newSleepFlowRig(t, slow)
		c := f.sendEnroll("e1", "", "UTC")
		f.br.next("command")
		f.replyEnroll(c, sleepTestRecord("24E42F5A0010", "0123456789abcdef"))
		f.setAccountCommand()
		if err := f.r.b.Revoke(context.Background(), "h1"); err != nil {
			t.Fatal(err)
		}
		if e := f.ui.next("error")["error"].(map[string]any); e["retryable"] != true {
			t.Fatal(e)
		}
		wait(t, func() bool {
			f.r.b.mu.Lock()
			defer f.r.b.mu.Unlock()
			l := f.r.b.lineOf(admin.holder())
			return l == nil || l.sleepFlow == nil
		})
	})
	t.Run("reconnect", func(t *testing.T) {
		f := newSleepFlowRig(t, slow)
		c := f.sendEnroll("e1", "", "UTC")
		f.br.next("command")
		f.replyEnroll(c, sleepTestRecord("24E42F5A0011", "0123456789abcdef"))
		f.setAccountCommand()
		f.r.bridge("a")
		if e := f.ui.next("error")["error"].(map[string]any); e["retryable"] != true {
			t.Fatal(e)
		}
		wait(t, func() bool {
			f.r.b.mu.Lock()
			defer f.r.b.mu.Unlock()
			l := f.r.b.lineOf(admin.holder())
			return l != nil && l.sleepFlow == nil
		})
	})
	t.Run("bridge error is sanitized", func(t *testing.T) {
		f := newSleepFlowRig(t, slow)
		c := f.sendEnroll("e1", "", "UTC")
		f.br.next("command")
		f.br.send(sleepTestEvent("error", c.ID, c.OperationID, "sleep.enroll", "error",
			map[string]any{"code": "FAILED", "message": "echo 0123456789abcdef"}))
		raw := string(marshal(f.ui.next("error")))
		if !strings.Contains(raw, "sleep_failed") || strings.Contains(raw, "0123456789abcdef") {
			t.Fatal(raw)
		}
	})
}

func TestSleepCompleteRequiresTheEnrolledMatAndSleepEnrollListIsBounded(t *testing.T) {
	f := newSleepFlowRig(t, slow)
	// A complete before any enrollment has no stored MAC to verify.
	complete := command(t, f.client, "c1", "sleep.complete", `{}`)
	dev, gen := "sim-mat", int64(7)
	complete.DeviceID, complete.ConnectionGeneration = &dev, &gen
	f.br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "hello", "snapshot": map[string]any{
		"sleep": map[string]any{"version": 1}, "state": "connected", "deviceId": "sim-mat", "connectionGeneration": 7,
		"mat": map[string]any{"model": "WSM02"}}})
	f.br.sync()
	if err := f.r.b.Command(context.Background(), admin, complete); !errors.Is(err, ErrSleepDenied) {
		t.Fatalf("complete without enrollment: %v", err)
	}
	// A probed MAC with a bad form is not used either.
	f.br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "hello", "snapshot": map[string]any{
		"sleep": map[string]any{"version": 1}, "state": "connected", "deviceId": "sim-mat", "connectionGeneration": 7,
		"mat": map[string]any{"model": "WSM02", "mac": "bad"}}})
	f.br.sync()
	if err := f.r.b.Command(context.Background(), admin, complete); !errors.Is(err, ErrSleepDenied) {
		t.Fatalf("complete with a bad MAC: %v", err)
	}
	// A full list of stale sleep.enroll entries is cleared before a new one is recorded.
	f.r.b.mu.Lock()
	l := f.r.b.lineOf(admin.holder())
	for i := 0; i < bridgeproto.MaxPendingCommands; i++ {
		l.sleeps[strconv.Itoa(i)] = sleepWanted{}
	}
	f.r.b.mu.Unlock()
	f.br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "hello", "snapshot": map[string]any{
		"sleep": map[string]any{"version": 1}, "state": "connected", "deviceId": "sim-mat", "connectionGeneration": 7,
		"mat": map[string]any{"model": "WSM02", "mac": "24E42F5A0001"}}})
	f.br.sync()
	f.sendEnroll("e1", "", "UTC")
	f.br.next("command")
	f.r.b.mu.Lock()
	n, present := len(l.sleeps), l.sleeps["o-e1"]
	f.r.b.mu.Unlock()
	if n != 1 || present.at.IsZero() {
		t.Fatalf("sleeps: %d %v", n, present)
	}
}
