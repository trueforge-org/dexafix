package matstore

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/trueforge-org/dexafix/pkg/store/valkeystate"
)

func openValkey(t *testing.T) (*Valkey, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	c, err := valkeystate.Open(ctx, "redis://"+mr.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return NewValkey(c.Raw()), mr
}

func TestValkeyState(t *testing.T) {
	v, mr := openValkey(t)
	runStateTests(t, v, nil)
	if n, err := v.Purge(ctx, t0, 100); n != 0 || err != nil {
		t.Fatalf("purge: %d %v", n, err)
	}
	if len(mr.Keys()) == 0 {
		t.Fatal("nothing under the prefix")
	}
	for _, k := range mr.Keys() {
		if !strings.HasPrefix(k, "wsm02:") {
			t.Fatalf("key %q outside the prefix", k)
		}
	}
}

func TestValkeyKeysExpireByThemselves(t *testing.T) {
	v, mr := openValkey(t)
	if err := v.IssueCode(ctx, "a", "c1", t0); err != nil {
		t.Fatal(err)
	}
	if err := v.CreateSession(ctx, Session{TokenHash: "s1", DeviceID: 1, ExpiresAt: t0.Add(time.Minute)}, t0); err != nil {
		t.Fatal(err)
	}
	// A longer session of the same device keeps the index alive for it.
	if err := v.CreateSession(ctx, Session{TokenHash: "s2", DeviceID: 1, ExpiresAt: t0.Add(time.Hour)}, t0); err != nil {
		t.Fatal(err)
	}
	if err := v.CreateSession(ctx, Session{TokenHash: "s3", DeviceID: 1, ExpiresAt: t0.Add(time.Minute)}, t0); err != nil {
		t.Fatal(err)
	}
	mr.FastForward(CodeTTL + time.Second)
	if mr.Exists("wsm02:code:c1") || mr.Exists("wsm02:sess:s1") || !mr.Exists("wsm02:sess:s2") ||
		mr.Exists("wsm02:sess:s3") || !mr.Exists("wsm02:sessdev:1") {
		t.Fatalf("keys: %v", mr.Keys())
	}
}

func TestValkeyFailsClosed(t *testing.T) {
	v, mr := openValkey(t)
	if err := v.CreateSession(ctx, Session{TokenHash: "s", DeviceID: 1, ExpiresAt: t0.Add(time.Hour)}, t0); err != nil {
		t.Fatal(err)
	}
	if err := v.IssueCode(ctx, "a", "c", t0); err != nil {
		t.Fatal(err)
	}
	// An unreadable session is an error, not a missing one.
	mr.Set("wsm02:sess:bad", "{not json")
	if _, err := v.Session(ctx, "bad", t0); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("garbage: %v", err)
	}
	if err := v.DeleteSession(ctx, "bad"); err == nil {
		t.Fatal("garbage session deleted without an error")
	}
	// A code whose own key is gone is not offered.
	mr.Del("wsm02:code:c")
	if got, err := v.LiveCodes(ctx, t0); err != nil || len(got) != 0 {
		t.Fatalf("code without key: %+v %v", got, err)
	}

	mr.Close()
	now := t0
	for name, err := range map[string]error{
		"issue":   v.IssueCode(ctx, "a", "d", now),
		"consume": v.ConsumeCode(ctx, "c", now),
		"create":  v.CreateSession(ctx, Session{TokenHash: "x", ExpiresAt: now.Add(time.Hour)}, now),
		"delete":  v.DeleteSession(ctx, "s"),
		"device":  v.DeleteDeviceSessions(ctx, 1),
	} {
		if err == nil {
			t.Errorf("%s: no error with the server gone", name)
		}
	}
	if _, err := v.Session(ctx, "s", now); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("session: %v", err)
	}
	if _, err := v.LiveCodes(ctx, now); err == nil {
		t.Error("live codes: no error")
	}
}

func TestValkeyLiveCodesFailsWhenTheLookupFails(t *testing.T) {
	v, mr := openValkey(t)
	if err := v.IssueCode(ctx, "a", "c", t0); err != nil {
		t.Fatal(err)
	}
	// The pool key of the wrong type makes the script fail.
	mr.Del("wsm02:codes")
	mr.Set("wsm02:codes", "x")
	if _, err := v.LiveCodes(ctx, t0); err == nil {
		t.Fatal("expected an error")
	}
}

func TestValkeyIssueFailsOnAWrongTypedPool(t *testing.T) {
	v, mr := openValkey(t)
	mr.Set("wsm02:codes", "x")
	if err := v.IssueCode(ctx, "a", "c", t0); err == nil {
		t.Fatal("expected an error")
	}
}

func TestValkeySessionIndexFailuresAreReported(t *testing.T) {
	v, mr := openValkey(t)
	mr.Set("wsm02:sessdev:1", "not a zset")
	if err := v.CreateSession(ctx, Session{TokenHash: "c", DeviceID: 1, ExpiresAt: t0.Add(time.Hour)}, t0); err == nil {
		t.Fatal("create on a wrong-typed index: no error")
	}
	mr.Del("wsm02:sessdev:1")
	if err := v.CreateSession(ctx, Session{TokenHash: "s", DeviceID: 1, ExpiresAt: t0.Add(time.Hour)}, t0); err != nil {
		t.Fatal(err)
	}
	mr.Del("wsm02:sessdev:1")
	mr.Set("wsm02:sessdev:1", "not a zset")
	if err := v.DeleteSession(ctx, "s"); err == nil {
		t.Fatal("delete on a wrong-typed index: no error")
	}
	if err := v.DeleteDeviceSessions(ctx, 1); err == nil {
		t.Fatal("device delete on a wrong-typed index: no error")
	}
}
