package bridgebackend

import (
	"context"
	"errors"
	"testing"
	"time"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

func TestChangeVerificationIsBoundToTheSelectedDeviceTheLinkAndTheConnection(t *testing.T) {
	r := newRig(t, slow)
	var asked []Actor
	r.b.cfg.ChangeTarget = func(_ context.Context, a Actor, c bridgeproto.Command) (ChangeTarget, error) {
		asked = append(asked, a)
		if a.ChangeID == 99 {
			return ChangeTarget{}, ErrSleepDenied
		}
		return ChangeTarget{Model: bridgeproto.SleepModel, MAC: "24E42F5A0001"}, nil
	}
	var keys []Actor
	r.b.cfg.ChangeKey = func(_ context.Context, a Actor, mac string) (string, error) {
		keys = append(keys, a)
		if a.IP == "key-fails" {
			return "", errors.New("key unavailable")
		}
		if a.IP == "key-invalid" {
			return "short", nil
		}
		return "0123456789abcdef0123456789abcdef", nil
	}
	br := r.bridge("a")
	snapshot := map[string]any{"sleep": map[string]any{"version": 1, "change": true}, "state": "connected", "deviceId": "sim-mat", "connectionGeneration": 7,
		"mat": map[string]any{"model": "WSM02", "mac": "24E42F5A0001", "supported": true, "capabilities": map[string]any{
			"wifi": true, "serverTarget": true, "completeSetup": true, "reboot": true}}}
	hello := map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "hello", "snapshot": snapshot}
	br.send(hello)
	br.sync()
	ui, client := r.panel()
	change := admin
	change.ChangeID = 17
	dev, gen := "sim-mat", int64(7)
	cmd := func(name, params string) bridgeproto.Command {
		c := command(t, client, "c-"+name+time.Now().Format("150405.000000000"), name, params)
		c.DeviceID, c.ConnectionGeneration = &dev, &gen
		return c
	}
	send := func(c bridgeproto.Command, want error) {
		t.Helper()
		if err := r.b.Command(context.Background(), change, c); !errors.Is(err, want) {
			t.Fatalf("%s: got %v want %v", c.Name, err, want)
		}
	}
	send(command(t, client, "c0", "device.enroll", `{"approved":true}`), ErrSleepDenied)
	serverOnly := bridgeproto.Command{ID: "c1", OperationID: "o-c1", Name: bridgeproto.CmdSleepSetAccount,
		Parameters: []byte(`{"userId":1,"secret":"0123456789abcdef0123456789abcdef"}`), ReplyTo: client}
	send(serverOnly, ErrSleepDenied)
	bad := command(t, client, "c2", "device.probe", `{}`)
	bad.DeviceID, bad.ConnectionGeneration = &dev, &gen
	send(bad, ErrSleepDenied)
	denied := change
	denied.ChangeID = 99
	if err := r.b.Command(context.Background(), denied, command(t, client, "c3", "bridge.describe", `{}`)); !errors.Is(err, ErrSleepDenied) {
		t.Fatalf("denied change target: got %v want %v", err, ErrSleepDenied)
	}
	// A command before the probe: it does not have a grant.
	send(cmd("sleep.set_server", `{"host":"mat.example","transport":"https"}`), wrongChangeDevice)
	r.b.mu.Lock()
	snapshot["sleep"].(map[string]any)["change"] = false
	br.send(hello)
	r.b.mu.Unlock()
	br.sync()
	send(cmd("sleep.disconnect", `{}`), nil)
	br.next("command")
	r.b.mu.Lock()
	snapshot["sleep"].(map[string]any)["change"] = true
	br.send(hello)
	r.b.mu.Unlock()
	br.sync()
	probe := cmd("sleep.change.probe", `{}`)
	send(probe, nil)
	p := br.next("command")
	// A mismatched MAC never obtains the key and does not establish the grant.
	br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "result", "id": p["id"], "operationId": p["operationId"], "name": "sleep.change.probe", "deviceId": dev, "connectionGeneration": 7, "result": map[string]any{"mac": "24E42F5A0002"}})
	ui.next("error")
	probe.ID += "-2"
	probe.OperationID += "-2"
	send(probe, nil)
	br.next("command")
	br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "result", "id": probe.ID, "operationId": probe.OperationID, "name": "sleep.change.probe", "deviceId": dev, "connectionGeneration": 7, "result": map[string]any{"mac": "24E42F5A0001"}})
	ui.next("result")
	if len(keys) != 0 || len(asked) == 0 {
		t.Fatalf("wrong challenge read key %d", len(keys))
	}
	// The server signs in with its own marker, and the browser cannot submit that marker.
	probe.ID += "-3"
	probe.OperationID += "-3"
	send(probe, nil)
	p = br.next("command")
	br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "result", "id": p["id"], "operationId": p["operationId"], "name": "sleep.change.probe", "deviceId": dev, "connectionGeneration": 7, "result": map[string]any{"mac": "24E42F5A0001"}})
	sign := br.next("command")
	if sign["name"] != "sleep.sign_in" || sign["parameters"].(map[string]any)["secret"] != "0123456789abcdef0123456789abcdef" {
		t.Fatal("server did not sign in")
	}
	br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "result", "id": sign["id"], "operationId": sign["operationId"], "name": "sleep.sign_in", "deviceId": dev, "connectionGeneration": 7, "result": map[string]any{"mac": "24E42F5A0001", "model": "WSM02"}})
	ui.next("result")
	if _, err := bridgeproto.ParseBrowserCommand([]byte(`{"id":"b1","operationId":"bo1","name":"sleep.sign_in","parameters":{"mac":"24E42F5A0001","secret":"0123456789abcdef0123456789abcdef"}}`)); err == nil {
		t.Fatal("browser sign-in accepted")
	}
	if _, err := bridgeproto.ParseBrowserCommand([]byte(`{"id":"b2","operationId":"bo2","name":"sleep.set_server","parameters":{"host":"mat.example","transport":"https","change":true}}`)); err == nil {
		t.Fatal("browser forged change marker")
	}
	write := cmd("sleep.set_server", `{"host":"mat.example","transport":"https"}`)
	send(write, nil)
	p = br.next("command")
	if p["parameters"].(map[string]any)["change"] != true {
		t.Fatal("server did not mark the write")
	}
	// Stale generation and another actor get no grant.
	stale := write
	stale.ID += "s"
	g := int64(6)
	stale.ConnectionGeneration = &g
	send(stale, wrongChangeDevice)
	other := change
	other.ChangeID = 18
	if err := r.b.Command(context.Background(), other, write); !errors.Is(err, wrongChangeDevice) {
		t.Fatal(err)
	}
	actorKey := change
	actorKey.IP = "key-invalid"
	_ = actorKey
}

