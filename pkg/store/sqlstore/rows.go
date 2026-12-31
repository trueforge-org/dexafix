package sqlstore

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// The row types below map the schema for bun. They are kept separate from pkg/models so the domain
// types stay free of persistence concerns.

type userRow struct {
	bun.BaseModel `bun:"table:users"`

	ID                       int64      `bun:"id,pk"` // random, see newUserID
	Username                 string     `bun:"username"`
	FirstName                string     `bun:"first_name"`
	LastName                 string     `bun:"last_name"`
	Role                     string     `bun:"role"`
	Email                    string     `bun:"email"`
	EmailLookup              *string    `bun:"email_lookup"`
	EmailVerifiedAt          *time.Time `bun:"email_verified_at"`
	HeightCm                 *float64   `bun:"height_cm"`
	BirthDate                string     `bun:"birth_date"` // sealed YYYY-MM-DD, or empty
	Sex                      string     `bun:"sex"`        // sealed male, female or intersex, or empty
	Timezone                 string     `bun:"timezone"`
	CreatedAt                time.Time  `bun:"created_at"`
	AthleteDefault           bool       `bun:"athlete_default"`
	MethodRanking            string     `bun:"method_ranking"`
	HiddenColumns            string     `bun:"hidden_columns"`
	ChartFields              string     `bun:"chart_fields"`
	HideSDChart              bool       `bun:"hide_sd_chart"`
	HideSDTiles              bool       `bun:"hide_sd_tiles"`
	WeightSmoothingOff       bool       `bun:"weight_smoothing_off"`
	DexaCalibrationOff       bool       `bun:"dexa_calibration_off"`
	WeightUnit               string     `bun:"weight_unit"`
	HeightUnit               string     `bun:"height_unit"`
	StrengthLevelAuto        bool       `bun:"strengthlevel_auto"`
	StrengthLevelBulk        bool       `bun:"strengthlevel_bulk"`
	WithingsAutoAllowed      bool       `bun:"withings_auto_allowed"`
	WithingsAuto             bool       `bun:"withings_auto"`
	WithingsVerboseAllowed   bool       `bun:"withings_verbose_allowed"`
	WithingsVerbose          bool       `bun:"withings_verbose"`
	StrengthLevelPushAllowed bool       `bun:"strengthlevel_push_allowed"`
	StrengthLevelPush        bool       `bun:"strengthlevel_push"`
	DataVersion              int64      `bun:"data_version"`
	PasskeyHandle            *string    `bun:"passkey_handle"`
	JobPriority              int        `bun:"job_priority"`
	// ProfileHouseholdID is set for a guest or child profile (see profiles.go), nil for an account.
	ProfileHouseholdID *int64 `bun:"profile_household_id"`
}

func (r *userRow) toModel() models.User {
	var keys, hidden []string
	if r.MethodRanking != "" {
		keys = strings.Split(r.MethodRanking, ",")
	}
	if r.HiddenColumns != "" {
		hidden = strings.Split(r.HiddenColumns, ",")
	}
	var charts []string
	switch r.ChartFields {
	case "":
	case chartFieldsNone:
		charts = []string{}
	default:
		charts = strings.Split(r.ChartFields, ",")
	}
	tz := r.Timezone
	if tz == "" {
		tz = "UTC"
	}
	var profile int64
	if r.ProfileHouseholdID != nil {
		profile = *r.ProfileHouseholdID
	}
	return models.User{
		ProfileHousehold:         profile,
		ID:                       r.ID,
		Username:                 r.Username,
		FirstName:                r.FirstName,
		LastName:                 r.LastName,
		Role:                     r.Role,
		Email:                    r.Email,
		EmailVerifiedAt:          r.EmailVerifiedAt,
		HeightCm:                 r.HeightCm,
		Timezone:                 tz,
		CreatedAt:                r.CreatedAt,
		AthleteDefault:           r.AthleteDefault,
		MethodRanking:            models.NormalizeRanking(keys),
		HiddenColumns:            hidden,
		ChartFields:              charts,
		HideSDChart:              r.HideSDChart,
		HideSDTiles:              r.HideSDTiles,
		WeightSmoothingOff:       r.WeightSmoothingOff,
		DexaCalibrationOff:       r.DexaCalibrationOff,
		WeightUnit:               r.WeightUnit,
		HeightUnit:               r.HeightUnit,
		StrengthLevelAuto:        r.StrengthLevelAuto,
		StrengthLevelBulk:        r.StrengthLevelBulk,
		WithingsAutoAllowed:      r.WithingsAutoAllowed,
		WithingsAuto:             r.WithingsAuto,
		WithingsVerboseAllowed:   r.WithingsVerboseAllowed,
		WithingsVerbose:          r.WithingsVerbose,
		StrengthLevelPushAllowed: r.StrengthLevelPushAllowed,
		StrengthLevelPush:        r.StrengthLevelPush,
		DataVersion:              r.DataVersion,
		JobPriority:              r.JobPriority,
	}
}

