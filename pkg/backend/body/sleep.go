package bodybackend

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

// Sleep data of a WSM02 mat: the minutes and summary/activity records of one device. The calls of
// the device take a device token of scope device-sleep with subject 0; a call for a user also needs
// that user's write token in HeaderTargetToken. The service knows nothing about who owns a mat.

const (
	// maxSleepBody is the size limit of an upload: 200 records of up to 64 KiB and 10 000 minutes.
	maxSleepBody = 32 << 20
)

var earliestSleepTime = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

const (
	sleepNoTarget = iota
	sleepOptionalTarget
	sleepRequiredTarget
)

// sleepGuard lets a call about a sleep device through: the secret, a token of scope device-sleep
// with subject 0 for exactly the device in the path, and, when targetMode says so, the target
// user's write token in HeaderTargetToken. Every failure answers like guard.
func (s *Service) sleepGuard(targetMode int, h func(http.ResponseWriter, *http.Request, bodyapi.Claims, bodyapi.Claims)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.secretOK(r.Header.Get(bodyapi.HeaderSecret)) {
			fail(w, bodyapi.CodeUnauthorized, "unauthorized")
			return
		}
		device := r.PathValue("device")
		c, err := s.verify.Verify(r.Header.Get(bodyapi.HeaderToken), s.now())
		if err != nil {
			fail(w, bodyapi.CodeUnauthorized, "unauthorized")
			return
		}
		if len(device) > bodyapi.MaxDeviceRef || !c.AllowsDevice(bodyapi.ScopeDeviceSleep, device) || c.Subject != 0 {
			fail(w, bodyapi.CodeForbidden, "forbidden")
			return
		}
		var target bodyapi.Claims
		if targetMode != sleepNoTarget {
			if raw := r.Header.Get(bodyapi.HeaderTargetToken); raw != "" {
				if target, err = s.verify.Verify(raw, s.now()); err != nil {
					fail(w, bodyapi.CodeUnauthorized, "unauthorized")
					return
				}
				if !target.Scope.Allows(bodyapi.ScopeWrite) || target.Subject <= 0 {
					fail(w, bodyapi.CodeForbidden, "forbidden")
					return
				}
			} else if targetMode == sleepRequiredTarget {
				fail(w, bodyapi.CodeUnauthorized, "unauthorized")
				return
			}
		}
		h(w, r, c, target)
	}
}

func checkSleepTime(t time.Time, now time.Time) bool {
	return !t.Before(earliestSleepTime) && !t.After(now.Add(24*time.Hour))
}

func validSleepMinute(m *models.SleepMinute, now time.Time) error {
	if m.At == 0 {
		return errors.New("at is required")
	}
	if !checkSleepTime(time.Unix(m.At, 0).UTC(), now) {
		return errors.New("at must be between 2000-01-01 and tomorrow")
	}
	return nil
}

func validSleepRecord(r *models.SleepRecord, now time.Time) error {
	if !models.ValidSleepRecordKind(r.Kind) {
		return errors.New("kind must be summary or activity")
	}
	if r.ExternalID == "" || len(r.ExternalID) > maxDeviceText {
		return fmt.Errorf("external_id is required and limited to %d characters", maxDeviceText)
	}
	if !checkSleepTime(r.Start, now) {
		return errors.New("start must be between 2000-01-01 and tomorrow")
	}
	if !checkSleepTime(r.End, now) {
		return errors.New("end must be between 2000-01-01 and tomorrow")
	}
	if r.End.Before(r.Start) {
		return errors.New("end cannot be before start")
	}
	if len(r.Raw) > models.MaxSleepRecordRaw {
		return fmt.Errorf("raw is limited to %d bytes", models.MaxSleepRecordRaw)
	}
	if len(r.Raw) > 0 && !json.Valid(r.Raw) {
		return errors.New("raw must be valid JSON")
	}
	r.Raw = normRaw(r.Raw)
	return nil
}

func validSleepWindow(from, to time.Time) error {
	if from.IsZero() || to.IsZero() {
		return errors.New("from and to are required")
	}
	if !from.Before(to) {
		return errors.New("from must be before to")
	}
	if to.Sub(from) > models.MaxSleepWindowDays*24*time.Hour {
		return fmt.Errorf("the window is limited to %d days", models.MaxSleepWindowDays)
	}
	return nil
}

func (s *Service) sleepWindowQuery(w http.ResponseWriter, r *http.Request) (time.Time, time.Time, bool) {
	q := r.URL.Query()
	from, err := time.Parse(time.RFC3339Nano, q.Get("from"))
	if err != nil {
		fail(w, bodyapi.CodeInvalid, "invalid from")
		return time.Time{}, time.Time{}, false
	}
	to, err := time.Parse(time.RFC3339Nano, q.Get("to"))
	if err != nil {
		fail(w, bodyapi.CodeInvalid, "invalid to")
		return time.Time{}, time.Time{}, false
	}
	if err := validSleepWindow(from, to); err != nil {
		fail(w, bodyapi.CodeInvalid, err.Error())
		return time.Time{}, time.Time{}, false
	}
	return from, to, true
}

