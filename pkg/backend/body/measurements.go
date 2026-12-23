package bodybackend

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// normRaw is the form a raw document is stored in (compact, with the characters encoding/json
// escapes), so that a document that came back from the database compares equal to the same one
// that a source sends again.
func normRaw(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	b, _ := json.Marshal(raw) // valid JSON was checked by validMeasurement
	return b
}

func sameMeasurement(a, b models.Measurement) bool {
	if !a.MeasuredAt.Equal(b.MeasuredAt) || a.Method != b.Method || a.Kind != b.Kind || len(a.Values) != len(b.Values) {
		return false
	}
	for k, v := range a.Values {
		if w, ok := b.Values[k]; !ok || math.Abs(v-w) >= 1e-9 {
			return false
		}
	}
	// A change of the metadata is a change: an import after an upgrade fills it in for the groups it
	// returns again.
	return a.Timezone == b.Timezone && a.Attrib == b.Attrib && reflect.DeepEqual(a.Device, b.Device) &&
		reflect.DeepEqual(a.Meta, b.Meta) && string(normRaw(a.Raw)) == string(normRaw(b.Raw))
}

// storedAt says whether one of the stored measurements was taken at the time of f and has one of its
// values.
func storedAt(stored []models.Measurement, f models.Measurement) bool {
	return slices.ContainsFunc(stored, func(m models.Measurement) bool {
		if !m.MeasuredAt.Equal(f.MeasuredAt) {
			return false
		}
		for k := range f.Values {
			if _, ok := m.Values[k]; ok {
				return true
			}
		}
		return false
	})
}

// measurementWindow is the time window that holds every measurement an import touches and the day
// of a re-import, with the same margin as the readings', and the external ids of the fetched ones.
// It is only asked for when there is at least one measurement or a day.
func measurementWindow(ms []models.Measurement, dayMode bool, day time.Time) (since, until time.Time, ids []string) {
	var lo, hi time.Time
	widen := func(t time.Time) {
		if lo.IsZero() || t.Before(lo) {
			lo = t
		}
		if hi.IsZero() || t.After(hi) {
			hi = t
		}
	}
	for _, m := range ms {
		widen(m.MeasuredAt)
		ids = append(ids, m.ExternalID)
	}
	if dayMode {
		widen(day)
	}
	return lo.Add(-reconcileMargin), hi.Add(reconcileMargin), ids
}

type measurementCounts struct{ imported, updated, removed int }

// reconcileMeasurements stores the measurements a source returned: new ones are added, changed ones
// replaced and unchanged ones left alone. A day re-import also removes the stored measurements of
// that day that the source no longer returns (seen holds the ids of every group it returned).
// Applying the same request twice changes nothing.
func (s *Service) reconcileMeasurements(ctx context.Context, userID int64, p bodyapi.EstimateParams, req bodyapi.ReconcileRequest, day time.Time) (measurementCounts, error) {
	var c measurementCounts
	if len(req.Measurements) == 0 && !req.DayMode {
		return c, nil
	}
	since, until, ids := measurementWindow(req.Measurements, req.DayMode, day)
	existing, err := s.store.MeasurementsForReconcile(ctx, userID, store.ListFilter{Since: since, Until: until}, req.Source, ids)
	if err != nil {
		return c, err
	}
	byExt := make(map[string]models.Measurement, len(existing))
	for _, m := range existing {
		byExt[m.ExternalID] = m
	}
	var write []models.Measurement
	for _, f := range req.Measurements {
		f.Kind = models.MeasurementKind(f.Values)
		old, ok := byExt[f.ExternalID]
		// As for the readings (keepStored): a YOW backup's external ids are not those of an upload.
		if req.InsertOnly && (ok || (req.Source == models.SourceYOW && storedAt(existing, f))) {
			continue
		}
		if ok && req.Source == models.SourceYOW {
			f = keepFM(old, f)
		}
		switch {
		case !ok:
			c.imported++
		case sameMeasurement(old, f):
			continue
		default:
			c.updated++
		}
		write = append(write, f)
	}
	if len(write) > 0 {
		if _, err := s.store.UpsertMeasurementsOnDevice(ctx, userID, req.DeviceRef, write); err != nil {
			return c, err
		}
	}
	if req.DayMode {
		seen := make(map[string]bool, len(req.Seen))
		for _, id := range req.Seen {
			seen[id] = true
		}
		fetched := map[string]bool{models.FamilyMeas: len(req.Families) == 0}
		for _, f := range req.Families {
			fetched[f] = true
		}
		var gone []int64
		for _, m := range existing {
			if dayKey(m.MeasuredAt, p.Location()) == day.Format("2006-01-02") && !seen[m.ExternalID] && fetched[models.MeasurementFamily(m.ExternalID)] {
				gone = append(gone, m.ID)
			}
		}
		if len(gone) > 0 {
			n, err := s.store.DeleteMeasurements(ctx, userID, gone)
			if err != nil {
				return c, err
			}
			c.removed = n
		}
	}
	return c, nil
}

// ---- handlers ----

func validKind(kind string) bool {
	switch kind {
	case "", models.KindScale, models.KindBloodPressure, models.KindTemperature, models.KindOther:
		return true
	}
	return false
}

// maxKeys is the most keys one list call may ask for.
const maxKeys = 64

