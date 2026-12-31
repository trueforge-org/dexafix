package mainbackend

import (
	"context"
	"crypto/sha1" //nolint:gosec // the mat checks the image with SHA-1
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	matgateway "github.com/trueforge-org/dexafix/pkg/withings/wsm02/gateway"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matsim "github.com/trueforge-org/dexafix/pkg/withings/wsm02/sim"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

type otaRig struct {
	b        *Backend
	c        *matapi.Client
	id       int64
	data     []byte
	fallback []byte
	target   int
}

func sha1Hex(data []byte) string {
	sum := sha1.Sum(data) //nolint:gosec // the mat's format
	return hex.EncodeToString(sum[:])
}

// newOtaRig builds a Sleep mat backend with synthetic pins and image bytes, without an offer yet.
func newOtaRig(t *testing.T) *otaRig {
	t.Helper()
	b, c, _, id := testMat(t)
	data := []byte("synthetic-sleep-mat-firmware-image")
	fallback := []byte("synthetic-sleep-mat-fallback-image")
	pin := yowprofile.SleepFirmware{Model: "WSM02", Builds: []yowprofile.SleepBuild{
		{Image: yowprofile.Image{Version: 129, Size: len(data), SHA256: hashOf(data)}, Target: true},
		{Image: yowprofile.Image{Version: 105, Size: len(fallback), SHA256: hashOf(fallback)}},
	}}
	old := yowSleepPins
	yowSleepPins = func() []yowprofile.SleepFirmware { return []yowprofile.SleepFirmware{pin} }
	t.Cleanup(func() { yowSleepPins = old })
	return &otaRig{b: b, c: c, id: id, data: data, fallback: fallback, target: 129}
}

func (r *otaRig) storeFirmwareAt(t *testing.T, data []byte, version int, verified string) {
	t.Helper()
	ctx := t.Context()
	if err := r.b.yow.stores.DeleteFirmware(ctx, hashOf(data)); err != nil && !errors.Is(err, yowstore.ErrNotFound) {
		t.Fatal(err)
	}
	f := yowstore.Firmware{SHA256: hashOf(data), Model: "WSM02", Version: version, Kind: yowstore.FirmwarePatched,
		Origin: yowstore.OriginPatch, Verified: verified, Size: int64(len(data)), StoredAt: time.Now().UTC(), Data: data}
	if err := r.b.yow.stores.PutFirmware(ctx, f); err != nil {
		t.Fatal(err)
	}
}

func (r *otaRig) storeFirmware(t *testing.T, data []byte, verified string) {
	r.storeFirmwareAt(t, data, r.target, verified)
}

func (r *otaRig) settingsMode(t *testing.T, offer bool, origin string, versions []int) {
	t.Helper()
	ctx := t.Context()
	val := valueDisabled
	if offer {
		val = valueEnabled
	}
	for k, v := range map[string]string{
		settingWSM02Offer: val, settingWSM02Origin: origin, settingWSM02Versions: formatWsm02Versions(versions),
	} {
		if v == "" {
			if err := r.b.store.DeleteSetting(ctx, k); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := r.b.store.PutSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
}

// settings turns updates on with the target build selected, or off with no build selected.
func (r *otaRig) settings(t *testing.T, offer bool, origin string) {
	var versions []int
	if offer {
		versions = []int{r.target}
	}
	r.settingsMode(t, offer, origin, versions)
}

func (r *otaRig) call(t *testing.T, in matapi.Request) matapi.Response {
	t.Helper()
	in.ClientAddr = "192.0.2.1"
	in.Host = matsim.DefaultHost
	out, err := r.c.Call(t.Context(), "test", in)
	if err != nil || out.Status != http.StatusOK {
		t.Fatalf("call: %d %v %s", out.Status, err, out.Body)
	}
	return out
}

type loginReply struct {
	account int64 // the one user the reply names, 0 for none
	sid     string
	blc     string
	sha1    string
}

func (r *otaRig) login(t *testing.T, fw int) loginReply {
	t.Helper()
	onceOut := r.call(t, matapi.Request{Route: p.PathOnce, Kind: p.KindOnce})
	var once struct {
		Status int
		Body   struct{ Once string }
	}
	if err := json.Unmarshal(onceOut.Body, &once); err != nil || once.Status != 0 || once.Body.Once == "" {
		t.Fatalf("once reply %s", onceOut.Body)
	}
	fw64 := int64(fw)
	loginOut := r.call(t, matapi.Request{Route: p.PathSession, Kind: p.KindSessionNew, Login: &matapi.Login{
		Auth: matMAC, MAC: matMAC, Hash: p.LoginHash(matMAC, matSecret, once.Body.Once), Firmware: &fw64,
	}})
	var env struct {
		Status int
		Body   struct {
			SessionID string `json:"sessionid"`
			Syp       *struct {
				BLC  string `json:"blc"`
				SHA1 string `json:"sha1"`
			} `json:"syp"`
			SP struct {
				AccountIDs []int64 `json:"accountids"`
				Users      []struct {
					ID int64 `json:"id"`
				} `json:"users"`
			} `json:"sp"`
		}
	}
	if err := json.Unmarshal(loginOut.Body, &env); err != nil || env.Status != 0 || env.Body.SessionID == "" {
		t.Fatalf("login reply %s", loginOut.Body)
	}
	rep := loginReply{sid: env.Body.SessionID}
	if sp := env.Body.SP; len(sp.Users) == 1 && len(sp.AccountIDs) == 1 && sp.AccountIDs[0] == sp.Users[0].ID {
		rep.account = sp.Users[0].ID
	}
	if env.Body.Syp != nil {
		rep.blc, rep.sha1 = env.Body.Syp.BLC, env.Body.Syp.SHA1
	}
	if (rep.blc == "") != (rep.sha1 == "") {
		t.Fatalf("half an offer: %q %q", rep.blc, rep.sha1)
	}
	return rep
}

func offerToken(t *testing.T, blc string) string {
	t.Helper()
	u, err := url.Parse(blc)
	if err != nil || u.Path == "" || !strings.HasPrefix(u.Path, "/fw/") {
		t.Fatalf("offer URL %q", blc)
	}
	return strings.TrimPrefix(u.Path, "/fw/")
}

// A mat that a login reply tells of no user takes itself for not installed and stays away for a day.
func TestAMatWithoutASleeperIsStillToldItsAccount(t *testing.T) {
	r := newOtaRig(t)
	numbers := func() (want int64, open bool) {
		t.Helper()
		rows, err := r.b.yow.mats.Sleepers(t.Context(), r.id)
		if err != nil {
			t.Fatal(err)
		}
		for _, sl := range rows {
			open = open || sl.ValidUntil.IsZero()
		}
		return int64(matbackend.AccountNumber(rows)), open
	}
	if err := r.b.yow.mats.SetSleeper(t.Context(), r.id, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	want, open := numbers()
	if got := r.login(t, 129).account; open || got == 0 || got != want {
		t.Fatalf("without a sleeper (open %v): account %d, want %d", open, got, want)
	}
	// The sleeper who is mapped next gets the number the mat already works for.
	if err := r.b.yow.mats.SetSleeper(t.Context(), r.id, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	if next, open := numbers(); !open || next != want || r.login(t, 129).account != want {
		t.Fatalf("the next sleeper (open %v) has %d, want %d", open, next, want)
	}
}

func TestWSM02UpdateOffersOnlyWhenEnabledStoredPinnedAndBedEmpty(t *testing.T) {
	r := newOtaRig(t)
	r.storeFirmware(t, r.data, yowstore.VerifiedPinned)
	r.b.yow.mats.ObserveBed(r.id, true, time.Now())

	// Default off.
	if rep := r.login(t, 105); rep.blc != "" {
		t.Fatalf("offered with updates off: %+v", rep)
	}
	// Enabled, but the stored image is not verified and pinned.
	other := []byte("unverified-image")
	r.storeFirmware(t, other, yowstore.VerifiedNone)
	r.settings(t, true, "")
	oldPin := yowSleepPins
	yowSleepPins = func() []yowprofile.SleepFirmware {
		return []yowprofile.SleepFirmware{{Model: "WSM02", Builds: []yowprofile.SleepBuild{
			{Image: yowprofile.Image{Version: 129, Size: len(other), SHA256: hashOf(other)}, Target: true},
		}}}
	}
	if rep := r.login(t, 105); rep.blc != "" {
		t.Fatalf("offered an unverified image: %+v", rep)
	}
	yowSleepPins = oldPin
	// The pinned image is stored, but the bed is occupied.
	r.b.yow.mats.ObserveBed(r.id, false, time.Now())
	if rep := r.login(t, 105); rep.blc != "" {
		t.Fatalf("offered with an occupied bed: %+v", rep)
	}
	// Empty bed, but the mat already runs the target or a newer patched build.
	r.b.yow.mats.ObserveBed(r.id, true, time.Now())
	for _, fw := range []int{129, 130} {
		if rep := r.login(t, fw); rep.blc != "" {
			t.Fatalf("offered to build %d: %+v", fw, rep)
		}
	}
	// A stock or older patched build gets the pinned target.
	rep := r.login(t, 105)
	wantPrefix := "https://wsm02.test/fw/"
	if !strings.HasPrefix(rep.blc, wantPrefix) || !strings.HasSuffix(rep.blc, "?v=1") ||
		rep.sha1 != sha1Hex(r.data) || len(offerToken(t, rep.blc)) != matoaTokenSize {
		t.Fatalf("offer %+v, want prefix %q sha1 %s", rep, wantPrefix, sha1Hex(r.data))
	}
	// A configured origin is used, and changing it drops the old stage.
	r.settings(t, true, "https://wsm02.test:8443")
	rep = r.login(t, 105)
	if !strings.HasPrefix(rep.blc, "https://wsm02.test:8443/fw/") {
		t.Fatalf("configured origin not used: %+v", rep)
	}
	// Turning updates off clears the stage and sends no offer.
	r.settings(t, false, "")
	if rep := r.login(t, 105); rep.blc != "" {
		t.Fatalf("offered after turning updates off: %+v", rep)
	}
	if _, ok := r.b.yow.mats.ota.svc.Status(r.id); ok {
		t.Fatal("stage survived turning updates off")
	}
	// A malformed origin stored behind the admin page's back fails closed: no offer.
	if err := r.b.store.PutSetting(t.Context(), settingWSM02Origin, "not a url"); err != nil {
		t.Fatal(err)
	}
	if err := r.b.store.PutSetting(t.Context(), settingWSM02Offer, valueEnabled); err != nil {
		t.Fatal(err)
	}
	if err := r.b.store.PutSetting(t.Context(), settingWSM02Versions, "129"); err != nil {
		t.Fatal(err)
	}
	if err := r.b.ReloadSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rep := r.login(t, 105); rep.blc != "" {
		t.Fatalf("offered with a malformed origin: %+v", rep)
	}
}

const matoaTokenSize = 16

func TestWSM02UpdateKeepsTheOfferLimitAndRetriesPartialAndRollback(t *testing.T) {
	r := newOtaRig(t)
	r.storeFirmware(t, r.data, yowstore.VerifiedPinned)
	r.settings(t, true, "")
	r.b.yow.mats.ObserveBed(r.id, true, time.Now())

	first := r.login(t, 105)
	if first.blc == "" {
		t.Fatal("no first offer")
	}
	token := offerToken(t, first.blc)
	// A partial download does not complete the transfer; the next login offers again.
	part, err := r.c.Firmware(t.Context(), "fw", matapi.FirmwareRequest{Method: "GET", Path: "/fw/" + token, Range: "bytes=0-3", Host: matsim.DefaultHost, ClientAddr: "192.0.2.1"})
	if err != nil || part.Status != 206 || string(part.Body) != string(r.data[:4]) {
		t.Fatalf("partial: %+v %v", part, err)
	}
	second := r.login(t, 105)
	if second.blc == "" || offerToken(t, second.blc) != token {
		t.Fatalf("second offer %+v", second)
	}
	// Complete the transfer; a reported old firmware is a rollback retry while an offer remains.
	full, err := r.c.Firmware(t.Context(), "fw", matapi.FirmwareRequest{Method: "GET", Path: "/fw/" + token, Host: matsim.DefaultHost, ClientAddr: "192.0.2.1"})
	if err != nil || full.Status != 200 || len(full.Body) != len(r.data) {
		t.Fatalf("full: %+v %v", full, err)
	}
	third := r.login(t, 105)
	if third.blc == "" {
		t.Fatal("no rollback retry offer")
	}
	// The third offer was the last. The next login exhausts the stage, and the build is not staged
	// again on the login after it.
	if rep := r.login(t, 105); rep.blc != "" {
		t.Fatalf("offered past the limit: %+v", rep)
	}
	if rep := r.login(t, 105); rep.blc != "" {
		t.Fatalf("restaged after exhaustion: %+v", rep)
	}
	if _, ok := r.b.yow.mats.ota.svc.Status(r.id); ok {
		t.Fatal("stage survived exhaustion")
	}
	// The target reached clears the settled build for a future target.
	if rep := r.login(t, 129); rep.blc != "" {
		t.Fatalf("offered to target: %+v", rep)
	}
}

func TestWSM02FirmwareRouteServesRangesAndFailsClosed(t *testing.T) {
	r := newOtaRig(t)
	r.storeFirmware(t, r.data, yowstore.VerifiedPinned)
	r.settings(t, true, "")
	r.b.yow.mats.ObserveBed(r.id, true, time.Now())
	rep := r.login(t, 105)
	if rep.blc == "" {
		t.Fatal("no offer")
	}
	token := offerToken(t, rep.blc)
	path := "/fw/" + token
	ask := func(method, path, rng, host string) (matapi.FirmwareResponse, error) {
		return r.c.Firmware(t.Context(), "fw", matapi.FirmwareRequest{Method: method, Path: path, Range: rng, Host: host, ClientAddr: "192.0.2.1"})
	}
	head, err := ask("HEAD", path, "", matsim.DefaultHost)
	if err != nil || head.Status != 200 || len(head.Body) != 0 || head.Header["Content-Length"] != itoaTest(len(r.data)) ||
		head.Header["Accept-Ranges"] != "bytes" || head.Header["Connection"] != "keep-alive" {
		t.Fatalf("HEAD: %+v %v", head, err)
	}
	part, err := ask("GET", path, "bytes=1-3", matsim.DefaultHost)
	if err != nil || part.Status != 206 || string(part.Body) != string(r.data[1:4]) ||
		part.Header["Content-Range"] != "bytes 1-3/"+itoaTest(len(r.data)) || part.Header["Content-Length"] != "3" {
		t.Fatalf("range: %+v %v", part, err)
	}
	full, err := ask("GET", path, "", matsim.DefaultHost)
	if err != nil || full.Status != 200 || string(full.Body) != string(r.data) || full.Header["Content-Length"] != itoaTest(len(r.data)) {
		t.Fatalf("full: %+v %v", full, err)
	}
	badRange, err := ask("GET", path, "bytes=-2", matsim.DefaultHost)
	if err != nil || badRange.Status != 416 || badRange.Header["Content-Range"] != "bytes */"+itoaTest(len(r.data)) {
		t.Fatalf("416: %+v %v", badRange, err)
	}
	unknown, err := ask("GET", "/fw/0123456789abcdef", "", matsim.DefaultHost)
	if err != nil || unknown.Status != 404 {
		t.Fatalf("unknown: %+v %v", unknown, err)
	}
	post, err := ask("POST", path, "", matsim.DefaultHost)
	if err != nil || post.Status != 405 {
		t.Fatalf("POST: %+v %v", post, err)
	}
	for _, host := range []string{"scale.test", "other.test", ""} {
		if out, err := ask("HEAD", path, "", host); !errors.Is(err, matapi.ErrUnavailable) || out.Status != 0 {
			t.Fatalf("host %q: %+v %v", host, out, err)
		}
	}
	// The image route takes the yow secret only, like the rest of the gateway door.
	srv := httptest.NewServer(r.b.InternalHandler())
	t.Cleanup(srv.Close)
	for _, wrong := range []string{"", "service-secret-0123456789abcdef", "worker-secret-0123456789abcdef"} {
		req, _ := http.NewRequestWithContext(t.Context(), "POST", srv.URL+matapi.PathFirmware, strings.NewReader(`{}`))
		req.Header.Set(yowapi.HeaderYow, wrong)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("wrong door %q: %d", wrong, resp.StatusCode)
		}
	}
	// A body that does not parse is refused.
	req, _ := http.NewRequestWithContext(t.Context(), "POST", srv.URL+matapi.PathFirmware, strings.NewReader("{"))
	req.Header.Set(yowapi.HeaderYow, matDoor)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad body: %d", resp.StatusCode)
	}
	// With the setting off the route is 404 even for an old token.
	r.settings(t, false, "")
	if out, err := ask("GET", path, "", matsim.DefaultHost); !errors.Is(err, matapi.ErrUnavailable) || out.Status != 0 {
		t.Fatalf("disabled: %+v %v", out, err)
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestWSM02FirmwareRouteRateLimitNoFeatureAndStoreFailure(t *testing.T) {
	t.Run("rate limited", func(t *testing.T) {
		r := newOtaRig(t)
		r.settings(t, true, "")
		r.b.yow.mats.fwRate = &edge.Limiter{Rate: 0.0001, Burst: 1}
		out, err := r.c.Firmware(t.Context(), "fw", matapi.FirmwareRequest{Method: "HEAD", Path: "/fw/0123456789abcdef", Host: matsim.DefaultHost, ClientAddr: "192.0.2.1"})
		if err != nil || out.Status != 404 {
			t.Fatalf("first: %+v %v", out, err)
		}
		out, err = r.c.Firmware(t.Context(), "fw", matapi.FirmwareRequest{Method: "HEAD", Path: "/fw/0123456789abcdef", Host: matsim.DefaultHost, ClientAddr: "192.0.2.1"})
		if err != nil || out.Status != 503 || out.Header["Retry-After"] == "" {
			t.Fatalf("second: %+v %v", out, err)
		}
	})
	t.Run("without mats", func(t *testing.T) {
		for _, b := range []*Backend{{}, {yow: &yowFeature{}}, {yow: &yowFeature{mats: &matFeature{}}}} {
			rec := httptest.NewRecorder()
			b.wsm02Firmware(rec, httptest.NewRequest("POST", matapi.PathFirmware, strings.NewReader(`{}`)))
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status %d", rec.Code)
			}
		}
	})
	t.Run("settings fail", func(t *testing.T) {
		r := newOtaRig(t)
		// A cancelled request context makes the settings read fail after the budget is taken.
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", matapi.PathFirmware, strings.NewReader(`{"method":"HEAD","path":"/fw/0123456789abcdef","host":"`+matsim.DefaultHost+`","client_addr":"192.0.2.1"}`)).WithContext(ctx)
		r.b.wsm02Firmware(rec, req)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status %d", rec.Code)
		}
	})
	t.Run("host clashes with scales", func(t *testing.T) {
		r := newOtaRig(t)
		if err := r.b.store.PutSetting(t.Context(), settingYowHost, matsim.DefaultHost); err != nil {
			t.Fatal(err)
		}
		if err := r.b.ReloadSettings(t.Context()); err != nil {
			t.Fatal(err)
		}
		out, err := r.c.Firmware(t.Context(), "fw", matapi.FirmwareRequest{Method: "HEAD", Path: "/fw/0123456789abcdef", Host: matsim.DefaultHost, ClientAddr: "192.0.2.1"})
		if !errors.Is(err, matapi.ErrUnavailable) || out.Status != 0 {
			t.Fatalf("clash: %+v %v", out, err)
		}
	})
}

func TestWSM02UpdateNudgeAndDeviceCleanup(t *testing.T) {
	r := newOtaRig(t)
	r.storeFirmware(t, r.data, yowstore.VerifiedPinned)
	r.settings(t, true, "")
	r.b.yow.mats.ObserveBed(r.id, true, time.Now())
	rep := r.login(t, 105)
	if rep.blc == "" {
		t.Fatal("no offer")
	}
	// The next authenticated request is answered 2555 once per offer.
	assoc := matapi.Request{Route: p.PathAssociation, Kind: p.KindAssociation, SessionID: rep.sid}
	out := r.call(t, assoc)
	if string(out.Body) != string(p.LoginAgainReply()) {
		t.Fatalf("nudge reply %s", out.Body)
	}
	// A new login gets the next offer; the same session request is nudged again once.
	rep = r.login(t, 105)
	if rep.blc == "" {
		t.Fatal("no second offer after nudge")
	}
	if out := r.call(t, matapi.Request{Route: p.PathAssociation, Kind: p.KindAssociation, SessionID: rep.sid}); string(out.Body) != string(p.LoginAgainReply()) {
		t.Fatalf("second nudge %s", out.Body)
	}
	// The third offer is delivered, and then session delete is nudged too and leaves the session in
	// place.
	rep = r.login(t, 105)
	if rep.blc == "" {
		t.Fatal("no third offer")
	}
	if out := r.call(t, matapi.Request{Route: p.PathSession, Kind: p.KindSessionDelete, SessionID: rep.sid}); string(out.Body) != string(p.LoginAgainReply()) {
		t.Fatalf("delete nudge %s", out.Body)
	}
	// Disabling the mat drops its staged update and the settled build.
	dev, err := r.b.store.GetSharedDevice(t.Context(), r.id)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.b.sleepSaveDevice(t.Context(), dev, apiclient.SleepDeviceForm{Label: "Bed", TimeZone: "UTC", Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.b.yow.mats.ota.svc.Status(r.id); ok {
		t.Fatal("stage was not cleared")
	}
}

func TestWSM02BedObservationFromUploadEventAndLiveFrame(t *testing.T) {
	r := newOtaRig(t)
	r.storeFirmware(t, r.data, yowstore.VerifiedPinned)
	r.settings(t, true, "")
	// An event out of bed marks the bed empty, an event in bed marks it occupied.
	rep := r.login(t, 105)
	if rep.blc != "" {
		t.Fatal("offered before any observation")
	}
	now := time.Now().Unix()
	r.call(t, matapi.Request{Route: p.PathEvent, Kind: p.KindEvent, SessionID: rep.sid,
		Fields: []matapi.Field{{Key: "action", Value: "fire"}, {Key: "type", Value: "74"}, {Key: "epoch", Value: itoaTest(int(now))}}})
	if r.b.yow.mats.BedEmpty(r.id) {
		t.Fatal("in-bed event reported empty")
	}
	// A recent empty minute in the CSV upload marks the bed empty.
	csv := p.CSVHeader + "\n1," + itoaTest(int(now)) + ",15,15,0,60.0,14.0,0,0,100,20.0,0,0,0,0,0,0,0,0\n"
	r.call(t, matapi.Request{Route: p.PathMaint, Kind: p.KindDetail, SessionID: rep.sid, Source: 1, Type: 4, Payload: csv,
		Fields: []matapi.Field{{Key: "action", Value: "store"}}})
	if !r.b.yow.mats.BedEmpty(r.id) {
		t.Fatal("empty minute did not mark the bed empty")
	}
	// A live frame with the mat out of bed marks it empty too; with in bed it marks it occupied.
	f := matapi.LiveFrame{Mat: matMAC, Frame: matlive.Frame{Version: 1, Flags: matlive.FrameFlags{InBed: true, StockInBed: true}}, At: time.Now().UnixMilli()}
	if err := r.c.SendLiveFrame(t.Context(), f); err != nil {
		t.Fatal(err)
	}
	if r.b.yow.mats.BedEmpty(r.id) {
		t.Fatal("in-bed live frame reported empty")
	}
	f.Frame = matlive.Frame{Version: 1}
	if err := r.c.SendLiveFrame(t.Context(), f); err != nil {
		t.Fatal(err)
	}
	if !r.b.yow.mats.BedEmpty(r.id) {
		t.Fatal("empty live frame did not mark the bed empty")
	}
}

func TestWSM02UpdateFlowsThroughTheRealGatewayToThePinnedImage(t *testing.T) {
	r := newOtaRig(t)
	r.storeFirmware(t, r.data, yowstore.VerifiedPinned)
	r.settings(t, true, "")
	r.b.yow.mats.ObserveBed(r.id, true, time.Now())
	ctx := t.Context()
	// The gateway gets its site config from a fake config endpoint and calls the real api door
	// with the yow secret in process.
	cfg := scaleapi.InProcess(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		internalJSON(w, 200, scaleapi.GatewayConfig{Enabled: true, Host: "scale.test", WSM02: matapi.Config{Enabled: true, Host: matsim.DefaultHost}})
	}), matDoor)
	oc := scalegateway.ConfigEvery
	scalegateway.ConfigEvery = 10 * time.Millisecond
	t.Cleanup(func() { scalegateway.ConfigEvery = oc })
	client := matapi.InProcess(r.b.InternalHandler(), matDoor)
	gw, err := scalegateway.Start(ctx, cfg, scalegateway.StartOptions{Listen: "127.0.0.1:0", Version: "test",
		Sites: []scalegateway.Site{matgateway.Mount(client)}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gw.Close)
	deadline := time.Now().Add(5 * time.Second)
	for gw.G.Ready(ctx) != nil {
		if time.Now().After(deadline) {
			t.Fatal("gateway not ready")
		}
		time.Sleep(5 * time.Millisecond)
	}
	mat, err := matsim.New("00:11:22:aa:bb:cc", matSecret)
	if err != nil {
		t.Fatal(err)
	}
	mat.Firmware = 105
	mc, err := mat.NewClient(gw.Addrs()[0].String(), matsim.ClientOptions{Host: matsim.DefaultHost})
	if err != nil {
		t.Fatal(err)
	}
	defer mc.Close()
	run, err := mat.Run(ctx, mc, matsim.Scenario{Steps: []matsim.Step{{Kind: matsim.StepLogin}}})
	if err != nil || run.Err() != nil || run.BLC == "" || run.SHA1 != sha1Hex(r.data) {
		t.Fatalf("login: %v %v %+v", err, run.Err(), run)
	}
	u, err := url.Parse(run.BLC)
	if err != nil || u.Scheme != "https" || u.Host != matsim.DefaultHost || !strings.HasPrefix(u.Path, "/fw/") {
		t.Fatalf("offer %q", run.BLC)
	}
	fetch := func(host, method, path, rng string) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, "http://"+gw.Addrs()[0].String()+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, body
	}
	resp, body := fetch(matsim.DefaultHost, "GET", u.Path, "bytes=0-3")
	if resp.StatusCode != http.StatusPartialContent || string(body) != string(r.data[:4]) ||
		resp.Header.Get("Content-Range") != "bytes 0-3/"+itoaTest(len(r.data)) || resp.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("range through gateway: %d %q %v", resp.StatusCode, body, resp.Header)
	}
	resp, body = fetch(matsim.DefaultHost, "GET", u.Path, "")
	if resp.StatusCode != http.StatusOK || string(body) != string(r.data) {
		t.Fatalf("full through gateway: %d %d", resp.StatusCode, len(body))
	}
	// Another host and the scale host do not reach the image route.
	if resp, _ := fetch("other.test", "GET", u.Path, ""); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("other host: %d", resp.StatusCode)
	}
	if resp, _ := fetch("scale.test", "GET", u.Path, ""); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("scale host: %d", resp.StatusCode)
	}
	// After the mat reboots on the target build, its next login clears the stage and sends no offer.
	mat.Firmware = 129
	run, err = mat.Run(ctx, mc, matsim.Scenario{Steps: []matsim.Step{{Kind: matsim.StepLogin}}})
	if err != nil || run.Err() != nil || run.BLC != "" {
		t.Fatalf("login after update: %v %v %+v", err, run.Err(), run)
	}
	if _, ok := r.b.yow.mats.ota.svc.Status(r.id); ok {
		t.Fatal("stage survived the applied update")
	}
}

