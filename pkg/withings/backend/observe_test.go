package scalebackend

import (
	"context"
	"testing"
	"time"

	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

func TestVerifySessionAcceptsOnlyAnActiveEnabledBoundSession(t *testing.T) {
	r := newRig(t)
	id := r.session("tok")
	r.settings.BindAddress = false
	info, ok, err := r.svc.VerifySession(context.Background(), id, "203.0.113.9")
	if err != nil || !ok || info.Model != "WBS13" || info.Firmware != 103 {
		t.Fatalf("info=%+v ok=%v err=%v", info, ok, err)
	}

	for _, token := range []string{"", string(make([]byte, 257))} {
		if _, ok, err := r.svc.VerifySession(context.Background(), token, "203.0.113.9"); ok || err != nil {
			t.Fatalf("token len %d: ok=%v err=%v", len(token), ok, err)
		}
	}
	if _, ok, err := r.svc.VerifySession(context.Background(), "missing", "203.0.113.9"); ok || err != nil {
		t.Fatalf("unknown: ok=%v err=%v", ok, err)
	}

	r.st.sessions["h:closed"] = yowstore.Session{TokenHash: "h:closed", DeviceID: 7, AddrKey: closedSession, ExpiresAt: r.now.Add(time.Hour)}
	if _, ok, err := r.svc.VerifySession(context.Background(), "closed", "203.0.113.9"); ok || err != nil {
		t.Fatalf("closed: ok=%v err=%v", ok, err)
	}

	r.settings.BindAddress = true
	r.st.sessions["h:bound"] = yowstore.Session{TokenHash: "h:bound", DeviceID: 7, AddrKey: AddrKey("203.0.113.9"), ExpiresAt: r.now.Add(time.Hour)}
	if _, ok, err := r.svc.VerifySession(context.Background(), "bound", "203.0.113.10"); ok || err != nil {
		t.Fatalf("bound mismatch: ok=%v err=%v", ok, err)
	}
	if _, ok, err := r.svc.VerifySession(context.Background(), "bound", "203.0.113.9"); !ok || err != nil {
		t.Fatalf("bound match: ok=%v err=%v", ok, err)
	}
	r.settings.BindAddress = false

	r.faults.set("Session")
	if _, ok, err := r.svc.VerifySession(context.Background(), id, "203.0.113.9"); ok || err == nil {
		t.Fatalf("session fault: ok=%v err=%v", ok, err)
	}
	r.faults.on = nil

	r.st.sessions["h:noscale"] = yowstore.Session{TokenHash: "h:noscale", DeviceID: 99, ExpiresAt: r.now.Add(time.Hour)}
	if _, ok, err := r.svc.VerifySession(context.Background(), "noscale", "203.0.113.9"); ok || err != nil {
		t.Fatalf("missing scale: ok=%v err=%v", ok, err)
	}

	r.faults.set("ScaleByDevice")
	if _, ok, err := r.svc.VerifySession(context.Background(), id, "203.0.113.9"); ok || err == nil {
		t.Fatalf("scale fault: ok=%v err=%v", ok, err)
	}
	r.faults.on = nil

	r.st.scales[macKey] = yowstore.Scale{DeviceID: 8, MAC: macKey, Model: "WBS13", Secret: secret, FirmwareVersion: 103}
	r.st.sessions["h:nodev"] = yowstore.Session{TokenHash: "h:nodev", DeviceID: 8, ExpiresAt: r.now.Add(time.Hour)}
	if _, ok, err := r.svc.VerifySession(context.Background(), "nodev", "203.0.113.9"); ok || err != nil {
		t.Fatalf("missing device: ok=%v err=%v", ok, err)
	}
	r.mem.devs[8] = Device{ID: 8, Enabled: true}
	r.faults.set("Device")
	if _, ok, err := r.svc.VerifySession(context.Background(), "nodev", "203.0.113.9"); ok || err == nil {
		t.Fatalf("device fault: ok=%v err=%v", ok, err)
	}
	r.faults.on = nil

	r.mem.devs[8] = Device{ID: 8, Enabled: false}
	if _, ok, err := r.svc.VerifySession(context.Background(), "nodev", "203.0.113.9"); ok || err != nil {
		t.Fatalf("disabled: ok=%v err=%v", ok, err)
	}
	r.mem.devs[8] = Device{ID: 8, Enabled: true}
	r.st.scales[macKey] = yowstore.Scale{DeviceID: 8, MAC: macKey, Model: "NOPE", Secret: secret}
	if _, ok, err := r.svc.VerifySession(context.Background(), "nodev", "203.0.113.9"); ok || err != nil {
		t.Fatalf("unknown model: ok=%v err=%v", ok, err)
	}
}

func TestUnsupportedRepliesCarryTheReasonOnlyWhenUnsupported(t *testing.T) {
	r := newRig(t)
	if resp := r.do("/not-a-route", "action", "x"); resp.Status != 404 || resp.UnsupportedReason != "unknown-path" {
		t.Fatalf("unknown path: %+v", resp)
	}
	if resp := r.do("/once", "action", "invented"); resp.Status != 400 || resp.UnsupportedReason != "unsupported-action" {
		t.Fatalf("unknown action: %+v", resp)
	}
	id := r.session("tok")
	if resp := r.do("/v2/measure", "action", "getlastupdate", "sessionid", id); resp.Status != 400 || resp.UnsupportedReason != "unsupported-action" {
		t.Fatalf("unsupported query action: %+v", resp)
	}
	if resp := r.do("/v2/measure", "action", "getlastupdate", "objects", "devices", "sessionid", id); resp.Status != 200 || resp.UnsupportedReason != "" {
		t.Fatalf("supported query action: %+v", resp)
	}
	if resp := r.do("/once", "action", "probe"); resp.Status != 200 || resp.UnsupportedReason != "" {
		t.Fatalf("supported: %+v", resp)
	}
}
