package apiclient

import (
	"context"
	"time"
)

// The Sleep mat calibration workflow: a guided two-phase measurement over the mat's live data
// that computes bounded presence thresholds and queues them for the mat. Household owners and
// administrators may run it; the data is device configuration, not a person's health record.

// The states of a calibration session.
const (
	SleepCalibrationEmpty    = "empty"
	SleepCalibrationOccupied = "occupied"
	SleepCalibrationApplying = "applying"
	SleepCalibrationApplied  = "applied"
	SleepCalibrationFailed   = "failed"
	SleepCalibrationStopped  = "stopped"
)

// The actions of a calibration session.
const (
	SleepCalibrationStart = "start"
	SleepCalibrationStop  = "stop"
	SleepCalibrationNext  = "next"
	SleepCalibrationApply = "apply"
)

// SleepCalibrationLimits is the device calibration switch and limits.
type SleepCalibrationLimits struct {
	Enabled       bool   `json:"enabled"`
	Entry         uint16 `json:"entry"`
	Score         uint16 `json:"score"`
	ExitTicks     uint8  `json:"exit_ticks"`
	PartnerRatio  uint8  `json:"partner_ratio,omitempty"`
	PartnerWeight uint8  `json:"partner_weight,omitempty"`
}

// SleepCalibrationSession is the progress of the current or last calibration session of a mat.
// It carries frame counts and ranges only, never a person's measurements or identity.
type SleepCalibrationSession struct {
	State           string                  `json:"state"`
	Phase           string                  `json:"phase,omitempty"`
	EmptyFrames     int                     `json:"empty_frames"`
	OccupiedFrames  int                     `json:"occupied_frames"`
	EmptyReady      bool                    `json:"empty_ready"`
	OccupiedReady   bool                    `json:"occupied_ready"`
	RequiredFrames  int                     `json:"required_frames"`
	RequiredSeconds int                     `json:"required_seconds"`
	StartedAt       time.Time               `json:"started_at"`
	LastFrameAt     *time.Time              `json:"last_frame_at,omitempty"`
	Limits          *SleepCalibrationLimits `json:"limits,omitempty"`
	Error           string                  `json:"error,omitempty"`
}

// SleepCalibrationState is the calibration page data of one Sleep mat.
type SleepCalibrationState struct {
	Available  bool                     `json:"available"`
	Enabled    bool                     `json:"enabled"`
	Configured bool                     `json:"configured"`
	Enrolled   bool                     `json:"enrolled"`
	Supported  bool                     `json:"supported"`
	DeviceID   int64                    `json:"device_id,omitempty"`
	Label      string                   `json:"label,omitempty"`
	Firmware   int                      `json:"firmware,omitempty"`
	Stored     *SleepCalibrationLimits  `json:"stored,omitempty"`
	Session    *SleepCalibrationSession `json:"session,omitempty"`
}

// SleepCalibrationAction is the action a calibration form asks for.
type SleepCalibrationAction struct {
	Action string `json:"action"`
}

func sleepCalibrationHouseholdPath(userID, householdID, deviceID int64) string {
	return sleepDevicePath(sleepHouseholdPath(userID, householdID, ""), deviceID, "/calibration")
}

// HouseholdSleepCalibration returns the calibration state of a Sleep mat in an owned household.
func (c *Client) HouseholdSleepCalibration(ctx context.Context, userID, householdID, deviceID int64) (SleepCalibrationState, error) {
	var out SleepCalibrationState
	err := c.Get(ctx, sleepCalibrationHouseholdPath(userID, householdID, deviceID), &out)
	return out, err
}

// HouseholdSleepCalibrationAction starts, advances, applies or stops the calibration session.
func (c *Client) HouseholdSleepCalibrationAction(ctx context.Context, userID, householdID, deviceID int64, action string) (DeviceResult, error) {
	var out DeviceResult
	err := c.Post(ctx, sleepCalibrationHouseholdPath(userID, householdID, deviceID), SleepCalibrationAction{Action: action}, &out)
	return out, err
}

// AdminSleepCalibration returns the calibration state of any Sleep mat for an administrator.
func (c *Client) AdminSleepCalibration(ctx context.Context, id int64) (SleepCalibrationState, error) {
	var out SleepCalibrationState
	err := c.Get(ctx, sleepAdminPath(id, "/calibration"), &out)
	return out, err
}

// AdminSleepCalibrationAction starts, advances, applies or stops the calibration session of a mat.
func (c *Client) AdminSleepCalibrationAction(ctx context.Context, id int64, action string) (AdminResult, error) {
	var out AdminResult
	err := c.Post(ctx, sleepAdminPath(id, "/calibration"), SleepCalibrationAction{Action: action}, &out)
	return out, err
}
