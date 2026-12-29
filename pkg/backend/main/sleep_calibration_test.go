package mainbackend

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

func calibrationFrames(b *Backend, mac string, weight int32, score int16, start int64) {
	for i := range 50 {
		b.recordCalibrationFrame(context.Background(), matapi.LiveFrame{Mat: mac, At: start + int64(i)*250,
			Frame: matlive.Frame{Version: matlive.Version1, WeightDelta: weight, PForest: score}})
	}
}

func TestSleepCalibrationRunsForAnOwnerAndStoresOnlyEchoedLimits(t *testing.T) {
	s := newLiveSite(t, false)
	ctx := context.Background()
	aliceID, alice := s.g.signUp("alice")
	bobID, bob := s.g.signUp("bob")
	const mac = "001122AABBCC"
	dev := s.addMat(aliceID, mac, "Bed", bobID)
	got, err := s.g.st.GetSharedDevice(ctx, dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/users/%d/households/%d/sleep/%d/calibration", aliceID, got.HouseholdID, dev.ID)
	act := func(action, want string) {
		t.Helper()
		rep := s.g.do("POST", path, apiclient.SleepCalibrationAction{Action: action}, alice)
		if rep.Code != http.StatusOK || !strings.Contains(rep.body(), want) {
			t.Fatalf("%s: %d %s", action, rep.Code, rep.body())
		}
	}
	state := func() (out apiclient.SleepCalibrationState) {
		t.Helper()
		rep := s.g.do("GET", path, nil, alice)
		if rep.Code != http.StatusOK {
			t.Fatalf("state: %d %s", rep.Code, rep.body())
		}
		rep.decode(t, &out)
		return out
	}

	// Another member of the household is not an owner, and a stranger's household is not there.
	bobPath := strings.Replace(path, fmt.Sprintf("/users/%d/", aliceID), fmt.Sprintf("/users/%d/", bobID), 1)
	if rep := s.g.do("POST", bobPath, apiclient.SleepCalibrationAction{Action: "start"}, bob); rep.Code != http.StatusForbidden {
		t.Fatalf("member: %d %s", rep.Code, rep.body())
	}
	if rep := s.g.do("POST", path, apiclient.SleepCalibrationAction{Action: "start"}); rep.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rep.Code)
	}
	carolID, carol := s.g.signUp("carol")
	other := s.addMat(carolID, "001122AABBCD", "Other")
	crossed := strings.Replace(path, fmt.Sprintf("/sleep/%d/", dev.ID), fmt.Sprintf("/sleep/%d/", other.ID), 1)
	if rep := s.g.do("GET", crossed, nil, alice); rep.Code != http.StatusNotFound {
		t.Fatalf("another household's mat: %d", rep.Code)
	}
	if rep := s.g.do("GET", fmt.Sprintf("/admin/sleep/%d/calibration", dev.ID), nil, carol); rep.Code != http.StatusForbidden {
		t.Fatalf("admin route: %d", rep.Code)
	}

	act("start", "not finished setup")
	if err := s.mats.UpdateAfterLogin(ctx, dev.ID, 129, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	act("start", "session started")
	act("start", "already running")
	act("apply", "no calibration session waiting")
	act("next", "Keep the bed empty")
	if controls, hold := s.g.b.sleepCalibrationReply(ctx, dev.ID, 129); controls != nil || hold != sleepCalibrationLiveSeconds {
		t.Fatalf("collecting reply: %+v %d", controls, hold)
	}
	calibrationFrames(s.g.b, mac, 20, 200, 1000)
	act("next", "Occupied-bed measurement started")
	calibrationFrames(s.g.b, mac, 600, 700, 100000)
	act("apply", "queued")
	controls, _ := s.g.b.sleepCalibrationReply(ctx, dev.ID, 129)
	if len(controls) != 1 || controls[0].Entry != 310 || controls[0].Score != 450 || controls[0].ExitTicks != 15 || !controls[0].Enabled {
		t.Fatalf("controls: %+v", controls)
	}
	if st := state(); st.Stored != nil || st.Session == nil || st.Session.State != apiclient.SleepCalibrationApplying {
		t.Fatalf("stored before the echo: %+v", st)
	}
	s.g.b.recordCalibrationFrame(ctx, matapi.LiveFrame{Mat: mac, At: 200000, Frame: matlive.Frame{
		Version: matlive.Version1, DPEnterMin: 310, PForestEnter: 450, ExitEmptyTicks: 15, Flags: matlive.FrameFlags{CalEnabled: true}}})
	if st := state(); st.Stored == nil || st.Stored.Entry != 310 || st.Session.State != apiclient.SleepCalibrationApplied {
		t.Fatalf("after the echo: %+v", st)
	}

	// Measurements that do not separate fail the session and keep the stored limits.
	act("start", "session started")
	calibrationFrames(s.g.b, mac, 20, 200, 1000)
	act("next", "Occupied")
	calibrationFrames(s.g.b, mac, 20, 200, 100000)
	act("apply", "did not separate")
	if st := state(); st.Session.State != apiclient.SleepCalibrationFailed || st.Stored == nil || st.Stored.Entry != 310 {
		t.Fatalf("failed session: %+v", st)
	}

	// A session without progress times out; a stopped one can be started again.
	act("start", "session started")
	s.g.b.sleepCalib.now = func() time.Time { return time.Now().Add(sleepCalibrationTTL + time.Minute) }
	if st := state(); st.Session.State != apiclient.SleepCalibrationFailed {
		t.Fatalf("timeout: %+v", st.Session)
	}
	s.g.b.sleepCalib.now = time.Now
	act("stop", "No calibration session is running")
	act("start", "session started")
	act("stop", "stored limits were not changed")
	act("bogus", "Unknown calibration action")

	// The owner's page through the web process.
	webURL := s.web.URL + fmt.Sprintf("/u/%d/households/%d/sleep/%d/calibration", aliceID, got.HouseholdID, dev.ID)
	req, err := http.NewRequestWithContext(ctx, "GET", webURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: alice.Value})
	res, err := noRedirectClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	for _, want := range []string{"Sleep mat calibration", "Stored limits", "310 (0.01 mmHg)", "not a medical diagnosis", "Start calibration session"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("page misses %q: %d", want, res.StatusCode)
		}
	}
	req, err = http.NewRequestWithContext(ctx, "POST", webURL, strings.NewReader(url.Values{"action": {"start"}}.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", s.web.URL)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: alice.Value})
	res, err = noRedirectClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || !strings.Contains(res.Header.Get("Location"), "session+started") {
		t.Errorf("form: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
}
