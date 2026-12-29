package bodybackend

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

// Snoring clips of a WSM02 mat: a parsed clip uploaded by the device (one whose audio is a playback
// WAV) and read by its owner. The device calls take a device-sleep token bound to the device; a call
// for a user also carries that user's token in HeaderTargetToken.

const (
	// maxClipUploadBody bounds the JSON body of a clip upload: the base64 of MaxSleepClipAudio plus
	// the metadata and JSON overhead.
	maxClipUploadBody = 8 << 20
	// wavHeaderLen is the fixed header of a 16-bit mono PCM WAV.
	wavHeaderLen = 44
)

func validSleepClip(c *models.SleepClip, audio []byte, now time.Time) error {
	switch {
	case c.ClipID == "" || len(c.ClipID) > models.MaxSleepClipID:
		return fmt.Errorf("clip_id is required and limited to %d characters", models.MaxSleepClipID)
	case !checkSleepTime(c.Start, now):
		return errors.New("start must be between 2000-01-01 and tomorrow")
	case c.DurationMs <= 0 || c.DurationMs > models.MaxSleepClipDurationMs:
		return fmt.Errorf("duration_ms must be between 1 and %d", models.MaxSleepClipDurationMs)
	case c.SampleRate < models.MinSleepClipRate || c.SampleRate > models.MaxSleepClipRate:
		return fmt.Errorf("sample_rate must be between %d and %d", models.MinSleepClipRate, models.MaxSleepClipRate)
	case c.Shift < 0 || c.Shift > models.MaxSleepClipShift:
		return fmt.Errorf("shift must be between 0 and %d", models.MaxSleepClipShift)
	case len(audio) < wavHeaderLen || len(audio) > models.MaxSleepClipAudio:
		return fmt.Errorf("audio must be a WAV file of %d to %d bytes", wavHeaderLen, models.MaxSleepClipAudio)
	case string(audio[:4]) != "RIFF" || string(audio[8:12]) != "WAVE":
		return errors.New("audio must be a WAV file")
	}
	return nil
}

func (s *Service) putSleepClip(w http.ResponseWriter, r *http.Request, _, target bodyapi.Claims) {
	device := r.PathValue("device")
	var in bodyapi.SleepClipPutRequest
	if !decode(w, r, maxClipUploadBody, &in) {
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
	clip := models.SleepClip{
		ClipID: in.ClipID, Start: in.Start, DurationMs: in.DurationMs,
		SampleRate: in.SampleRate, Shift: in.Shift, Aborted: in.Aborted,
	}
	if err := validSleepClip(&clip, in.Audio, s.now()); err != nil {
		fail(w, bodyapi.CodeInvalid, err.Error())
		return
	}
	saved, err := s.store.PutSleepClip(r.Context(), device, in.TargetUser, clip, in.Audio)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Service) listSleepClips(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	from, to, ok := s.sleepWindowQuery(w, r)
	if !ok {
		return
	}
	clips, err := s.store.ListSleepClips(r.Context(), c.Subject, from, to)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": orEmpty(clips)})
}

// parseClipRange reads a single byte range of a clip of size bytes. ok is false when the range is
// malformed or lies outside the audio.
func parseClipRange(header string, size int) (first, last int, ok bool) {
	spec, found := strings.CutPrefix(header, "bytes=")
	if !found || size <= 0 || strings.Contains(spec, ",") {
		return 0, 0, false
	}
	a, b, found := strings.Cut(spec, "-")
	if !found {
		return 0, 0, false
	}
	if a == "" {
		n, err := strconv.Atoi(b)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		if n > size {
			n = size
		}
		return size - n, size - 1, true
	}
	start, err := strconv.Atoi(a)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false
	}
	if b == "" {
		return start, size - 1, true
	}
	end, err := strconv.Atoi(b)
	if err != nil || end < start {
		return 0, 0, false
	}
	if end >= size {
		end = size - 1
	}
	return start, end, true
}

func (s *Service) sleepClipData(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	audio, err := s.store.SleepClipAudio(r.Context(), c.Subject, id)
	if err != nil {
		storeError(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "audio/wav")
	h.Set("Accept-Ranges", "bytes")
	if spec := r.Header.Get("Range"); spec != "" {
		first, last, ok := parseClipRange(spec, len(audio))
		if !ok {
			h.Set("Content-Range", "bytes */"+strconv.Itoa(len(audio)))
			writeJSON(w, http.StatusRequestedRangeNotSatisfiable, bodyapi.Error{Code: bodyapi.CodeInvalid, Message: "range not satisfiable"})
			return
		}
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", first, last, len(audio)))
		h.Set("Content-Length", strconv.Itoa(last-first+1))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(audio[first : last+1])
		return
	}
	h.Set("Content-Length", strconv.Itoa(len(audio)))
	w.WriteHeader(http.StatusOK)
	w.Write(audio)
}

func (s *Service) listUnassignedSleepClips(w http.ResponseWriter, r *http.Request, _, _ bodyapi.Claims) {
	from, to, ok := s.sleepWindowQuery(w, r)
	if !ok {
		return
	}
	clips, err := s.store.ListUnassignedSleepClips(r.Context(), r.PathValue("device"), from, to)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": orEmpty(clips)})
}

func (s *Service) claimSleepClips(w http.ResponseWriter, r *http.Request, _, target bodyapi.Claims) {
	var in bodyapi.SleepRange
	if !decode(w, r, maxSmallBody, &in) {
		return
	}
	if err := validSleepWindow(in.From, in.To); err != nil {
		fail(w, bodyapi.CodeInvalid, err.Error())
		return
	}
	n, err := s.store.ClaimSleepClips(r.Context(), r.PathValue("device"), in.From, in.To, target.Subject)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bodyapi.SleepClipCount{Clips: n})
}

func (s *Service) deleteUnassignedSleepClips(w http.ResponseWriter, r *http.Request, _, _ bodyapi.Claims) {
	from, to, ok := s.sleepWindowQuery(w, r)
	if !ok {
		return
	}
	n, err := s.store.DeleteUnassignedSleepClips(r.Context(), r.PathValue("device"), from, to)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bodyapi.SleepClipCount{Clips: n})
}

func (s *Service) deleteSleepClip(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteSleepClip(r.Context(), c.Subject, id); err != nil {
		storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) deleteSleepClipRef(w http.ResponseWriter, r *http.Request, _, _ bodyapi.Claims) {
	if err := s.store.DeleteSleepClipRef(r.Context(), r.PathValue("device"), r.PathValue("clip")); err != nil {
		storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) purgeSleepClips(w http.ResponseWriter, r *http.Request, _ bodyapi.Claims) {
	var req bodyapi.PurgeRequest
	if !decode(w, r, maxSmallBody, &req) {
		return
	}
	if req.Days == 0 {
		req.Days = models.DefaultSleepClipRetentionDays
	}
	if req.Days < 1 || req.Days > maxPurgeDays {
		fail(w, bodyapi.CodeInvalid, "invalid request: days must be between 1 and 3650")
		return
	}
	n, err := s.store.PurgeSleepClips(r.Context(), s.now().AddDate(0, 0, -req.Days))
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bodyapi.SleepClipCount{Clips: n})
}
