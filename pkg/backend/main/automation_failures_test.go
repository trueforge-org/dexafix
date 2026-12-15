package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func (f *flakyStore) SetUserWithingsAutoAllowed(ctx context.Context, userID int64, allowed bool) error {
	if f.fails("SetUserWithingsAutoAllowed") {
		return errFlaky
	}
	return f.Store.SetUserWithingsAutoAllowed(ctx, userID, allowed)
}

func (f *flakyStore) SetUserWithingsAuto(ctx context.Context, userID int64, on bool) error {
	if f.fails("SetUserWithingsAuto") {
		return errFlaky
	}
	return f.Store.SetUserWithingsAuto(ctx, userID, on)
}

func (f *flakyStore) SetUserStrengthLevelPushAllowed(ctx context.Context, userID int64, allowed bool) error {
	if f.fails("SetUserStrengthLevelPushAllowed") {
		return errFlaky
	}
	return f.Store.SetUserStrengthLevelPushAllowed(ctx, userID, allowed)
}

func (f *flakyStore) SetUserStrengthLevelPush(ctx context.Context, userID int64, on bool) error {
	if f.fails("SetUserStrengthLevelPush") {
		return errFlaky
	}
	return f.Store.SetUserStrengthLevelPush(ctx, userID, on)
}

func (f *flakyStore) GetIntegration(ctx context.Context, userID int64, provider string) ([]byte, error) {
	if f.fails("GetIntegration") {
		return nil, errFlaky
	}
	return f.Store.GetIntegration(ctx, userID, provider)
}

// The switches and permissions of the automatic syncs fail cleanly when the store lets them down:
// the person sees that the page is unavailable and nothing changed.
func TestTheAutomaticSyncSwitchesFailCleanlyWhenTheStoreLetsThemDown(t *testing.T) {
	e := newAdminEnv(t)
	ctx := context.Background()
	if _, err := e.st.GetUser(ctx, 2); err != nil {
		t.Fatal(err)
	}
	for _, f := range []func() error{
		func() error { return e.st.SetUserStrengthLevelAuto(ctx, 2, true) },
		func() error { return e.st.SetUserWithingsAutoAllowed(ctx, 2, true) },
		func() error { return e.st.SetUserStrengthLevelPushAllowed(ctx, 2, true) },
	} {
		if err := f(); err != nil {
			t.Fatal(err)
		}
	}
	on := url.Values{"enabled": {"1"}}
	for _, tc := range []struct {
		name, call, path string
		admin            bool
	}{
		{"allowing the daily sync", "SetUserWithingsAutoAllowed", "/admin/users/2/withings-auto", true},
		{"allowing the Withings details", "SetUserWithingsVerboseAllowed", "/admin/users/2/withings-verbose", true},
		{"allowing the automatic send", "SetUserStrengthLevelPushAllowed", "/admin/users/2/strengthlevel-push", true},
		{"switching the daily sync on", "SetUserWithingsAuto", "/u/2/withings/auto", false},
		{"switching the Withings details on", "SetUserWithingsVerbose", "/u/2/withings/verbose", false},
		{"switching the automatic send on", "SetUserStrengthLevelPush", "/u/2/strengthlevel/push", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := e.st.SetUserWithingsVerboseAllowed(ctx, 2, true); err != nil {
				t.Fatal(err)
			}
			e.flaky.failOn(tc.call)
			defer e.flaky.heal()
			c := e.bob
			if tc.admin {
				c = e.root
			}
			req, _ := http.NewRequest("POST", e.ts.URL+tc.path, strings.NewReader(on.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			resp, err := c.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusServiceUnavailable {
				t.Fatalf("status %d, want 503", resp.StatusCode)
			}
		})
	}
}

// A request body that is not JSON never reaches the store.
func TestTheAutomaticSyncEndpointsRefuseABodyThatIsNotJSON(t *testing.T) {
	bs, _, root := newInternalServer(t)
	for _, route := range []string{
		"POST /admin/users/1/withings-auto", "POST /admin/users/1/withings-verbose", "POST /admin/users/1/strengthlevel-push",
	} {
		method, path, _ := strings.Cut(route, " ")
		t.Run(route, func(t *testing.T) {
			if got := internalRaw(t, bs.URL, root.Value, method, path, "{not json"); got != http.StatusBadRequest {
				t.Fatalf("status %d, want 400", got)
			}
		})
	}
}

func TestTheSwitchesOfAUserRefuseABodyThatIsNotJSON(t *testing.T) {
	r := newJobRig(t)
	r.allowStrengthLevel(false)
	for _, path := range []string{"/users/2/withings/auto", "/users/2/withings/verbose", "/users/2/strengthlevel/push"} {
		t.Run("a user's "+path, func(t *testing.T) {
			if got := r.raw("POST", path, "{nope"); got != http.StatusBadRequest {
				t.Fatalf("status %d, want 400", got)
			}
		})
	}
}

// The details page continues from a cursor and says so when what it shows beside the measurements
// cannot be read.
func TestTheWithingsDetailsPageContinuesFromACursorAndFailsCleanlyBesideTheMeasurements(t *testing.T) {
	ctx := context.Background()
	r := newJobRig(t)
	if err := r.st.SetUserWithingsVerboseAllowed(ctx, 2, true); err != nil {
		t.Fatal(err)
	}
	if err := r.st.SetUserWithingsVerbose(ctx, 2, true); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)
	seedMeasurements(t, r.st, 2, mAt("g1", at, models.KindScale, map[string]float64{"weight_kg": 80}), mAt("g2", at.Add(-24*time.Hour), models.KindScale, map[string]float64{"weight_kg": 81}))

	cursor := store.Cursor{MeasuredAt: at, ID: 1 << 40}.String()
	page, err := r.api.WithingsDetails(r.alice, 2, cursor)
	if err != nil || len(page.Measurements) != 2 || len(page.Devices) != 0 || len(page.Versions) != 0 {
		t.Fatalf("a page after the cursor: %+v %v", page, err)
	}
	if page, err = r.api.WithingsDetails(r.alice, 2, store.Cursor{MeasuredAt: at, ID: 0}.String()); err != nil || len(page.Measurements) != 1 || page.Measurements[0].ExternalID != "g2" {
		t.Fatalf("the cursor of the newest one: %+v %v", page, err)
	}

	failing := map[string]bool{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		for _, p := range []string{"/measurements", "/devices", "/device-versions"} {
			if strings.HasSuffix(req.URL.Path, p) {
				if failing[p] {
					http.Error(w, "boom", http.StatusInternalServerError)
					return
				}
				w.Write([]byte(`{"items":[]}`))
				return
			}
		}
		http.NotFound(w, req)
	}))
	t.Cleanup(ts.Close)
	_, _, priv := bodyapi.GenerateKey()
	c, err := bodyapi.New(ts.URL, ts.Client(), "a-body-secret-of-this-test-0123456789", bodyapi.NewSigner(priv))
	if err != nil {
		t.Fatal(err)
	}
	r.b.body = bodyService{c: c}
	if page, err := r.api.WithingsDetails(r.alice, 2, ""); err != nil || len(page.Measurements) != 0 {
		t.Fatalf("an empty body service: %+v %v", page, err)
	}
	for _, p := range []string{"/devices", "/device-versions"} {
		t.Run("the body service fails "+p, func(t *testing.T) {
			failing[p] = true
			defer delete(failing, p)
			if _, err := r.api.WithingsDetails(r.alice, 2, ""); err == nil || apiclient.IsCode(err, apiclient.CodeForbidden) {
				t.Fatalf("details with failing %s: %v", p, err)
			}
		})
	}
}

