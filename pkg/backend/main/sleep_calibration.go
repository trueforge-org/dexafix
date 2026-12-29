package mainbackend

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasbackend"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// The WSM02 calibration workflow: an owner or administrator guides the mat through an empty-bed
// phase and an occupied-bed phase over the live stream the gateway already authenticates. The
// analysis is in extrasbackend (extrasbackend.CalibrationCollector), the limits are validated and
// clamped with extrasbackend.Calibration.Clamp, and confirmed limits are stored in
// wsm02_calibration through extrasbackend/extrasstore. One active session per mat prevents
// conflicting calibration runs.
//
// A session lives in the memory of one api process, like the live frame sink it reads: a restart
// drops it without touching the stored limits, and calibration does not work with more than one
// api process.

const (
	// A collecting phase ends after sleepCalibrationTTL without a step or a frame that counted.
	// Applying waits longer: the mat checks in as rarely as every 30 minutes.
	sleepCalibrationTTL      = 40 * time.Minute
	sleepCalibrationApplyTTL = 90 * time.Minute
	// sleepCalibrationLiveSeconds is how long the gateway is asked to hold the live stream, so
	// that there is time to get onto the mat between the phases.
	sleepCalibrationLiveSeconds = 600
	maxSleepCalibrationSessions = 64
)

type sleepCalibrationSession struct {
	DeviceID    int64
	MAC         string
	Build       int
	Phase       extrasbackend.CalibrationPhase
	Collector   extrasbackend.CalibrationCollector
	State       string
	StartedAt   time.Time
	ProgressAt  time.Time // of the last step or counted frame
	LastFrameAt time.Time
	Pending     *extrasbackend.Calibration
	Limits      *extrasbackend.Calibration
	AppliedAt   time.Time
	Error       string
}

func (s *sleepCalibrationSession) active() bool {
	switch s.State {
	case apiclient.SleepCalibrationEmpty, apiclient.SleepCalibrationOccupied, apiclient.SleepCalibrationApplying:
		return true
	}
	return false
}

type sleepCalibrationManager struct {
	mu       sync.Mutex
	now      func() time.Time
	byDevice map[int64]*sleepCalibrationSession
	byMAC    map[string]*sleepCalibrationSession
}

func newSleepCalibrationManager() *sleepCalibrationManager {
	return &sleepCalibrationManager{
		now:      time.Now,
		byDevice: map[int64]*sleepCalibrationSession{},
		byMAC:    map[string]*sleepCalibrationSession{},
	}
}

func (m *sleepCalibrationManager) expireLocked(now time.Time) {
	for _, s := range m.byDevice {
		ttl := sleepCalibrationTTL
		if s.State == apiclient.SleepCalibrationApplying {
			ttl = sleepCalibrationApplyTTL
		}
		if s.active() && now.Sub(s.ProgressAt) > ttl {
			s.State = apiclient.SleepCalibrationFailed
			s.Error = "The calibration session timed out. Start it again."
			s.Pending = nil
		}
	}
}

func (m *sleepCalibrationManager) deleteLocked(s *sleepCalibrationSession) {
	delete(m.byDevice, s.DeviceID)
	if m.byMAC[s.MAC] == s {
		delete(m.byMAC, s.MAC)
	}
}

func (m *sleepCalibrationManager) roomLocked() bool {
	if len(m.byDevice) < maxSleepCalibrationSessions {
		return true
	}
	var oldest *sleepCalibrationSession
	for _, s := range m.byDevice {
		if !s.active() && (oldest == nil || s.StartedAt.Before(oldest.StartedAt)) {
			oldest = s
		}
	}
	if oldest == nil {
		return false
	}
	m.deleteLocked(oldest)
	return true
}

func (m *sleepCalibrationManager) putLocked(s *sleepCalibrationSession) {
	if old := m.byDevice[s.DeviceID]; old != nil {
		m.deleteLocked(old)
	}
	m.byDevice[s.DeviceID] = s
	m.byMAC[s.MAC] = s
}

func sleepCalibrationLimitsView(c extrasbackend.Calibration) *apiclient.SleepCalibrationLimits {
	return &apiclient.SleepCalibrationLimits{
		Enabled: c.Enabled, Entry: c.Limits.Entry, Score: c.Limits.Score, ExitTicks: c.Limits.ExitTicks,
		PartnerRatio: c.Limits.PartnerRatio, PartnerWeight: c.Limits.PartnerWeight,
	}
}