// bodyStateRow counts the changes to one user's scans and readings (see bumpBodyVersion).
type bodyStateRow struct {
	bun.BaseModel `bun:"table:body_user_state"`

	UserID      int64 `bun:"user_id,pk"`
	DataVersion int64 `bun:"data_version"`
}

// scaleRow is one scale reading. The columns that identify and order it are plain; the measured
// values and the notes are in Data (see scaleValues), encrypted when the store has a key.
// bodyMetaRow is a row of body_meta: the key check of the body domain.
type bodyMetaRow struct {
	bun.BaseModel `bun:"table:body_meta"`

	Name      string    `bun:"name,pk"`
	Value     string    `bun:"value"`
	UpdatedAt time.Time `bun:"updated_at"`
}

type scaleRow struct {
	bun.BaseModel `bun:"table:scale_readings"`

	ID          int64     `bun:"id,pk,autoincrement"`
	UserID      int64     `bun:"user_id"`
	MeasuredAt  time.Time `bun:"measured_at"`
	Source      string    `bun:"source"`
	Method      string    `bun:"method"`
	AthleteMode bool      `bun:"athlete_mode"`
	ExternalID  *string   `bun:"external_id"`
	CreatedAt   time.Time `bun:"created_at"`
	RowUID      string    `bun:"row_uid"`
	Data        string    `bun:"data"`
	DeviceRef   *string   `bun:"device_ref"` // the shared device it was taken on (plain, see migration 00005)
	MovedFrom   *int64    `bun:"moved_from"` // the user it was moved away from

	Vals scaleValues `bun:"-"` // what Data holds, while a row is being written
}

// scaleValues is the document in scaleRow.Data.
type scaleValues struct {
	WeightKg         *float64 `json:"weight_kg,omitempty"`
	FatRatioPct      *float64 `json:"fat_ratio_pct,omitempty"`
	FatMassKg        *float64 `json:"fat_mass_kg,omitempty"`
	FatFreeMassKg    *float64 `json:"fat_free_mass_kg,omitempty"`
	MuscleMassKg     *float64 `json:"muscle_mass_kg,omitempty"`
	HydrationKg      *float64 `json:"hydration_kg,omitempty"`
	BoneMassKg       *float64 `json:"bone_mass_kg,omitempty"`
	VisceralFatIndex *float64 `json:"visceral_fat_index,omitempty"`
	// Device and Meta are what an import knows about the scale and the algorithm of the reading.
	Device *models.DeviceRef `json:"device,omitempty"`
	Meta   *models.ValueMeta `json:"meta,omitempty"`
	// The conditions of the weigh-in (see models.ScaleReading).
	Fasted        *bool  `json:"fasted,omitempty"`
	LoadedLastDay *bool  `json:"loaded_last_day,omitempty"`
	Phase         string `json:"phase,omitempty"`
	Notes         string `json:"notes,omitempty"`
	// AthleteSet: a person gave the row's athlete mode (see models.ScaleReading).
	AthleteSet bool `json:"athlete_set,omitempty"`
}

// measurementRow is one measure group of a source, laid out like scaleRow.
type measurementRow struct {
	bun.BaseModel `bun:"table:measurements"`

	ID         int64     `bun:"id,pk,autoincrement"`
	UserID     int64     `bun:"user_id"`
	MeasuredAt time.Time `bun:"measured_at"`
	Source     string    `bun:"source"`
	Method     string    `bun:"method"`
	Kind       string    `bun:"kind"`
	ExternalID string    `bun:"external_id"`
	CreatedAt  time.Time `bun:"created_at"`
	RowUID     string    `bun:"row_uid"`
	Data       string    `bun:"data"`
	DeviceRef  *string   `bun:"device_ref"`
	MovedFrom  *int64    `bun:"moved_from"`

	Vals measurementValues `bun:"-"` // what Data holds, while a row is being written
}

// measurementValues is the document in measurementRow.Data.
type measurementValues struct {
	Values   map[string]float64          `json:"values"`
	Meta     map[string]models.ValueMeta `json:"meta,omitempty"`
	Device   *models.DeviceRef           `json:"device,omitempty"`
	Timezone string                      `json:"timezone,omitempty"`
	Attrib   int                         `json:"attrib,omitempty"`
	Raw      json.RawMessage             `json:"raw,omitempty"`
}

