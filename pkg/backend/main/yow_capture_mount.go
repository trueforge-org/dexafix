package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalebackend "github.com/trueforge-org/dexafix/pkg/withings/backend"
	"github.com/trueforge-org/dexafix/pkg/withings/capturecheck"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// The backend half of the yow-capture worker (pkg/withings/capture), which reads once from
// Withings what a scale had there. There is one queued or running job per scale; it carries no
// payload, only the scale in its key. The scale's secret is read when the job is leased and is in
// that lease only. The state shown on Admin -> Scales is yow_scales.capture_state: "pending" while
// a job is wanted, then "captured" or "failed".

const (
	captureFailed     = "failed"
	captureKeyPrefix  = scaleapi.KindCapture + ":"
	captureAttempts   = 3
	captureRunning    = 2
	captureRetryBase  = time.Minute
	captureJobTimeout = 2 * time.Minute
)

func yowCaptureProvider() workerProvider {
	return workerProvider{
		Name: scaleapi.ProviderCapture, Label: "YOW scale capture",
		Kinds: []kindSpec{{
			Kind: scaleapi.KindCapture, Label: "YOW scale capture",
			Defaults: kindDefaults{MaxRunning: captureRunning, MaxAttempts: captureAttempts, RetryBase: captureRetryBase, Timeout: captureJobTimeout},
			Lease:    leaseYowCapture,
			Apply:    applyYowCapture,
			Ended:    yowCaptureEnded,
		}},
	}
}

// yowCaptureScale loads the scale of a capture job.
func (s *Backend) yowCaptureScale(ctx context.Context, j models.Job) (yowstore.Scale, devicemodel.Model, error) {
	id, err := strconv.ParseInt(strings.TrimPrefix(j.DedupeKey, captureKeyPrefix), 10, 64)
	if err != nil || s.yow == nil {
		return yowstore.Scale{}, devicemodel.Model{}, yowstore.ErrNotFound
	}
	sc, err := s.yow.stores.ScaleByDevice(ctx, id)
	if err != nil {
		return sc, devicemodel.Model{}, err
	}
	m, _ := devicemodel.Lookup(sc.Model) // enrolment only stores a known model
	return sc, m, nil
}

func leaseYowCapture(ctx context.Context, s *Backend, j models.Job) (any, error) {
	sc, m, err := s.yowCaptureScale(ctx, j)
	if errors.Is(err, yowstore.ErrNotFound) {
		return nil, permanent(errors.New("the scale no longer exists"))
	}
	if err != nil {
		return nil, err
	}
	return scaleapi.CapturePayload{ScaleID: sc.DeviceID, MAC: sc.MAC, Secret: sc.Secret, Model: m.Name, CurrentFW: scaleapi.CaptureFirmware(m.Name)}, nil
}

// applyYowCapture checks what a worker read and stores it, sealed. A capture that is not usable
// fails the job and says why on the scale.
func applyYowCapture(ctx context.Context, s *Backend, j models.Job, result json.RawMessage) (string, error) {
	var got scaleapi.CaptureResult
	if err := json.Unmarshal(result, &got); err != nil {
		return "", errBadResult
	}
	sc, m, err := s.yowCaptureScale(ctx, j)
	if errors.Is(err, yowstore.ErrNotFound) {
		return "", errBadResult
	}
	if err != nil {
		return "", err
	}
	checked, err := capturecheck.Check(m, got)
	if err != nil { // the text repeats nothing that was captured
		if serr := s.yow.stores.SetCaptureState(ctx, sc.DeviceID, captureFailed, err.Error()); serr != nil {
			return "", serr
		}
		return "", fmt.Errorf("%w: %w", errBadResult, err)
	}
	if err := s.yow.stores.SetCaptured(ctx, sc.DeviceID, scalebackend.ApplyCapture(m, sc.Captured, checked), time.Now()); err != nil {
		return "", err
	}
	s.yow.svc.InvalidateRoster(sc.DeviceID)
	s.auditBackground(0, auditYowCapture, "device="+strconv.FormatInt(sc.DeviceID, 10)+" captured people="+strconv.Itoa(len(checked.Users)))
	return "", nil
}

// yowCaptureEnded records on the scale that its job ended without a capture.
func yowCaptureEnded(ctx context.Context, s *Backend, j models.Job) {
	if j.State == models.JobSucceeded {
		return
	}
	sc, _, err := s.yowCaptureScale(ctx, j)
	if err != nil || sc.CaptureState != capturePending {
		return // removed, or the reason is there already
	}
	reason := j.Error
	if reason == "" {
		reason = "the capture was canceled"
	}
	if err := s.yow.stores.SetCaptureState(ctx, sc.DeviceID, captureFailed, reason); err != nil {
		log.Error().Err(err).Int64("device", sc.DeviceID).Msg("could not record a failed capture")
	}
	s.auditBackground(0, auditYowCapture, "device="+strconv.FormatInt(sc.DeviceID, 10)+" failed")
}

// queuedCapture says what became of a request for a capture.
type queuedCapture struct {
	created bool   // a new job; false when one was waiting already
	refused string // why no job could be queued, also stored on the scale
}

// yowQueueCapture marks the capture of a scale as pending and queues its job.
func (s *Backend) yowQueueCapture(ctx context.Context, deviceID int64, origin string) (queuedCapture, error) {
	var q queuedCapture
	if err := s.yow.stores.SetCaptureState(ctx, deviceID, capturePending, ""); err != nil {
		return q, err
	}
	var err error
	_, q.created, err = s.enqueueJob(ctx, enqueueSpec{Kind: scaleapi.KindCapture, Origin: origin, Dedupe: captureKeyPrefix + strconv.FormatInt(deviceID, 10)})
	switch {
	case errors.Is(err, errKindPaused):
		q.refused = "captures are paused on the Workers page"
	case errors.Is(err, errTooManyJobs):
		q.refused = "too many captures are waiting"
	default:
		return q, err
	}
	return q, s.yow.stores.SetCaptureState(ctx, deviceID, captureFailed, q.refused)
}

// yowRequeueCaptures queues the job of every scale that is pending without one.
func (s *Backend) yowRequeueCaptures(ctx context.Context) {
	scales, err := s.yow.stores.ListScales(ctx)
	for i := 0; err == nil && i < len(scales); i++ {
		if scales[i].CaptureState == capturePending {
			_, err = s.yowQueueCapture(ctx, scales[i].DeviceID, models.JobOriginSystem)
		}
	}
	if err != nil && ctx.Err() == nil {
		log.Error().Err(err).Msg("queue the waiting YOW captures")
	}
}

// yowForgetCaptured takes the captured people with these numbers off a scale.
func (s *Backend) yowForgetCaptured(ctx context.Context, deviceID int64, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	sc, err := s.yow.stores.ScaleByDevice(ctx, deviceID)
	if err != nil {
		return yowNotFound(err)
	}
	text, changed := scalebackend.ForgetCaptured(sc.Captured, ids)
	if !changed {
		return nil
	}
	// SetCaptured marks the capture done: put back the state it had.
	if err := s.yow.stores.SetCaptured(ctx, deviceID, text, sc.CapturedAt); err != nil {
		return err
	}
	if err := s.yow.stores.SetCaptureState(ctx, deviceID, sc.CaptureState, sc.CaptureError); err != nil {
		return err
	}
	s.yow.svc.InvalidateRoster(deviceID)
	return nil
}