func (s *sleepCalibrationSession) view() *apiclient.SleepCalibrationSession {
	out := &apiclient.SleepCalibrationSession{
		State: s.State, Phase: string(s.Phase),
		EmptyFrames: s.Collector.Empty.Frames, OccupiedFrames: s.Collector.Occupied.Frames,
		EmptyReady:      s.Collector.Ready(extrasbackend.CalibrationPhaseEmpty),
		OccupiedReady:   s.Collector.Ready(extrasbackend.CalibrationPhaseOccupied),
		RequiredFrames:  extrasbackend.CalibrationMinFrames,
		RequiredSeconds: int(extrasbackend.CalibrationMinSpan / time.Second),
		StartedAt:       s.StartedAt, Error: s.Error,
	}
	if !s.LastFrameAt.IsZero() {
		t := s.LastFrameAt
		out.LastFrameAt = &t
	}
	if s.Limits != nil {
		out.Limits = sleepCalibrationLimitsView(*s.Limits)
	}
	return out
}

func (m *sleepCalibrationManager) snapshot(deviceID int64) *apiclient.SleepCalibrationSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expireLocked(m.now().UTC())
	s := m.byDevice[deviceID]
	if s == nil {
		return nil
	}
	return s.view()
}

// recordCalibrationFrame feeds an accepted live frame into the matching calibration session.
// Frames of mats without a session are ignored. When the frame echoes pending limits, the limits
// are stored as confirmed; an invalid frame does not advance a collecting phase.
func (s *Backend) recordCalibrationFrame(ctx context.Context, in matapi.LiveFrame) {
	if s.sleepCalib == nil {
		return
	}
	m := s.sleepCalib
	now := m.now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expireLocked(now)
	sess := m.byMAC[in.Mat]
	if sess == nil {
		return
	}
	switch sess.State {
	case apiclient.SleepCalibrationEmpty:
		if sess.Collector.Add(extrasbackend.CalibrationPhaseEmpty, in.Frame, in.At) == nil {
			sess.LastFrameAt = now
			if !sess.Collector.Ready(sess.Phase) {
				sess.ProgressAt = now
			}
		}
	case apiclient.SleepCalibrationOccupied:
		if sess.Collector.Add(extrasbackend.CalibrationPhaseOccupied, in.Frame, in.At) == nil {
			sess.LastFrameAt = now
			if !sess.Collector.Ready(sess.Phase) {
				sess.ProgressAt = now
			}
		}
	case apiclient.SleepCalibrationApplying:
		if sess.Pending == nil || !sess.Pending.Echoed(sess.Build, in.Frame) {
			return
		}
		saved, err := s.yow.mats.SaveExtrasCalibration(ctx, sess.DeviceID, sess.Build, *sess.Pending)
		if err != nil {
			log.Warn().Err(err).Int64("device", sess.DeviceID).Msg("could not store confirmed Sleep mat calibration")
			sess.State = apiclient.SleepCalibrationFailed
			sess.Error = "The mat confirmed the calibration limits, but DexaFix could not store them."
			sess.Pending = nil
			return
		}
		sess.Limits = &saved
		sess.Pending = nil
		sess.State = apiclient.SleepCalibrationApplied
		sess.AppliedAt = now
		sess.Error = ""
	}
}

// sleepCalibrationReply is what a running session adds to a TLS reply of its mat: the hold of the
// live stream and, while applying, the calibration packet.
func (s *Backend) sleepCalibrationReply(_ context.Context, deviceID int64, _ int) ([]matapi.Control, int) {
	if s.sleepCalib == nil {
		return nil, 0
	}
	m := s.sleepCalib
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expireLocked(m.now().UTC())
	sess := m.byDevice[deviceID]
	if sess == nil || !sess.active() {
		return nil, 0
	}
	if sess.State != apiclient.SleepCalibrationApplying || sess.Pending == nil {
		return nil, sleepCalibrationLiveSeconds
	}
	c := *sess.Pending // Limits clamped it for the build
	return []matapi.Control{{
		Mat: sess.MAC, Op: matapi.ControlOpSetCalibration,
		Entry: c.Limits.Entry, Score: c.Limits.Score, ExitTicks: c.Limits.ExitTicks,
		Enabled: c.Enabled, PartnerRatio: c.Limits.PartnerRatio, PartnerWeight: c.Limits.PartnerWeight,
	}}, sleepCalibrationLiveSeconds
}

// dropSleepCalibration forgets the session of a mat that is removed.
func (s *Backend) dropSleepCalibration(deviceID int64) {
	if s.sleepCalib == nil {
		return
	}
	m := s.sleepCalib
	m.mu.Lock()
	defer m.mu.Unlock()
	if sess := m.byDevice[deviceID]; sess != nil {
		m.deleteLocked(sess)
	}
}