// deviceRow is one device of a source, laid out like measurementRow: what identifies it is plain,
// the description is in Data (see deviceValues).
type deviceRow struct {
	bun.BaseModel `bun:"table:devices"`

	ID         int64     `bun:"id,pk,autoincrement"`
	UserID     int64     `bun:"user_id"`
	Source     string    `bun:"source"`
	ExternalID string    `bun:"external_id"`
	LastSeen   time.Time `bun:"last_seen"`
	CreatedAt  time.Time `bun:"created_at"`
	RowUID     string    `bun:"row_uid"`
	Data       string    `bun:"data"`

	Vals deviceValues `bun:"-"` // what Data holds, while a row is being written
}

// deviceValues is the document in deviceRow.Data.
type deviceValues struct {
	Type         string     `json:"type,omitempty"`
	Model        string     `json:"model,omitempty"`
	ModelID      *int       `json:"model_id,omitempty"`
	Battery      string     `json:"battery,omitempty"`
	Firmware     string     `json:"firmware,omitempty"`
	Timezone     string     `json:"timezone,omitempty"`
	FirstSession *time.Time `json:"first_session,omitempty"`
	LastSession  *time.Time `json:"last_session,omitempty"`
}

// seriesRow is one run of samples (an ECG signal, the heart rate of a day), laid out like
// measurementRow: what identifies and orders it is plain (N is the number of samples), the samples
// are in Data (see seriesValues).
type seriesRow struct {
	bun.BaseModel `bun:"table:series"`

	ID         int64     `bun:"id,pk,autoincrement"`
	UserID     int64     `bun:"user_id"`
	Source     string    `bun:"source"`
	Kind       string    `bun:"kind"`
	ExternalID string    `bun:"external_id"`
	MeasuredAt time.Time `bun:"measured_at"`
	N          int       `bun:"n"`
	CreatedAt  time.Time `bun:"created_at"`
	RowUID     string    `bun:"row_uid"`
	Data       string    `bun:"data"`

	Vals seriesValues `bun:"-"` // what Data holds, while a row is being written
}

// seriesValues is the document in seriesRow.Data.
type seriesValues struct {
	SamplingHz   float64              `json:"sampling_hz,omitempty"`
	WearPosition *int                 `json:"wear_position,omitempty"`
	Channel      int                  `json:"channel,omitempty"`
	Device       *models.DeviceRef    `json:"device,omitempty"`
	Values       map[string]float64   `json:"values,omitempty"`
	Samples      []float64            `json:"samples,omitempty"`
	Points       []models.SeriesPoint `json:"points,omitempty"`
}

// dexaRow is one DEXA scan, laid out like scaleRow.
type dexaRow struct {
	bun.BaseModel `bun:"table:dexa_scans"`

	ID         int64     `bun:"id,pk,autoincrement"`
	UserID     int64     `bun:"user_id"`
	MeasuredAt time.Time `bun:"measured_at"`
	CreatedAt  time.Time `bun:"created_at"`
	RowUID     string    `bun:"row_uid"`
	Data       string    `bun:"data"`

	Vals dexaValues `bun:"-"`
}

// dexaValues is the document in dexaRow.Data.
type dexaValues struct {
	TakenAt           *time.Time `json:"taken_at,omitempty"`
	Facility          string     `json:"facility,omitempty"`
	Scanner           string     `json:"scanner,omitempty"`
	Fasted            *bool      `json:"fasted,omitempty"`
	LoadedLastDay     *bool      `json:"loaded_last_day,omitempty"`
	Phase             string     `json:"phase,omitempty"`
	WeightKg          *float64   `json:"weight_kg,omitempty"`
	FatRatioPct       *float64   `json:"fat_ratio_pct,omitempty"`
	FatMassKg         *float64   `json:"fat_mass_kg,omitempty"`
	FatFreeMassKg     *float64   `json:"fat_free_mass_kg,omitempty"`
	LeanMassKg        *float64   `json:"lean_mass_kg,omitempty"`
	BoneMassKg        *float64   `json:"bone_mass_kg,omitempty"`
	VisceralFatMassKg *float64   `json:"visceral_fat_mass_kg,omitempty"`
	BMDGCm2           *float64   `json:"bmd_g_cm2,omitempty"`
	TScore            *float64   `json:"t_score,omitempty"`
	ZScore            *float64   `json:"z_score,omitempty"`
	AndroidFatPct     *float64   `json:"android_fat_pct,omitempty"`
	GynoidFatPct      *float64   `json:"gynoid_fat_pct,omitempty"`
	AndroidFatMassKg  *float64   `json:"android_fat_mass_kg,omitempty"`
	GynoidFatMassKg   *float64   `json:"gynoid_fat_mass_kg,omitempty"`
	Notes             string     `json:"notes,omitempty"`
}

type integrationRow struct {
	bun.BaseModel `bun:"table:user_integrations"`

	UserID    int64     `bun:"user_id,pk"`
	Provider  string    `bun:"provider,pk"`
	Data      string    `bun:"data"`
	UpdatedAt time.Time `bun:"updated_at"`
}