func TestChangeRefusesMissingCallbacks(t *testing.T) {
	r := newRig(t, slow)
	br := r.bridge("a")
	snap := map[string]any{"sleep": map[string]any{"version": 1, "change": true}, "state": "connected", "deviceId": "sim-mat", "connectionGeneration": 7,
		"mat": map[string]any{"model": "WSM02", "mac": "24E42F5A0001", "supported": true, "capabilities": map[string]any{
			"wifi": true, "serverTarget": true, "reboot": true}}}
	br.send(map[string]any{"protocol": "yow.bridge", "version": 1, "kind": "hello", "snapshot": snap})
	br.sync()
	_, client := r.panel()
	change := admin
	change.ChangeID = 17
	c := command(t, client, "x1", "sleep.change.probe", `{}`)
	dev, gen := "sim-mat", int64(7)
	c.DeviceID, c.ConnectionGeneration = &dev, &gen
	if err := r.b.Command(context.Background(), change, c); !errors.Is(err, ErrSleepDenied) {
		t.Fatalf("missing callback: %v", err)
	}
	r.b.cfg.ChangeTarget = func(context.Context, Actor, bridgeproto.Command) (ChangeTarget, error) {
		return ChangeTarget{}, ErrDisconnected
	}
	if err := r.b.Command(context.Background(), change, c); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("target errors must not become permission refusals: %v", err)
	}
	r.b.cfg.ChangeTarget = func(context.Context, Actor, bridgeproto.Command) (ChangeTarget, error) {
		return ChangeTarget{Model: "WSM02", MAC: "24E42F5A0001"}, nil
	}
	if err := r.b.Command(context.Background(), change, c); !errors.Is(err, ErrSleepDenied) {
		t.Fatalf("missing key callback: %v", err)
	}
}
