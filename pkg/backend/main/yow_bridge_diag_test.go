package mainbackend

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	sharedbridge "github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

func diagCredential(t *testing.T, r *sleepEnrolRig, userID, householdID int64) string {
	t.Helper()
	inv, err := r.b.yow.bridge.Invite(t.Context(), userID, householdID, "https://dexafix.example")
	if err != nil {
		t.Fatal(err)
	}
	cred, err := r.b.yow.bridge.Exchange(t.Context(), bridgeproto.ExchangeRequest{Token: inv.Token, AttemptID: bridgeproto.NewToken()[:32]})
	if err != nil || cred.Credential == "" {
		t.Fatalf("bridge exchange: %+v %v", cred, err)
	}
	return cred.Credential
}

func diagCall(t *testing.T, address, auth, mac string) (int, map[string]string) {
	t.Helper()
	endpoint := address + sharedbridge.PathSleepAccountKey
	if mac != "" {
		endpoint += "?mac=" + url.QueryEscape(mac)
	}
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := noRedirectClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]string
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

// The diagnostic route reads the stored key of a registered mat of the pairing's household only.
func TestTheBridgeDiagnosticGivesTheStoredKeyOfARegisteredMat(t *testing.T) {
	r := newSleepEnrolRig(t)
	ctx := t.Context()
	const mac = "24E42F5A0040"
	got, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), sleepEnrolRecord(mac, "0123456789abcdef"), "Bedroom", "")
	if err != nil {
		t.Fatal(err)
	}
	// A pending mat still holds its enrolled key for the diagnostic.
	owner := diagCredential(t, r, r.owner.ID, r.home.ID)
	pub := httptest.NewServer(r.b.PublicHandler())
	t.Cleanup(pub.Close)
	if code, out := diagCall(t, pub.URL, "Bearer "+owner, mac); code != 200 || out["mac"] != mac || out["secret"] != got.Account.Secret {
		t.Fatalf("pending mat: %d %v", code, out)
	}
	if err := r.m.UpdateAfterLogin(ctx, got.DeviceID, 129, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	code, out := diagCall(t, pub.URL, "Bearer "+owner, "24:e4:2f:5a:00:40")
	if code != 200 || out["mac"] != mac || out["secret"] != got.Account.Secret {
		t.Fatalf("registered mat: %d %v", code, out)
	}
	// The same read through the combined handler (in-process API) works and changes nothing.
	api := httptest.NewServer(r.b.APIHandler())
	t.Cleanup(api.Close)
	if code, out = diagCall(t, api.URL, "Bearer "+owner, mac); code != 200 || out["secret"] != got.Account.Secret {
		t.Fatalf("combined api: %d %v", code, out)
	}
	if code, _ = diagCall(t, pub.URL, "Bearer "+owner, "24E42F5A0099"); code != 404 {
		t.Fatalf("unknown mat: %d", code)
	}
	if code, _ = diagCall(t, pub.URL, "Bearer "+owner, "bad"); code != 400 {
		t.Fatalf("invalid mac: %d", code)
	}
	if code, _ = diagCall(t, pub.URL, "", mac); code != 401 {
		t.Fatalf("missing credential: %d", code)
	}
	if code, _ = diagCall(t, pub.URL, "Bearer "+strings.Repeat("0", 64), mac); code != 401 {
		t.Fatalf("unknown credential: %d", code)
	}
	// Only an owner or an administrator acts for the household.
	member := diagCredential(t, r, r.mem.ID, r.home.ID)
	if code, out = diagCall(t, pub.URL, "Bearer "+member, mac); code != 403 || out["error"] != "forbidden" {
		t.Fatalf("member: %d %v", code, out)
	}
	// Another household of the same owner does not reach this mat.
	other, err := r.st.CreateHousehold(ctx, models.Household{Name: "Other", CreatedBy: r.owner.ID}, r.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := diagCredential(t, r, r.owner.ID, other.ID)
	if code, _ = diagCall(t, pub.URL, "Bearer "+elsewhere, mac); code != 404 {
		t.Fatalf("other household: %d", code)
	}
	// A malformed stored key is not handed out.
	if err := r.m.SetAccountSecret(ctx, got.DeviceID, "short", time.Now()); err != nil {
		t.Fatal(err)
	}
	if code, _ = diagCall(t, pub.URL, "Bearer "+owner, mac); code != 404 {
		t.Fatalf("invalid stored key: %d", code)
	}
}

// TestTheBridgeDiagnosticGivesTheStoredKeyOfAPendingMat covers a mat whose first verified login
// has not activated it yet: the pairing's owner can still read the stored account key, and the
// read does not activate or mutate the mat.
func TestTheBridgeDiagnosticGivesTheStoredKeyOfAPendingMat(t *testing.T) {
	r := newSleepEnrolRig(t)
	ctx := t.Context()
	const mac = "24E42F5A0040"
	got, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), sleepEnrolRecord(mac, "0123456789abcdef"), "Bedroom", "")
	if err != nil {
		t.Fatal(err)
	}
	owner := diagCredential(t, r, r.owner.ID, r.home.ID)
	pub := httptest.NewServer(r.b.PublicHandler())
	t.Cleanup(pub.Close)
	if code, out := diagCall(t, pub.URL, "Bearer "+owner, mac); code != 200 || out["mac"] != mac || out["secret"] != got.Account.Secret {
		t.Fatalf("pending mat gives its stored key: %d %v", code, out)
	}
	if d, err := r.m.DeviceByID(ctx, got.DeviceID); err != nil || d.State != matstore.StatePending {
		t.Fatalf("diagnostic read activated or touched the mat: %+v %v", d, err)
	}
}

