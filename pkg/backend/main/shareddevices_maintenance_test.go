package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func (f *flakyStore) PurgeRelayMessages(ctx context.Context, before time.Time) (int64, error) {
	if f.fails("PurgeRelayMessages") {
		return 0, errFlaky
	}
	return f.Store.PurgeRelayMessages(ctx, before)
}

func (f *flakyStore) PurgeDeviceNotices(ctx context.Context, before time.Time) (int64, error) {
	if f.fails("PurgeDeviceNotices") {
		return 0, errFlaky
	}
	return f.Store.PurgeDeviceNotices(ctx, before)
}

func (f *flakyStore) PurgeUnattributedRefs(ctx context.Context, before time.Time) (int64, error) {
	if f.fails("PurgeUnattributedRefs") {
		return 0, errFlaky
	}
	return f.Store.PurgeUnattributedRefs(ctx, before)
}

func (f *flakyStore) ListUserHouseholdMemberships(ctx context.Context, userID int64) ([]models.HouseholdMember, error) {
	if f.fails("ListUserHouseholdMemberships") {
		return nil, errFlaky
	}
	return f.Store.ListUserHouseholdMemberships(ctx, userID)
}

func (f *flakyStore) ListUserDeviceMoves(ctx context.Context, userID int64) ([]models.DeviceMove, error) {
	if f.fails("ListUserDeviceMoves") {
		return nil, errFlaky
	}
	return f.Store.ListUserDeviceMoves(ctx, userID)
}

// bodyPurging is a body service that answers the purge of unassigned weigh-ins with the count.
func bodyPurging(t *testing.T, deleted string) *bodyapi.Client {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"deleted":` + deleted + `}`))
	}))
	t.Cleanup(ts.Close)
	_, _, priv := bodyapi.GenerateKey()
	c, err := bodyapi.New(ts.URL, bodyapi.HTTPClient(nil), "a-body-secret-of-this-test-0123456789", bodyapi.NewSigner(priv))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPurgeSharedDevices(t *testing.T) {
	ctx := context.Background()
	t.Run("every step that fails is logged and the rest goes on", func(t *testing.T) {
		lines := captureLog(t)
		r := newJobRig(t)
		r.b.body = bodyService{c: bodyDown(t)}
		r.flaky.failOn("PurgeRelayMessages", "PurgeDeviceNotices", "PurgeUnattributedRefs")
		r.b.purgeSharedDevices(ctx)
		for _, what := range []string{"purge relay messages", "purge device notices", "purge unattributed references", "purge unattributed readings"} {
			if !lines.has(what) {
				t.Errorf("the log lacks %q:\n%s", what, lines.String())
			}
		}
	})
	t.Run("a cancelled run says nothing", func(t *testing.T) {
		lines := captureLog(t)
		r := newJobRig(t)
		r.flaky.failOn("PurgeRelayMessages")
		c, cancel := context.WithCancel(ctx)
		cancel()
		r.b.purgeSharedDevices(c)
		if lines.has("purge relay messages") {
			t.Error("a cancelled run logged a failure")
		}
	})
	t.Run("what was deleted is logged", func(t *testing.T) {
		lines := captureLog(t)
		r := newJobRig(t)
		r.b.body = bodyService{c: bodyPurging(t, "3")}
		r.b.purgeSharedDevices(ctx)
		if !lines.has("purged old unassigned weigh-ins") {
			t.Errorf("the log lacks the purge:\n%s", lines.String())
		}
	})
	t.Run("nothing deleted is not logged", func(t *testing.T) {
		lines := captureLog(t)
		r := newJobRig(t)
		r.b.body = bodyService{c: bodyPurging(t, "0")}
		r.b.purgeSharedDevices(ctx)
		if lines.has("purged old unassigned weigh-ins") {
			t.Error("a purge of nothing was logged")
		}
	})
	t.Run("zero days keeps them for good", func(t *testing.T) {
		r := newJobRig(t)
		if err := r.st.PutSetting(ctx, settingUnattributedDays, "0"); err != nil {
			t.Fatal(err)
		}
		if err := r.b.reloadSettings(ctx); err != nil {
			t.Fatal(err)
		}
		r.b.purgeSharedDevices(ctx)
		if n := r.flaky.called("PurgeUnattributedRefs"); n != 0 {
			t.Errorf("the pointers were purged %d times with 0 days", n)
		}
	})
}

func TestTheUnattributedDaysSetting(t *testing.T) {
	ctx := context.Background()
	r := newJobRig(t)
	if err := r.b.reloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if got := r.b.cfg().unattributedDays; got != defaultUnattributedDays {
		t.Errorf("default = %d", got)
	}
	for value, want := range map[string]int{"7": 7, "0": 0, "99999": defaultUnattributedDays, "x": defaultUnattributedDays} {
		if err := r.st.PutSetting(ctx, settingUnattributedDays, value); err != nil {
			t.Fatal(err)
		}
		if err := r.b.reloadSettings(ctx); err != nil {
			t.Fatal(err)
		}
		if got := r.b.cfg().unattributedDays; got != want {
			t.Errorf("%q: %d, want %d", value, got, want)
		}
	}
	r.flaky.failOn("GetSetting:" + settingUnattributedDays)
	if err := r.b.reloadSettings(ctx); err == nil {
		t.Error("the settings were loaded although the days could not be read")
	}
}

func TestTheDataExportHasTheSharedDevicesAndSaysWhatFails(t *testing.T) {
	ctx := context.Background()
	r := newJobRig(t)
	u, err := r.st.GetUser(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	e, err := r.b.buildDataExport(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	if e.HouseholdMemberships == nil || e.DeviceMoves == nil {
		t.Errorf("memberships %v and moves %v must be lists, not null", e.HouseholdMemberships, e.DeviceMoves)
	}
	for _, call := range []string{"ListUserHouseholdMemberships", "ListUserDeviceMoves"} {
		t.Run(call, func(t *testing.T) {
			f := newJobRig(t)
			f.flaky.failOn(call)
			if _, err := f.b.buildDataExport(ctx, u); err == nil {
				t.Error("the export went on")
			}
		})
	}
}

func TestABodyConflictIsAnExistingValue(t *testing.T) {
	err := bodyErr(&bodyapi.Error{Code: bodyapi.CodeConflict, Message: "taken"})
	if !errors.Is(err, store.ErrExists) {
		t.Fatalf("a conflict became %v", err)
	}
}