// The automatic send to Strength Level gives up quietly when it cannot read the login or queue the job.
func TestTheAutomaticSendToStrengthLevelGivesUpWhenTheStoreLetsItDown(t *testing.T) {
	ctx := context.Background()
	ready := func(t *testing.T) (*jobRig, models.User) {
		r := newJobRig(t)
		r.allowStrengthLevel(false)
		r.saveStrengthLevelLogin()
		if err := r.st.SetUserStrengthLevelPushAllowed(ctx, 2, true); err != nil {
			t.Fatal(err)
		}
		if err := r.st.SetUserStrengthLevelPush(ctx, 2, true); err != nil {
			t.Fatal(err)
		}
		u, err := r.st.GetUser(ctx, 2)
		if err != nil {
			t.Fatal(err)
		}
		return r, u
	}
	queued := func(r *jobRig) int {
		jobs, err := r.st.ListJobs(ctx, models.JobFilter{UserID: 2, Kinds: []string{kindStrengthLevelSync}})
		if err != nil {
			t.Fatal(err)
		}
		return len(jobs)
	}
	t.Run("a login that cannot be read", func(t *testing.T) {
		r, u := ready(t)
		r.flaky.failOn("GetIntegration")
		r.b.pushStrengthLevelAfterScale(ctx, u)
		r.flaky.heal()
		if n := queued(r); n != 0 {
			t.Fatalf("%d jobs queued", n)
		}
	})
	t.Run("a job that cannot be queued", func(t *testing.T) {
		r, u := ready(t)
		breakTable(t, r.st, "worker_jobs")
		r.b.pushStrengthLevelAfterScale(ctx, u) // logs the failure and returns
	})
}

// A device in an import result is the user's own, whatever the worker says, and is kept.
func TestAWithingsImportKeepsItsDevicesForTheUserOfTheJobOnly(t *testing.T) {
	ctx := context.Background()
	apply := func(f *scriptedFixture, result string) error {
		_, err := f.b.kinds[kindWithingsImport].Apply(ctx, f.b, models.Job{UserID: f.user.ID}, json.RawMessage(result))
		return err
	}
	t.Run("a device of another source", func(t *testing.T) {
		f := newScriptedFixture(t)
		if err := apply(f, `{"devices":[{"source":"csv","external_id":"d1"}]}`); !errors.Is(err, errBadResult) {
			t.Fatalf("%v", err)
		}
	})
	t.Run("a device without an id", func(t *testing.T) {
		f := newScriptedFixture(t)
		if err := apply(f, `{"devices":[{"source":"withings"}]}`); !errors.Is(err, errBadResult) {
			t.Fatalf("%v", err)
		}
	})
	t.Run("a device that is the user's", func(t *testing.T) {
		f := newScriptedFixture(t)
		if err := apply(f, `{"devices":[{"user_id":999,"source":"withings","external_id":"d1","model":"Body Scan"}]}`); err != nil {
			t.Fatalf("%v", err)
		}
		ds, err := f.st.ListDevices(ctx, f.user.ID)
		if err != nil || len(ds) != 1 || ds[0].Model != "Body Scan" || ds[0].UserID != f.user.ID {
			t.Fatalf("the user's devices: %+v %v", ds, err)
		}
		if other, _ := f.st.ListDevices(ctx, 999); len(other) != 0 {
			t.Fatalf("a worker stored a device for another user: %+v", other)
		}
	})
}