func TestTheBridgeDiagnosticRefusesWhenTheFeatureOrStorageIsUnavailable(t *testing.T) {
	t.Run("yow is off", func(t *testing.T) {
		r := newSleepEnrolRig(t)
		ctx := t.Context()
		got, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), sleepEnrolRecord("24E42F5A0041", "0123456789abcdef"), "", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := r.m.UpdateAfterLogin(ctx, got.DeviceID, 129, true, time.Now()); err != nil {
			t.Fatal(err)
		}
		owner := diagCredential(t, r, r.owner.ID, r.home.ID)
		if err := r.st.PutSetting(ctx, "yow_enabled", "0"); err != nil {
			t.Fatal(err)
		}
		if err := r.b.ReloadSettings(ctx); err != nil {
			t.Fatal(err)
		}
		pub := httptest.NewServer(r.b.PublicHandler())
		t.Cleanup(pub.Close)
		if code, _ := diagCall(t, pub.URL, "Bearer "+owner, "24E42F5A0041"); code != 404 {
			t.Fatalf("yow off: %d", code)
		}
	})
	for name, broken := range map[string]struct {
		table string
		mats  bool
	}{
		"bridge table":     {table: "yow_bridges"},
		"users table":      {table: "users"},
		"mat table":        {table: "wsm02_devices"},
		"settings missing": {mats: true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSleepEnrolRig(t)
			ctx := t.Context()
			got, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), sleepEnrolRecord("24E42F5A0042", "0123456789abcdef"), "", "")
			if err != nil {
				t.Fatal(err)
			}
			if err := r.m.UpdateAfterLogin(ctx, got.DeviceID, 129, true, time.Now()); err != nil {
				t.Fatal(err)
			}
			owner := diagCredential(t, r, r.owner.ID, r.home.ID)
			pub := httptest.NewServer(r.b.PublicHandler())
			t.Cleanup(pub.Close)
			want := 503
			if broken.mats {
				r.b.yow.mats = nil
				want = 404
			}
			if broken.table != "" {
				breakTable(t, r.st, broken.table)
			}
			if code, _ := diagCall(t, pub.URL, "Bearer "+owner, "24E42F5A0042"); code != want {
				t.Fatalf("want %d, got %d", want, code)
			}
		})
	}
}

func TestTheBridgeDiagnosticPassesOtherRequestsAndChecksKeys(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	for name, b := range map[string]*Backend{
		"without yow": {},
		"other path":  {yow: &yowFeature{}},
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/other", nil)
			if name == "without yow" {
				req = httptest.NewRequest(http.MethodGet, sharedbridge.PathSleepAccountKey, nil)
			}
			b.dexafixBridgeDiagnostic(next).ServeHTTP(rec, req)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("next was not called: %d", rec.Code)
			}
		})
	}
	for mac, ok := range map[string]bool{
		"24E42F5A0040": true, "24:e4:2f:5a:00:40": true, "24-E4-2F-5A-00-40": true,
		"": false, "24E42F5A004": false, "24E42F5A004G": false,
	} {
		if got, valid := normalizeBridgeMAC(mac); valid != ok || (ok && got != "24E42F5A0040") {
			t.Errorf("mac %q: %q %t", mac, got, valid)
		}
	}
	for key, ok := range map[string]bool{
		strings.Repeat("a", 32): true, strings.Repeat("!", 32): true,
		"": false, strings.Repeat("a", 31): false, strings.Repeat("a", 33): false,
		strings.Repeat("a", 31) + " ": false, strings.Repeat("a", 31) + "\x7f": false,
	} {
		if validBridgeAccountKey(key) != ok {
			t.Errorf("key of length %d: %t", len(key), ok)
		}
	}
}