// sleepCalibrationState builds the page state of one mat. It reports only device configuration and
// calibration progress, never personal or health data of another household.
func (s *Backend) sleepCalibrationState(ctx context.Context, d models.SharedDevice) (apiclient.SleepCalibrationState, error) {
	out := apiclient.SleepCalibrationState{DeviceID: d.ID, Label: d.Label}
	if s.yow == nil || s.yow.mats == nil {
		return out, nil
	}
	out.Available = true
	cfg, err := s.wsm02Config(ctx)
	if err != nil {
		return out, err
	}
	out.Enabled = cfg.Enabled
	target, err := s.sleepLiveTargetValue(ctx)
	if err != nil {
		return out, err
	}
	out.Configured = target != ""
	mat, err := s.yow.mats.DeviceByID(ctx, d.ID)
	if err != nil {
		if errors.Is(err, matstore.ErrNotFound) {
			return out, nil
		}
		return out, s.yowSleepErr(err)
	}
	out.Enrolled = true
	out.Firmware = mat.Firmware
	out.Supported = matextras.AtLeast(mat.Firmware, matextras.BuildLive)
	if cal, ok, err := s.yow.mats.ExtrasCalibration(ctx, d.ID); err == nil {
		if ok {
			out.Stored = sleepCalibrationLimitsView(cal)
		}
	} else if !errors.Is(err, extrasbackend.ErrExtrasMissing) {
		return out, err
	}
	if s.sleepCalib != nil {
		out.Session = s.sleepCalib.snapshot(d.ID)
	}
	return out, nil
}

// sleepCalibrationAction starts, stops, advances or applies a calibration session.
func (s *Backend) sleepCalibrationAction(ctx context.Context, d models.SharedDevice, action string) (string, bool, error) {
	switch action {
	case apiclient.SleepCalibrationStart:
		return s.sleepCalibrationStart(ctx, d)
	case apiclient.SleepCalibrationStop:
		return s.sleepCalibrationStop(d)
	case apiclient.SleepCalibrationNext:
		return s.sleepCalibrationNext(d)
	case apiclient.SleepCalibrationApply:
		return s.sleepCalibrationApply(ctx, d)
	}
	return "Unknown calibration action.", true, nil
}

func sleepCalibrationMatReady(ctx context.Context, s *Backend, d models.SharedDevice) (matstore.Device, string, bool, error) {
	if s.yow == nil || s.yow.mats == nil {
		return matstore.Device{}, "Sleep mat support is not available.", true, nil
	}
	mat, err := s.yow.mats.DeviceByID(ctx, d.ID)
	if err != nil {
		if errors.Is(err, matstore.ErrNotFound) {
			return matstore.Device{}, "This Sleep mat is not enrolled yet.", true, nil
		}
		return matstore.Device{}, "", false, s.yowSleepErr(err)
	}
	if !d.Enabled {
		return matstore.Device{}, "This Sleep mat is switched off.", true, nil
	}
	if mat.State != matstore.StateActive {
		return matstore.Device{}, "The Sleep mat has not finished setup yet.", true, nil
	}
	if mat.Firmware == 0 {
		return matstore.Device{}, "The Sleep mat has not checked in yet, so its firmware build is not known.", true, nil
	}
	if !matextras.AtLeast(mat.Firmware, matextras.BuildLive) {
		return matstore.Device{}, "This Sleep mat's firmware build does not support calibration; build 104 or newer is required.", true, nil
	}
	cfg, err := s.wsm02Config(ctx)
	if err != nil {
		return matstore.Device{}, "", false, err
	}
	if !cfg.Enabled {
		return matstore.Device{}, "Sleep mat traffic is turned off.", true, nil
	}
	target, err := s.sleepLiveTargetValue(ctx)
	if err != nil {
		return matstore.Device{}, "", false, err
	}
	if target == "" {
		return matstore.Device{}, "The live stream is not configured; set the live target on the Admin page first.", true, nil
	}
	return mat, "", false, nil
}