func TestWSM02UpdateOffersOnlySelectedPinnedVerifiedBuilds(t *testing.T) {
	r := newOtaRig(t)
	r.storeFirmwareAt(t, r.data, 129, yowstore.VerifiedPinned)
	r.storeFirmwareAt(t, r.fallback, 105, yowstore.VerifiedPinned)
	r.b.yow.mats.ObserveBed(r.id, true, time.Now())
	fw := 103
	tokenOf := func(rep loginReply) string {
		t.Helper()
		if rep.blc == "" {
			t.Fatal("no offer")
		}
		return offerToken(t, rep.blc)
	}
	// Master on but no build selected: nothing is offered.
	r.settingsMode(t, true, "", nil)
	if rep := r.login(t, fw); rep.blc != "" {
		t.Fatalf("offered with no version selected: %+v", rep)
	}
	// Only the fallback build selected: it is offered, with its own SHA-1 and bytes.
	r.settingsMode(t, true, "", []int{105})
	rep := r.login(t, fw)
	if rep.blc == "" || rep.sha1 != sha1Hex(r.fallback) {
		t.Fatalf("fallback offer %+v", rep)
	}
	token105 := tokenOf(rep)
	part, err := r.c.Firmware(t.Context(), "fw", matapi.FirmwareRequest{Method: "GET", Path: "/fw/" + token105, Host: matsim.DefaultHost, ClientAddr: "192.0.2.1"})
	if err != nil || part.Status != 200 || string(part.Body) != string(r.fallback) {
		t.Fatalf("fallback bytes: %+v %v", part, err)
	}
	// Changing the selection drops the old stage and offers only the newly selected build.
	r.settingsMode(t, true, "", []int{129})
	if out, err := r.c.Firmware(t.Context(), "fw", matapi.FirmwareRequest{Method: "HEAD", Path: "/fw/" + token105, Host: matsim.DefaultHost, ClientAddr: "192.0.2.1"}); err != nil || out.Status != 404 {
		t.Fatalf("old token after changing selection: %+v %v", out, err)
	}
	rep = r.login(t, fw)
	if rep.blc == "" || rep.sha1 != sha1Hex(r.data) {
		t.Fatalf("target offer %+v", rep)
	}
	// With both selected the target build is preferred.
	r.settingsMode(t, true, "", []int{129, 105})
	rep = r.login(t, fw)
	if rep.blc == "" || rep.sha1 != sha1Hex(r.data) {
		t.Fatalf("both selected %+v", rep)
	}
	// A selected build whose stored image is not verified and pinned is never offered.
	r.settingsMode(t, true, "", []int{105})
	r.storeFirmwareAt(t, r.fallback, 105, yowstore.VerifiedNone)
	if rep := r.login(t, fw); rep.blc != "" {
		t.Fatalf("offered an unverified selected build: %+v", rep)
	}
	// When the target image is missing, the next selected build that is stored and verified is
	// offered; when the stored row does not match the pinned version, nothing is offered.
	r.storeFirmwareAt(t, r.fallback, 105, yowstore.VerifiedPinned)
	if err := r.b.yow.stores.DeleteFirmware(t.Context(), hashOf(r.data)); err != nil {
		t.Fatal(err)
	}
	r.settingsMode(t, true, "", []int{129, 105})
	if rep := r.login(t, fw); rep.blc == "" || rep.sha1 != sha1Hex(r.fallback) {
		t.Fatalf("fallback when target missing: %+v", rep)
	}
	r.storeFirmwareAt(t, r.data, 130, yowstore.VerifiedPinned)
	r.settingsMode(t, true, "", []int{129})
	if rep := r.login(t, fw); rep.blc != "" {
		t.Fatalf("offered a row with another version: %+v", rep)
	}
	// Only a build on an older firmware is offered: on 105 the fallback is no update.
	r.settingsMode(t, true, "", []int{105})
	if rep := r.login(t, 105); rep.blc != "" {
		t.Fatalf("offered to a mat already on 105: %+v", rep)
	}
	// Reset: turning updates off clears the stage and selected versions; enabling again offers.
	r.storeFirmwareAt(t, r.data, 129, yowstore.VerifiedPinned)
	r.settingsMode(t, true, "", []int{129})
	if rep := r.login(t, 103); rep.blc == "" {
		t.Fatal("no offer before reset")
	}
	r.settingsMode(t, false, "", nil)
	if _, ok := r.b.yow.mats.ota.svc.Status(r.id); ok {
		t.Fatal("reset kept a stage")
	}
	if rep := r.login(t, 103); rep.blc != "" {
		t.Fatalf("offered after reset: %+v", rep)
	}
}

