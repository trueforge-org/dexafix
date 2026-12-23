package bodyapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

func TestDeviceScopesAllowOnlyThemselvesAndOnlyForTheirDevice(t *testing.T) {
	for _, tc := range []struct {
		have, need Scope
		ok         bool
	}{
		{ScopeDeviceMove, ScopeDeviceMove, false}, // Allows never says yes to a device scope: the device must match, see AllowsDevice
		{ScopeAdmin, ScopeDeviceMove, false}, {ScopeAdmin, ScopeDeviceUnattributed, false},
		{ScopeDeviceMove, ScopeRead, false}, {ScopeDeviceUnattributed, ScopeRead, false}, {ScopeDeviceUnattributed, ScopeAdmin, false},
	} {
		if got := tc.have.Allows(tc.need); got != tc.ok {
			t.Errorf("%q allows %q = %v, want %v", tc.have, tc.need, got, tc.ok)
		}
	}
	c := Claims{Scope: ScopeDeviceMove, Device: "device:1"}
	for name, ok := range map[string]bool{
		"same":         c.AllowsDevice(ScopeDeviceMove, "device:1"),
		"other device": c.AllowsDevice(ScopeDeviceMove, "device:2"),
		"other scope":  c.AllowsDevice(ScopeDeviceUnattributed, "device:1"),
		"ranked need":  c.AllowsDevice(ScopeRead, "device:1"),
		"no device":    Claims{Scope: ScopeDeviceMove}.AllowsDevice(ScopeDeviceMove, ""),
		"ranked token": Claims{Scope: ScopeAdmin, Device: "device:1"}.AllowsDevice(ScopeDeviceMove, "device:1"),
	} {
		if want := name == "same"; ok != want {
			t.Errorf("%s: %v", name, ok)
		}
	}
}