func (s *Backend) sleepCalibrationStart(ctx context.Context, d models.SharedDevice) (string, bool, error) {
	mat, msg, refused, err := sleepCalibrationMatReady(ctx, s, d)
	if err != nil || refused {
		return msg, refused, err
	}
	m := s.sleepCalib
	now := m.now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expireLocked(now)
	if old := m.byDevice[d.ID]; old != nil && old.active() {
		return "A calibration session is already running for this Sleep mat.", true, nil
	}
	if !m.roomLocked() {
		return "Too many calibration sessions are running; try again in a few minutes.", true, nil
	}
	if err := s.yow.mats.QueueExtrasCommand(ctx, d.ID, matlive.CommandLive); err != nil {
		if errors.Is(err, extrasbackend.ErrExtrasMissing) {
			return "Sleep mat extras storage is not available.", true, nil
		}
		return "", false, err
	}
	m.putLocked(&sleepCalibrationSession{
		DeviceID: d.ID, MAC: mat.MAC, Build: mat.Firmware,
		Phase: extrasbackend.CalibrationPhaseEmpty, State: apiclient.SleepCalibrationEmpty, StartedAt: now, ProgressAt: now,
	})
	return "Calibration session started. Keep the bed empty for the first measurements.", false, nil
}

func (s *Backend) sleepCalibrationStop(d models.SharedDevice) (string, bool, error) {
	m := s.sleepCalib
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expireLocked(m.now().UTC())
	sess := m.byDevice[d.ID]
	if sess == nil || !sess.active() {
		return "No calibration session is running.", true, nil
	}
	msg := "The calibration session was stopped; stored limits were not changed."
	if sess.State == apiclient.SleepCalibrationApplying {
		msg = "The calibration session was stopped. The mat may already have taken the queued limits; run a new calibration to be sure."
	}
	sess.State = apiclient.SleepCalibrationStopped
	sess.Error = ""
	sess.Pending = nil
	return msg, false, nil
}

func minFramesMessage(n int, seconds int) string {
	return fmt.Sprintf("at least %d live frames over %d seconds", n, seconds)
}

func (s *Backend) sleepCalibrationNext(d models.SharedDevice) (string, bool, error) {
	m := s.sleepCalib
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expireLocked(m.now().UTC())
	sess := m.byDevice[d.ID]
	if sess == nil || sess.State != apiclient.SleepCalibrationEmpty {
		return "There is no calibration session waiting for the empty-bed measurements.", true, nil
	}
	if !sess.Collector.Ready(extrasbackend.CalibrationPhaseEmpty) {
		return "Keep the bed empty until " + minFramesMessage(extrasbackend.CalibrationMinFrames, int(extrasbackend.CalibrationMinSpan/time.Second)) + " are collected.", true, nil
	}
	sess.Phase = extrasbackend.CalibrationPhaseOccupied
	sess.State = apiclient.SleepCalibrationOccupied
	sess.ProgressAt = m.now().UTC()
	return "Occupied-bed measurement started. Keep lying on the mat.", false, nil
}

func (s *Backend) sleepCalibrationApply(ctx context.Context, d models.SharedDevice) (string, bool, error) {
	if s.yow == nil || s.yow.mats == nil {
		return "Calibration is not available.", true, nil
	}
	m := s.sleepCalib
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expireLocked(m.now().UTC())
	sess := m.byDevice[d.ID]
	if sess == nil || sess.State != apiclient.SleepCalibrationOccupied {
		return "There is no calibration session waiting for the occupied-bed measurements.", true, nil
	}
	if !sess.Collector.Ready(extrasbackend.CalibrationPhaseOccupied) {
		return "Keep one person on the mat until " + minFramesMessage(extrasbackend.CalibrationMinFrames, int(extrasbackend.CalibrationMinSpan/time.Second)) + " are collected.", true, nil
	}
	cal, err := sess.Collector.Limits(sess.Build)
	if err != nil {
		switch {
		case errors.Is(err, extrasbackend.ErrCalibrationUncertain):
			sess.State = apiclient.SleepCalibrationFailed
			sess.Error = "The empty and occupied measurements did not separate. Stored limits were not changed; start again."
			return sess.Error, true, nil
		case errors.Is(err, extrasbackend.ErrUnsupportedBuild):
			return "This Sleep mat's firmware build does not support calibration; build 104 or newer is required.", true, nil
		default:
			return "The calibration measurements are not complete yet.", true, nil
		}
	}
	if err := s.yow.mats.QueueExtrasCommand(ctx, d.ID, matlive.CommandLive); err != nil {
		if errors.Is(err, extrasbackend.ErrExtrasMissing) {
			return "Sleep mat extras storage is not available.", true, nil
		}
		return "", false, err
	}
	sess.Limits = &cal
	sess.Pending = &cal
	sess.State = apiclient.SleepCalibrationApplying
	sess.ProgressAt = m.now().UTC()
	sess.Error = ""
	return "The calibration limits were queued. They are sent on the mat's next secure check-in and confirmed when the mat echoes them.", false, nil
}