func TestWSM02SelectedBuildsOrderAndMissingPins(t *testing.T) {
	old := yowSleepPins
	t.Cleanup(func() { yowSleepPins = old })
	yowSleepPins = func() []yowprofile.SleepFirmware {
		return []yowprofile.SleepFirmware{{Model: "WSM02", Builds: []yowprofile.SleepBuild{
			{Image: yowprofile.Image{Version: 129}, Target: true},
			{Image: yowprofile.Image{Version: 105}},
			{Image: yowprofile.Image{Version: 119}},
		}}}
	}
	versions := func(cfg wsm02Settings) []int {
		var out []int
		for _, b := range wsm02SelectedBuilds(cfg) {
			out = append(out, b.Version)
		}
		return out
	}
	if got := versions(wsm02Settings{Versions: []int{105, 119}}); len(got) != 2 || got[0] != 119 || got[1] != 105 {
		t.Fatalf("fallback order %v", got)
	}
	if got := versions(wsm02Settings{Versions: []int{105, 129, 119}}); len(got) != 3 || got[0] != 129 || got[1] != 119 || got[2] != 105 {
		t.Fatalf("target and fallbacks %v", got)
	}
	if got := versions(wsm02Settings{Versions: []int{999}}); len(got) != 0 {
		t.Fatalf("unknown version selected %v", got)
	}
	yowSleepPins = func() []yowprofile.SleepFirmware { return nil }
	if wsm02PinnedBuilds() != nil {
		t.Fatal("pins without WSM02 returned builds")
	}
	o := &sleepOTA{settled: map[int64]map[int]bool{}}
	o.settle(1, 0)
	if o.isSettled(1, 0) {
		t.Fatal("zero build was settled")
	}
}

func TestWSM02FirmwareRouteFailsWhenThePublicBudgetIsFull(t *testing.T) {
	r := newOtaRig(t)
	r.b.publicOnce.Do(func() {
		r.b.publicLimiter = &edge.Limiter{MaxInFlight: 1, MaxQueue: 0}
	})
	release, ok := r.b.publicGate().Acquire(t.Context())
	if !ok {
		t.Fatal("no public slot")
	}
	defer release()
	body := `{"method":"HEAD","path":"/fw/0123456789abcdef","host":"` + matsim.DefaultHost + `","client_addr":"192.0.2.1"}`
	rec := httptest.NewRecorder()
	r.b.wsm02Firmware(rec, httptest.NewRequest("POST", matapi.PathFirmware, strings.NewReader(body)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d", rec.Code)
	}
}
