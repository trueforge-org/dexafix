package bodybackend

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func (f *faultyStore) ListDevices(ctx context.Context, userID int64) ([]models.Device, error) {
	if err := f.err("ListDevices"); err != nil {
		return nil, err
	}
	return f.BodyStore.ListDevices(ctx, userID)
}

func (f *faultyStore) UpsertDevices(ctx context.Context, userID int64, ds []models.Device) (int, error) {
	if err := f.err("UpsertDevices"); err != nil {
		return 0, err
	}
	return f.BodyStore.UpsertDevices(ctx, userID, ds)
}

var _ store.BodyStore = (*faultyStore)(nil)

func TestADeviceANeedsTheSourceOfTheImportAnIdAndShortTextsAndRealTimes(t *testing.T) {
	long := strings.Repeat("x", maxDeviceText+1)
	longTZ := strings.Repeat("x", maxTimezone+1)
	before := earliestMeasurement.Add(-time.Hour)
	ok := func() models.Device {
		return models.Device{Source: "withings", ExternalID: "abc", Model: "Body+", ModelID: ip(13)}
	}
	for _, tc := range []struct {
		name string
		mod  func(d *models.Device)
		want string
	}{
		{"a valid device", func(*models.Device) {}, ""},
		{"a device of another source", func(d *models.Device) { d.Source = "demo" }, "needs the source"},
		{"a device without an id", func(d *models.Device) { d.ExternalID = "" }, "needs the source"},
		{"a long id", func(d *models.Device) { d.ExternalID = long }, "limited to"},
		{"a long model", func(d *models.Device) { d.Model = long }, "limited to"},
		{"a long type", func(d *models.Device) { d.Type = long }, "limited to"},
		{"a long battery", func(d *models.Device) { d.Battery = long }, "limited to"},
		{"a long firmware", func(d *models.Device) { d.Firmware = long }, "limited to"},
		{"a long timezone", func(d *models.Device) { d.Timezone = longTZ }, "timezone is limited"},
		{"a negative model number", func(d *models.Device) { d.ModelID = ip(-1) }, "model_id is out of range"},
		{"a model number beyond range", func(d *models.Device) { n := maxMetaNumber + 1; d.ModelID = &n }, "model_id is out of range"},
		{"a first session before the dawn of measuring", func(d *models.Device) { d.FirstSession = &before }, "first_session is not a real time"},
		{"a last session before the dawn of measuring", func(d *models.Device) { d.LastSession = &before }, "last_session is not a real time"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := ok()
			tc.mod(&d)
			err := validDevice(&d, "withings")
			if (tc.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestAnImportKeepsItsDevicesAndRefusesABadOne(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	req := bodyapi.ReconcileRequest{Source: "withings", Devices: []models.Device{{Source: "withings", ExternalID: "d1", Model: "Body+", ModelID: ip(13)}}}
	if _, err := r.client.Reconcile(ctx, r.sub(0), req); err != nil {
		t.Fatal(err)
	}
	ds, err := r.client.Devices(ctx, r.sub(0))
	if err != nil || len(ds) != 1 || ds[0].ExternalID != "d1" || ds[0].UserID != r.users[0].ID {
		t.Fatalf("got %+v %v", ds, err)
	}
	if ds, err := r.client.Devices(ctx, r.sub(1)); err != nil || len(ds) != 0 {
		t.Fatalf("another user's devices: %+v %v", ds, err)
	}
	req.Devices[0].ExternalID = ""
	if _, err := r.client.Reconcile(ctx, r.sub(0), req); err == nil || !strings.Contains(err.Error(), "device 0") {
		t.Fatalf("a bad device is refused and named: %v", err)
	}
	req.Devices = make([]models.Device, maxDevices+1)
	if _, err := r.client.Reconcile(ctx, r.sub(0), req); err == nil {
		t.Fatal("too many devices are refused")
	}
}

func TestTheDeviceCallsFailCleanlyWhenTheStoreDoes(t *testing.T) {
	boom := errors.New("disk on fire")
	const imp = `{"source":"withings","devices":[{"source":"withings","external_id":"d1"}]}`
	for _, tc := range []struct {
		name, fail, method, path string
		scope                    bodyapi.Scope
		body                     string
	}{
		{"listing devices", "ListDevices", "GET", "/devices", bodyapi.ScopeRead, ""},
		{"an export reading the devices", "ListDevices", "GET", "/export", bodyapi.ScopeRead, ""},
		{"an import storing its devices", "UpsertDevices", "POST", "/readings/reconcile", bodyapi.ScopeWrite, imp},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, fs := newFaultRig(t)
			fs.failWith(tc.fail, boom)
			a := r.send(t, tc.method, tc.path, tc.scope, true, tc.body)
			if a.status != http.StatusInternalServerError || a.code != bodyapi.CodeInternal || strings.Contains(a.raw, "disk") {
				t.Fatalf("got %+v", a)
			}
		})
	}
}