func (s *Service) putSleep(w http.ResponseWriter, r *http.Request, _, target bodyapi.Claims) {
	device := r.PathValue("device")
	var in bodyapi.SleepPutRequest
	if !decode(w, r, maxSleepBody, &in) {
		return
	}
	if in.DeviceRef == "" || in.DeviceRef != device || len(in.DeviceRef) > bodyapi.MaxDeviceRef {
		fail(w, bodyapi.CodeInvalid, "device_ref must name the device of the token")
		return
	}
	if in.TargetUser < 0 {
		fail(w, bodyapi.CodeInvalid, "target_user cannot be negative")
		return
	}
	if in.TargetUser == 0 && target.Subject != 0 {
		fail(w, bodyapi.CodeForbidden, "forbidden")
		return
	}
	if in.TargetUser > 0 && target.Subject == 0 {
		fail(w, bodyapi.CodeUnauthorized, "unauthorized")
		return
	}
	if in.TargetUser > 0 && target.Subject != in.TargetUser {
		fail(w, bodyapi.CodeForbidden, "forbidden")
		return
	}
	if len(in.Minutes) > models.MaxSleepMinutes || len(in.Records) > models.MaxSleepRecords {
		fail(w, bodyapi.CodeInvalid, "batch too large")
		return
	}
	now := s.now()
	seen := map[int64]bool{}
	for i := range in.Minutes {
		m := &in.Minutes[i]
		if err := validSleepMinute(m, now); err != nil {
			fail(w, bodyapi.CodeInvalid, fmt.Sprintf("minute %d: %s", i, err))
			return
		}
		if seen[m.At] {
			fail(w, bodyapi.CodeInvalid, fmt.Sprintf("minute %d: duplicate minute", i))
			return
		}
		seen[m.At] = true
	}
	for i := range in.Records {
		if err := validSleepRecord(&in.Records[i], now); err != nil {
			fail(w, bodyapi.CodeInvalid, fmt.Sprintf("record %d: %s", i, err))
			return
		}
	}
	res, err := s.store.PutSleep(r.Context(), device, in.TargetUser, in.Minutes, in.Records)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bodyapi.SleepResult{Minutes: res.Minutes, Records: res.Records})
}

func (s *Service) listSleepMinutes(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	from, to, ok := s.sleepWindowQuery(w, r)
	if !ok {
		return
	}
	ms, err := s.store.ListSleepMinutes(r.Context(), c.Subject, from, to)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": orEmpty(ms)})
}

func (s *Service) listSleepRecords(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	from, to, ok := s.sleepWindowQuery(w, r)
	if !ok {
		return
	}
	rs, err := s.store.ListSleepRecords(r.Context(), c.Subject, from, to)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": orEmpty(rs)})
}

func (s *Service) lastSleep(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	m, err := s.store.LastSleep(r.Context(), c.Subject)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Service) listUnassignedSleep(w http.ResponseWriter, r *http.Request, _, _ bodyapi.Claims) {
	from, to, ok := s.sleepWindowQuery(w, r)
	if !ok {
		return
	}
	spans, err := s.store.ListUnassignedSleepSpans(r.Context(), r.PathValue("device"), from, to)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": orEmpty(spans)})
}

func (s *Service) claimSleep(w http.ResponseWriter, r *http.Request, _, target bodyapi.Claims) {
	var in bodyapi.SleepRange
	if !decode(w, r, maxSmallBody, &in) {
		return
	}
	if err := validSleepWindow(in.From, in.To); err != nil {
		fail(w, bodyapi.CodeInvalid, err.Error())
		return
	}
	res, err := s.store.ClaimSleep(r.Context(), r.PathValue("device"), in.From, in.To, target.Subject)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bodyapi.SleepResult{Minutes: res.Minutes, Records: res.Records})
}

func (s *Service) deleteUnassignedSleep(w http.ResponseWriter, r *http.Request, _, _ bodyapi.Claims) {
	from, to, ok := s.sleepWindowQuery(w, r)
	if !ok {
		return
	}
	res, err := s.store.DeleteUnassignedSleep(r.Context(), r.PathValue("device"), from, to)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bodyapi.SleepResult{Minutes: res.Minutes, Records: res.Records})
}

func (s *Service) purgeUnassignedSleep(w http.ResponseWriter, r *http.Request, _ bodyapi.Claims) {
	var req bodyapi.PurgeRequest
	if !decode(w, r, maxSmallBody, &req) {
		return
	}
	if req.Days < 1 || req.Days > maxPurgeDays {
		fail(w, bodyapi.CodeInvalid, "invalid request: days must be between 1 and 3650")
		return
	}
	n, err := s.store.PurgeUnassignedSleep(r.Context(), s.now().AddDate(0, 0, -req.Days))
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": n})
}
