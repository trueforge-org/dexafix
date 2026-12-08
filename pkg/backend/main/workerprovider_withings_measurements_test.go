package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestAWithingsResultStoresItsMeasurementsForTheJobsUserWithTheKindTheServiceDecides(t *testing.T) {
	f := newWorkerFixture(t)
	ctx := context.Background()
	at := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second)
	other := strconv.FormatInt(f.admin.ID, 10)
	result := fmt.Sprintf(`{"readings":[],"seen":["m1","m2"],"measurements":[
		{"id":777,"user_id":%s,"kind":"temperature","source":"withings","external_id":"m1","method":"device","measured_at":%q,
		 "values":{"systolic_bp_mmhg":121,"diastolic_bp_mmhg":79},"raw":{"grpid":1}},
		{"source":"withings","external_id":"m2","method":"device","measured_at":%q,"values":{"body_temperature_c":36.6}}]}`,
		other, at.Format(time.RFC3339), at.Add(time.Hour).Format(time.RFC3339))
	out, err := applyWithingsImport(ctx, f.b, models.Job{UserID: f.user.ID, Kind: kindWithingsImport}, json.RawMessage(result))
	if err != nil || !strings.Contains(out, `"measurements_imported":2`) {
		t.Fatalf("result: %q, %v", out, err)
	}
	if ms, _ := f.st.ListMeasurements(ctx, f.admin.ID); len(ms) != 0 {
		t.Fatalf("a worker put a measurement on another user: %+v", ms)
	}
	got, err := f.st.ListMeasurements(ctx, f.user.ID)
	if err != nil || len(got) != 2 {
		t.Fatalf("stored: %+v, %v", got, err)
	}
	byID := map[string]models.Measurement{}
	for _, m := range got {
		byID[m.ExternalID] = m
	}
	if m := byID["m1"]; m.ID == 777 || m.UserID != f.user.ID || m.Kind != models.KindBloodPressure || string(m.Raw) != `{"grpid":1}` {
		t.Errorf("m1: %+v", m)
	}
	if m := byID["m2"]; m.Kind != models.KindTemperature || m.Values["body_temperature_c"] != 36.6 {
		t.Errorf("m2: %+v", m)
	}
}

func TestAWithingsResultWithABadMeasurementIsRefusedWhole(t *testing.T) {
	f := newWorkerFixture(t)
	ctx := context.Background()
	at := time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339)
	m := func(fields string) string {
		return `{"readings":[],"measurements":[{"method":"device","values":{"systolic_bp_mmhg":120},` + fields + `}]}`
	}
	for name, result := range map[string]string{
		"another source":                      m(`"source":"somewhere","external_id":"m1","measured_at":"` + at + `"`),
		"no external id":                      m(`"source":"withings","measured_at":"` + at + `"`),
		"no time":                             m(`"source":"withings","external_id":"m1"`),
		"a time in year 1":                    m(`"source":"withings","external_id":"m1","measured_at":"0001-01-01T08:00:00Z"`),
		"a time a week ahead":                 m(`"source":"withings","external_id":"m1","measured_at":"` + time.Now().Add(7*24*time.Hour).UTC().Format(time.RFC3339) + `"`),
		"a measurement that is not an object": `{"readings":[],"measurements":[1]}`,
	} {
		if _, err := applyWithingsImport(ctx, f.b, models.Job{UserID: f.user.ID, Kind: kindWithingsImport}, json.RawMessage(result)); !errors.Is(err, errBadResult) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if ms, _ := f.st.ListMeasurements(ctx, f.user.ID); len(ms) != 0 {
		t.Errorf("a refused result stored %+v", ms)
	}
}

// A day import is applied to the day of the job: it removes the measurements of that day that
// Withings no longer returns and leaves the other days alone.
func TestADayImportRemovesTheMeasurementsWithingsNoLongerReturns(t *testing.T) {
	f := newWorkerFixture(t)
	ctx := context.Background()
	day := time.Now().UTC().Add(-5 * 24 * time.Hour).Format(dateLayout)
	dayStart, _ := time.Parse(dateLayout, day)
	apply := func(payload importPayload, result string) string {
		t.Helper()
		p, _ := json.Marshal(payload)
		out, err := applyWithingsImport(ctx, f.b, models.Job{UserID: f.user.ID, Kind: kindWithingsImport, Payload: string(p)}, json.RawMessage(result))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	one := func(id string, at time.Time) string {
		return fmt.Sprintf(`{"source":"withings","external_id":%q,"method":"device","measured_at":%q,"values":{"systolic_bp_mmhg":120}}`, id, at.Format(time.RFC3339))
	}
	apply(importPayload{}, `{"readings":[],"seen":["a","b"],"measurements":[`+one("a", dayStart.Add(8*time.Hour))+`,`+one("b", dayStart.Add(-12*time.Hour))+`]}`)
	out := apply(importPayload{Day: day}, `{"readings":[],"seen":[]}`)
	if !strings.Contains(out, `"measurements_removed":1`) {
		t.Fatalf("day import: %s", out)
	}
	left, _ := f.st.ListMeasurements(ctx, f.user.ID)
	if len(left) != 1 || left[0].ExternalID != "b" {
		t.Fatalf("left: %+v", left)
	}
}