func TestATokenKeepsItsDeviceAndOnlyDeviceScopesHaveOne(t *testing.T) {
	s, pub := newPair(t)
	v := NewVerifier(pub)
	now := time.Now()
	c, err := v.Verify(must.Value(s.Sign(3, ScopeDeviceMove, "device:9", nil, now)), now)
	if err != nil || c.Device != "device:9" || c.Scope != ScopeDeviceMove || c.Subject != 3 {
		t.Fatalf("device token: %+v %v", c, err)
	}
	if c, err = v.Verify(must.Value(s.Sign(0, ScopeDeviceUnattributed, "device:9", nil, now)), now); err != nil || c.Subject != 0 {
		t.Fatalf("unattributed token: %+v %v", c, err)
	}
	for name, tok := range map[string]string{
		"a device scope without a device": must.Value(s.Sign(3, ScopeDeviceMove, "", nil, now)),
		"a ranked scope with a device":    must.Value(s.Sign(3, ScopeWrite, "device:9", nil, now)),
		"an unknown scope with a device":  must.Value(s.Sign(3, "device-admin", "device:9", nil, now)),
	} {
		if _, err := v.Verify(tok, now); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// A token cannot be re-aimed at another device.
	tok := must.Value(s.Sign(3, ScopeDeviceMove, "device:9", nil, now))
	if _, err := v.Verify(tamper(t, tok, "device:9", "device:8"), now); err == nil {
		t.Error("a token for another device was accepted")
	}
}

func TestDeviceConflictHasItsOwnCodeAndStatus(t *testing.T) {
	if StatusFor(CodeConflict) != http.StatusConflict || !errors.Is(&Error{Code: CodeConflict, Message: "x"}, ErrConflict) {
		t.Error("conflict")
	}
}

func TestDeviceCallsUseTheirPathsScopesAndTokens(t *testing.T) {
	ctx := context.Background()
	s, pub := newPair(t)
	v := NewVerifier(pub)
	var method, path, query, body string
	var primary, target Claims
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		var sb strings.Builder
		buf := make([]byte, 4096)
		n, _ := r.Body.Read(buf)
		sb.Write(buf[:n])
		body = sb.String()
		primary, target = Claims{}, Claims{}
		primary, _ = v.Verify(r.Header.Get(HeaderToken), time.Now())
		if h := r.Header.Get(HeaderTargetToken); h != "" {
			target, _ = v.Verify(h, time.Now())
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/move"):
			w.Write([]byte(`{"id":77}`))
		case strings.HasSuffix(r.URL.Path, "/purge"):
			w.Write([]byte(`{"deleted":4}`))
		case strings.HasSuffix(r.URL.Path, "/claim"), r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"id":5}`))
		case strings.HasSuffix(r.URL.Path, "/readings"):
			w.Write([]byte(`{"items":[{"id":1,"user_id":2,"moved_from":3}],"next":"c"}`))
		case strings.HasSuffix(r.URL.Path, "/unattributed"):
			w.Write([]byte(`{"items":[{"id":9,"scale_ref":"device:7"}],"next":"d"}`))
		default:
			w.Write([]byte(`{"id":9,"scale_ref":"device:7"}`))
		}
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, nil, "secret", s)
	if err != nil {
		t.Fatal(err)
	}
	const dev = "device:7"
	base := Prefix + "/devices/device:7"

	rs, next, err := c.DeviceReadings(ctx, dev, Page{Limit: 50})
	if err != nil || next != "c" || len(rs) != 1 || rs[0].MovedFrom != 3 || rs[0].UserID != 2 || method != "GET" || path != base+"/readings" || query != "limit=50" ||
		primary.Scope != ScopeDeviceMove || primary.Device != dev || primary.Subject != 0 {
		t.Fatalf("readings: %+v %q %v %s %s ?%s %+v", rs, next, err, method, path, query, primary)
	}
	id, err := c.MoveReading(ctx, dev, "AA", 11, 12, 6)
	if err != nil || id != 77 || method != "POST" || path != base+"/readings/6/move" || !strings.Contains(body, `"device_id":"AA"`) ||
		primary.Scope != ScopeDeviceMove || primary.Subject != 11 || primary.Device != dev || target.Scope != ScopeDeviceMove || target.Subject != 12 || target.Device != dev {
		t.Fatalf("move: %d %v %s %s %s %+v %+v", id, err, method, path, body, primary, target)
	}
	in := UnattributedInput{MeasuredAt: time.Now(), Group: models.UnattributedGroup{Reason: "unknown_user"}}
	if id, err = c.AddUnattributed(ctx, dev, in); err != nil || id != 5 || method != "POST" || path != base+"/unattributed" || primary.Scope != ScopeDeviceUnattributed || primary.Subject != 0 || !strings.Contains(body, "unknown_user") {
		t.Fatalf("add: %d %v %s %s %+v", id, err, method, path, primary)
	}
	items, next, err := c.Unattributed(ctx, dev, Page{})
	if err != nil || next != "d" || len(items) != 1 || items[0].ID != 9 || path != base+"/unattributed" || method != "GET" || primary.Scope != ScopeDeviceUnattributed {
		t.Fatalf("list: %+v %q %v", items, next, err)
	}
	if g, err := c.GetUnattributed(ctx, dev, 9); err != nil || g.ScaleRef != dev || path != base+"/unattributed/9" {
		t.Fatalf("get: %+v %v %s", g, err, path)
	}
	if err := c.DeleteUnattributed(ctx, dev, 9); err != nil || method != "DELETE" || path != base+"/unattributed/9" {
		t.Fatalf("delete: %v %s %s", err, method, path)
	}
	u := Subject{ID: 21, Params: EstimateParams{Timezone: "UTC", AthleteDefault: true}}
	if _, err := c.ClaimUnattributed(ctx, dev, "AA", 9, u); err != nil || method != "POST" || path != base+"/unattributed/9/claim" ||
		primary.Scope != ScopeDeviceUnattributed || primary.Subject != 0 || target.Subject != 21 || target.Scope != ScopeDeviceMove || target.Device != dev ||
		target.Params == nil || !target.Params.AthleteDefault {
		t.Fatalf("claim: %v %s %s %+v %+v", err, method, path, primary, target)
	}
	if _, err := c.UnassignReading(ctx, dev, "AA", 21, 5); err != nil || method != "POST" || path != base+"/readings/5/unassign" ||
		primary.Subject != 21 || primary.Scope != ScopeDeviceMove || primary.Device != dev {
		t.Fatalf("unassign: %v %s %s %+v", err, method, path, primary)
	}
	if DeviceRef(7) != "device:7" {
		t.Errorf("ref %q", DeviceRef(7))
	}
	if n, err := c.PurgeUnattributed(ctx, 30); err != nil || n != 4 || path != Prefix+"/unattributed/purge" || primary.Scope != ScopeAdmin || !strings.Contains(body, `"days":30`) {
		t.Fatalf("purge: %d %v %s %+v", n, err, path, primary)
	}
}

func TestDeviceCallsReportAFailingServiceAndTokensThatCannotBeSigned(t *testing.T) {
	ctx := context.Background()
	c := newClientFor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"code":"conflict","message":"already exists"}`))
	})
	if _, err := c.MoveReading(ctx, "device:7", "AA", 1, 2, 3); !errors.Is(err, ErrConflict) {
		t.Errorf("move: %v", err)
	}
	nan := nanValue()
	if _, err := c.ClaimUnattributed(ctx, "device:7", "AA", 3, Subject{ID: 2, Params: EstimateParams{HeightCm: &nan}}); err == nil || errors.Is(err, ErrConflict) {
		t.Errorf("claim with unsignable parameters: %v", err)
	}
	if _, err := c.ClaimUnattributed(ctx, "device:7", "AA", 3, Subject{ID: 2}); !errors.Is(err, ErrConflict) {
		t.Errorf("claim: %v", err)
	}
	// A move whose target token cannot be signed is not sent: break the signer with a bad clock? The
	// move token carries no parameters, so it always signs; the error branch is the claim's.
	if _, err := c.PurgeUnattributed(ctx, 1); !errors.Is(err, ErrConflict) {
		t.Errorf("purge: %v", err)
	}
}

func nanValue() float64 { return math.NaN() }
