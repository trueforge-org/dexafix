package mainbackend

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

// seedWithingsScale gives a user n Withings weigh-ins spread over six months, each with the water
// values and the values Withings calculates from them (a made-up formula).
func seedWithingsScale(t *testing.T, r *jobRig, user int64, n int, weight float64) {
	t.Helper()
	var ms []models.Measurement
	for i := 0; i < n; i++ {
		w := weight + float64(i%7)*0.4
		tbw := 0.6*w + float64(i%5)*0.3
		ffm := 2 + 1.2*tbw + 0.1*w
		at := time.Date(2026, time.Month(1+i%6), 1+i%27, 7, 0, 0, 0, time.UTC)
		ms = append(ms, mAt(fmt.Sprintf("u%d-g%d", user, i), at, models.KindScale, map[string]float64{
			"weight_kg": w, "hydration_kg": tbw, "extracellular_water_kg": 0.38 * tbw, "fat_free_mass_kg": ffm,
			"fat_mass_kg": w - ffm, "bone_mass_kg": 0.05 * ffm, "muscle_mass_kg": 0.95 * ffm,
		}))
	}
	seedMeasurements(t, r.st, user, ms...)
}

func TestTheWithingsModelPageShowsEachUserOnTheirOwnAndOnlyWhileTheirDetailsAreOn(t *testing.T) {
	ctx := context.Background()
	r := newJobRig(t)

	if _, err := r.api.AdminWithingsModel(r.alice); !apiclient.IsCode(err, apiclient.CodeForbidden) {
		t.Fatalf("a user read the page: %v", err)
	}
	if _, err := r.api.AdminRefitWithingsModel(r.alice); !apiclient.IsCode(err, apiclient.CodeForbidden) {
		t.Fatalf("a user fitted the model: %v", err)
	}
	empty, err := r.api.AdminWithingsModel(r.root)
	if err != nil || empty.Fitted || len(empty.Users) != 0 {
		t.Fatalf("before the first fit: %+v %v", empty, err)
	}

	seedWithingsScale(t, r, 1, 60, 80)
	seedWithingsScale(t, r, 2, 40, 62)
	// Nobody has switched the details on: the fit has nobody in it.
	if res, err := r.api.AdminRefitWithingsModel(r.root); err != nil || res.Message != "The Withings model was fitted again." {
		t.Fatalf("refit: %+v %v", res, err)
	}
	page, err := r.api.AdminWithingsModel(r.root)
	if err != nil || !page.Fitted || page.ComputedAt == "" || len(page.Users) != 0 {
		t.Fatalf("nobody opted in: %+v %v", page, err)
	}

	for _, id := range []int64{1, 2} {
		if err := r.st.SetUserWithingsVerboseAllowed(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	// Allowed is not enough: the user has to switch it on. Only alice does.
	if err := r.st.SetUserWithingsVerbose(ctx, 2, true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.api.AdminRefitWithingsModel(r.root); err != nil {
		t.Fatal(err)
	}
	page, _ = r.api.AdminWithingsModel(r.root)
	if len(page.Users) != 1 || page.Users[0].Username != "alice" {
		t.Fatalf("only alice switched it on: %+v", page.Users)
	}
	// Each user's model holds that user's readings only: no pooling.
	if m := page.Users[0].Model; m.Readings != 40 || m.Overall == nil || len(m.Months) != 6 {
		t.Fatalf("alice's model: %+v", m)
	}

	// Two users come in the order of their names, each fitted on their own readings.
	if err := r.st.SetUserWithingsVerbose(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.api.AdminRefitWithingsModel(r.root); err != nil {
		t.Fatal(err)
	}
	page, _ = r.api.AdminWithingsModel(r.root)
	if len(page.Users) != 2 || page.Users[0].Username != "alice" || page.Users[1].Username != "root" || page.Users[0].Model.Readings != 40 || page.Users[1].Model.Readings != 60 {
		t.Fatalf("two users: %+v", page.Users)
	}

	// Taking the permission away hides the user at once, with no new fit.
	if err := r.st.SetUserWithingsVerboseAllowed(ctx, 2, false); err != nil {
		t.Fatal(err)
	}
	if page, _ = r.api.AdminWithingsModel(r.root); len(page.Users) != 1 || page.Users[0].Username != "root" || !page.Fitted {
		t.Fatalf("a forbidden user is still shown: %+v", page.Users)
	}
}

func TestTheMaintenanceLoopFitsTheWithingsModelWhenItIsMissingOrOld(t *testing.T) {
	ctx := context.Background()
	r := newJobRig(t)
	seedWithingsScale(t, r, 1, 30, 80)
	if err := r.st.SetUserWithingsVerboseAllowed(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	if err := r.st.SetUserWithingsVerbose(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	stored := func() storedWithingsModel {
		t.Helper()
		m, err := r.b.loadWithingsModel(ctx)
		if err != nil || m == nil {
			t.Fatalf("stored model: %v %v", m, err)
		}
		return *m
	}

	r.b.refitWithingsModelIfStale(ctx)
	first := stored()
	if len(first.Result.Users) != 1 || first.Result.Users[0].Model.Readings != 30 {
		t.Fatalf("the first fit: %+v", first.Result)
	}
	r.b.refitWithingsModelIfStale(ctx)
	if again := stored(); !again.ComputedAt.Equal(first.ComputedAt) {
		t.Fatal("a fit of today was made again")
	}

	first.ComputedAt = first.ComputedAt.Add(-2 * withingsModelEvery)
	raw, _ := json.Marshal(first)
	if err := r.st.PutSetting(ctx, settingWithingsModel, string(raw)); err != nil {
		t.Fatal(err)
	}
	r.b.refitWithingsModelIfStale(ctx)
	if renewed := stored(); !renewed.ComputedAt.After(first.ComputedAt.Add(withingsModelEvery)) {
		t.Fatalf("an old fit was kept: %v", renewed.ComputedAt)
	}

	// A stored value that cannot be read is replaced.
	if err := r.st.PutSetting(ctx, settingWithingsModel, "not json"); err != nil {
		t.Fatal(err)
	}
	r.b.refitWithingsModelIfStale(ctx)
	stored()

	// A body service that is down leaves the old fit alone and does not stop the loop.
	old := stored()
	old.ComputedAt = old.ComputedAt.Add(-2 * withingsModelEvery)
	raw, _ = json.Marshal(old)
	if err := r.st.PutSetting(ctx, settingWithingsModel, string(raw)); err != nil {
		t.Fatal(err)
	}
	r.b.body = bodyService{c: bodyDown(t)}
	r.b.refitWithingsModelIfStale(ctx)
	if kept := stored(); !kept.ComputedAt.Equal(old.ComputedAt) {
		t.Fatal("a failed fit replaced the old one")
	}
	// ... and a loop that is being stopped says nothing about it.
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	r.b.refitWithingsModelIfStale(stopped)
}

func TestTheWithingsModelPageFailsCleanly(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		setup func(t *testing.T, r *jobRig)
		call  func(r *jobRig) error
	}{
		"reading the stored fit": {
			func(t *testing.T, r *jobRig) { r.flaky.failOn("GetSetting:" + settingWithingsModel) },
			func(r *jobRig) error { _, err := r.api.AdminWithingsModel(r.root); return err },
		},
		"a stored fit that is not JSON": {
			func(t *testing.T, r *jobRig) {
				if err := r.st.PutSetting(ctx, settingWithingsModel, "not json"); err != nil {
					t.Fatal(err)
				}
			},
			func(r *jobRig) error { _, err := r.api.AdminWithingsModel(r.root); return err },
		},
		"listing the users for the page": {
			func(t *testing.T, r *jobRig) {
				seedWithingsScale(t, r, 1, 10, 80)
				if err := r.b.refitWithingsModel(ctx); err != nil {
					t.Fatal(err)
				}
				r.flaky.failOn("ListUsers")
			},
			func(r *jobRig) error { _, err := r.api.AdminWithingsModel(r.root); return err },
		},
		"listing the users for the fit": {
			func(t *testing.T, r *jobRig) {
				seedWithingsScale(t, r, 1, 10, 80)
				r.flaky.failOn("ListUsers")
			},
			func(r *jobRig) error { _, err := r.api.AdminRefitWithingsModel(r.root); return err },
		},
		"storing the fit": {
			func(t *testing.T, r *jobRig) { r.flaky.failOn("PutSetting:" + settingWithingsModel) },
			func(r *jobRig) error { _, err := r.api.AdminRefitWithingsModel(r.root); return err },
		},
		"a body service that fails the fit": {
			func(t *testing.T, r *jobRig) {
				ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					if strings.HasSuffix(req.URL.Path, "/users") {
						w.Write([]byte("[]"))
						return
					}
					http.Error(w, "boom", http.StatusInternalServerError)
				}))
				t.Cleanup(ts.Close)
				_, _, priv := bodyapi.GenerateKey()
				c, err := bodyapi.New(ts.URL, ts.Client(), "a-body-secret-of-this-test-0123456789", bodyapi.NewSigner(priv))
				if err != nil {
					t.Fatal(err)
				}
				r.b.body = bodyService{c: c}
			},
			func(r *jobRig) error { _, err := r.api.AdminRefitWithingsModel(r.root); return err },
		},
		"a body service that is down": {
			func(t *testing.T, r *jobRig) { r.b.body = bodyService{c: bodyDown(t)} },
			func(r *jobRig) error { _, err := r.api.AdminRefitWithingsModel(r.root); return err },
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newJobRig(t)
			tc.setup(t, r)
			if err := tc.call(r); err == nil {
				t.Fatal("no error")
			}
			if _, err := r.b.loadWithingsModel(ctx); name == "storing the fit" && err != nil {
				t.Fatalf("a failed store left a broken value: %v", err)
			}
		})
	}
}
