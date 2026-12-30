package bridgebackend

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

func sleepRunCheck(t *testing.T, r *rig, a Actor, name, params string) error {
	t.Helper()
	c, err := bridgeproto.ParseBrowserCommand([]byte(`{"id":"c","operationId":"o","name":"` + name + `","parameters":` + params + `}`))
	if err != nil {
		c, err = bridgeproto.ParseCommand([]byte(`{"protocol":"yow.bridge","version":1,"kind":"command","id":"c","operationId":"o","name":"` + name + `","parameters":` + params + `}`))
	}
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.b.sleepRun(context.Background(), a, c, r.br.HelperID)
	return err
}

func TestSleepLocalSnapshotAndStaleLinks(t *testing.T) {
	byGeneration := int64(7)
	connected := json.RawMessage(`{"sleep":{"version":1},"state":"connected","deviceId":"scale","connectionGeneration":7,"device":{"model":"WBS13"}}`)
	mat := json.RawMessage(`{"sleep":{"version":1},"state":"connected","deviceId":"mat","connectionGeneration":7,"mat":{"model":"WSM02"}}`)
	for _, tc := range []struct {
		name, device string
		gen          *int64
		raw          json.RawMessage
		ok           bool
	}{
		{"scale not a mat", "scale", &byGeneration, connected, false},
		{"mat", "mat", &byGeneration, mat, true},
		{"no version", "mat", &byGeneration, json.RawMessage(`{"state":"connected","deviceId":"mat","connectionGeneration":7,"mat":{"model":"WSM02"}}`), false},
		{"stale generation", "mat", new(int64), mat, false},
		{"stale separate link", "mat", new(int64), connected, false},
		{"no generation", "mat", nil, mat, false},
		{"disconnected", "mat", &byGeneration, json.RawMessage(`{"sleep":{"version":1},"state":"disconnected"}`), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := bridgeproto.ParseBrowserCommand([]byte(`{"id":"i","operationId":"o","name":"sleep.probe","parameters":{}}`))
			c.DeviceID, c.ConnectionGeneration = &tc.device, tc.gen
			if got := sleepLink(tc.raw, c); got != tc.ok {
				t.Fatal(got)
			}
		})
	}
	c, _ := bridgeproto.ParseBrowserCommand([]byte(`{"id":"i","operationId":"o","name":"sleep.scan.start","parameters":{}}`))
	if !sleepLink(nil, c) {
		t.Fatal("scan does not require a mat link")
	}
	if matArtifact(connected) || !matArtifact(json.RawMessage(`{"artifacts":[{"model":"WSM02"}]}`)) {
		t.Fatal("artifact exposure")
	}
	got := safeSleepFields(json.RawMessage(`{"name":"sleep.wifi.join","error":{"message":"bad secret"},"mat":{},"device":{"secret":"raw"}}`))
	if string(got) != string(sleepFailure[0:0])+`{"error":`+string(sleepFailure)+`,"mat":{},"name":"sleep.wifi.join"}` {
		t.Fatalf("filtered: %s", got)
	}
	if string(safeSleepFields(nil)) != "" {
		t.Fatal("nil changed")
	}
}

func TestSleepAuthorizationAtSubmissionAndDispatch(t *testing.T) {
	r := newRig(t, quick)
	r.b.cfg.SleepOwner = func(_ context.Context, u, h int64) bool { return u == admin.UserID && h == 0 }
	r.b.cfg.SleepHost = func(context.Context) string { return "mat.example" }
	r.bridge("run-a")
	client := clientPrefix(admin.holder()) + "x"
	actor := Actor{UserID: admin.UserID}
	pin, _ := yowprofile.SleepFirmwareFor(bridgeproto.SleepModel)
	sha := pin.Builds[0].SHA256
	r.b.cfg.SleepBuild = func(s string) bool { return s == sha }
	r.b.mu.Lock()
	r.b.lineOf(admin.holder()).snapshot = json.RawMessage(`{"sleep":{"version":1},"state":"disconnected"}`)
	r.b.mu.Unlock()
	if err := r.b.dispatch(r.line().helper, actor, command(t, client, "scan", "sleep.scan.start", `{"durationSeconds":15}`)); err != nil {
		t.Fatal(err)
	}
	if err := r.b.dispatch(r.line().helper, actor, command(t, client, "model", "sleep.scan.start", `{"durationSeconds":15}`)); err != nil {
		t.Fatal(err)
	}
	// Wrong household, missing callback, non-HTTPS and a different host all fail closed.
	for _, a := range []Actor{{UserID: admin.UserID, Household: 9}, Actor{UserID: admin.UserID, Household: -1}, {}} {
		if err := sleepRunCheck(t, r, a, "sleep.scan.start", `{}`); !errors.Is(err, ErrSleepDenied) {
			t.Fatal(err)
		}
	}
	owner := r.b.cfg.SleepOwner
	r.b.cfg.SleepOwner = nil
	if err := sleepRunCheck(t, r, actor, "sleep.scan.start", `{}`); !errors.Is(err, ErrSleepDenied) {
		t.Fatal(err)
	}
	r.b.cfg.SleepOwner = owner
	_ = actor
	if err := sleepRunCheck(t, r, actor, "sleep.set_server", `{"host":"evil.example","transport":"https"}`); !errors.Is(err, ErrSleepDenied) {
		t.Fatal(err)
	}
	if err := sleepRunCheck(t, r, actor, "sleep.set_server", `{"host":"mat.example","transport":"http"}`); !errors.Is(err, ErrSleepDenied) {
		t.Fatal(err)
	}
	if err := sleepRunCheck(t, r, actor, "sleep.set_server", `{"host":"MAT.example","transport":"https"}`); err != nil {
		t.Fatal(err)
	}
	if err := sleepRunCheck(t, r, actor, "sleep.install", `{"artifactId":"x","sha256":"`+sha+`"}`); err != nil {
		t.Fatal(err)
	}
	if err := sleepRunCheck(t, r, actor, "sleep.install", `{"artifactId":"x","sha256":"`+pin.Stock.SHA256+`"}`); !errors.Is(err, ErrSleepDenied) {
		t.Fatal(err)
	}
	r.b.cfg.SleepBuild = nil
	if err := sleepRunCheck(t, r, actor, "sleep.install", `{"artifactId":"x","sha256":"`+sha+`"}`); !errors.Is(err, ErrSleepDenied) {
		t.Fatal(err)
	}
	for _, c := range []struct{ n, p string }{
		{"sleep.wifi.join", `{"ssid":"a","password":"secret"}`}, {"sleep.complete", `{}`}, {"sleep.enroll", `{"approved":true}`},
	} {
		if err := sleepRunCheck(t, r, actor, c.n, c.p); err != nil {
			t.Fatalf("%s: %v", c.n, err)
		}
	}
	for _, c := range []struct{ n, p string }{
		{"sleep.artifact.begin", `{"size":200,"sha256":"` + sha + `","filename":"x"}`}, {"sleep.set_account", `{"userId":1,"secret":"0123456789abcdef0123456789abcdef"}`},
	} {
		if err := sleepRunCheck(t, r, actor, c.n, c.p); !errors.Is(err, ErrSleepDenied) {
			t.Fatalf("%s: %v", c.n, err)
		}
	}
	r.line().helper.run = "stale"
	if err := r.b.dispatch(r.line().helper, actor, command(t, client, "gone", "sleep.scan.start", `{}`)); !errors.Is(err, ErrDisconnected) {
		t.Fatal(err)
	}
}