// scanFactor times the page size is the most rows a list by keys reads before it returns what it
// has, so that a user with no matching measurement does not make it read the whole table.
const scanFactor = 10

// parseKeys reads the keys of a list call: comma separated, each a known key.
func parseKeys(raw string) ([]string, bool) {
	if raw == "" {
		return nil, true
	}
	keys := strings.Split(raw, ",")
	if len(keys) > maxKeys {
		return nil, false
	}
	for _, k := range keys {
		if _, _, ok := models.MeasureRange(k); !ok {
			return nil, false
		}
	}
	return keys, true
}

// listByKeys lists the measurements that have one of keys (any, when keys is empty) and not only
// values of without, newest first. A page is Limit matches (one more is looked for, to know whether an older page exists);
// when too many rows go by without filling it, it returns what it has with the cursor to go on from.
func (s *Service) listByKeys(ctx context.Context, userID int64, kind string, keys, without, withoutKinds []string, f store.ListFilter) ([]models.Measurement, *store.Cursor, error) {
	wanted := func(m models.Measurement) bool {
		return (len(keys) == 0 || models.HasAnyKey(m.Values, keys)) && !models.OnlyKeys(m.Values, without) && !slices.Contains(withoutKinds, m.Kind)
	}
	if f.Limit <= 0 {
		ms, _, err := s.store.ListMeasurementsPage(ctx, userID, kind, f)
		if err != nil {
			return nil, nil, err
		}
		var out []models.Measurement
		for _, m := range ms {
			if wanted(m) {
				out = append(out, m)
			}
		}
		return out, nil, nil
	}
	var out []models.Measurement
	scanned := 0
	for {
		ms, next, err := s.store.ListMeasurementsPage(ctx, userID, kind, f)
		if err != nil {
			return nil, nil, err
		}
		for _, m := range ms {
			if !wanted(m) {
				continue
			}
			out = append(out, m)
			if len(out) > f.Limit { // one more than the page: there is an older page
				last := out[f.Limit-1]
				return out[:f.Limit], &store.Cursor{MeasuredAt: last.MeasuredAt.UTC(), ID: last.ID}, nil
			}
		}
		scanned += len(ms)
		if next == nil || scanned >= scanFactor*f.Limit {
			return out, next, nil
		}
		f.After = next
	}
}

func (s *Service) listMeasurements(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	f, ok := listFilter(w, r)
	if !ok {
		return
	}
	kind := r.URL.Query().Get("kind")
	if !validKind(kind) {
		fail(w, bodyapi.CodeInvalid, "invalid kind")
		return
	}
	keys, ok := parseKeys(r.URL.Query().Get("keys"))
	if !ok {
		fail(w, bodyapi.CodeInvalid, "invalid keys")
		return
	}
	without, ok := parseKeys(r.URL.Query().Get("without"))
	if !ok {
		fail(w, bodyapi.CodeInvalid, "invalid keys")
		return
	}
	var withoutKinds []string
	if raw := r.URL.Query().Get("without_kinds"); raw != "" {
		withoutKinds = strings.Split(raw, ",")
		for _, k := range withoutKinds {
			if k == "" || !validKind(k) {
				fail(w, bodyapi.CodeInvalid, "invalid kind")
				return
			}
		}
	}
	var ms []models.Measurement
	var next *store.Cursor
	var err error
	if len(keys) > 0 || len(without) > 0 || len(withoutKinds) > 0 {
		ms, next, err = s.listByKeys(r.Context(), c.Subject, kind, keys, without, withoutKinds, f)
	} else {
		ms, next, err = s.store.ListMeasurementsPage(r.Context(), c.Subject, kind, f)
	}
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": orEmpty(ms), "next": nextString(next)})
}

// pointPage is how many measurements one read of the points call takes from the store.
const pointPage = 500

// listPoints returns the values of some keys over time for a chart: every measurement is read
// newest first, so that when a user has more than bodyapi.MaxPoints values the newest are kept, and
// the answer is oldest first.
func (s *Service) listPoints(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	keys, ok := parseKeys(r.URL.Query().Get("keys"))
	if !ok || len(keys) == 0 {
		fail(w, bodyapi.CodeInvalid, "invalid keys")
		return
	}
	f, ok := listFilter(w, r)
	if !ok {
		return
	}
	f.Limit, f.After = pointPage, nil
	release, ok := acquire(w, r, s.bulkSlots)
	if !ok {
		return
	}
	defer release()
	var out []bodyapi.Point
	for len(out) < bodyapi.MaxPoints {
		ms, next, err := s.store.ListMeasurementsPage(r.Context(), c.Subject, "", f)
		if err != nil {
			storeError(w, err)
			return
		}
		for _, m := range ms {
			for _, k := range keys {
				if v, has := m.Values[k]; has && len(out) < bodyapi.MaxPoints {
					out = append(out, bodyapi.Point{T: m.MeasuredAt.UTC(), Key: k, V: v})
				}
			}
		}
		if next == nil {
			break
		}
		f.After = next
	}
	slices.Reverse(out)
	writeJSON(w, http.StatusOK, map[string]any{"items": orEmpty(out)})
}

func (s *Service) deleteMeasurement(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteMeasurement(r.Context(), c.Subject, id); err != nil {
		storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
