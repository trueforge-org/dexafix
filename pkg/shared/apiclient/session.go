package apiclient

import (
	"context"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// SessionCookie is the name of the cookie that holds the session. The browser sends it to the
// frontend, which passes it on to the backend (HeaderCookie).
const SessionCookie = "dexafix_session"

// SessionUser is the signed-in user as the frontend needs it. models.User leaves some fields out
// of its JSON form on purpose (they are not part of the public API), so the internal API carries
// them here.
type SessionUser struct {
	models.User
	HiddenColumns []string `json:"hidden_columns"`
	ChartFields   []string `json:"chart_fields"`
	HideSDChart   bool     `json:"hide_sd_chart"`
	HideSDTiles   bool     `json:"hide_sd_tiles"`
	// The user's switches for the estimates.
	WeightSmoothingOff bool   `json:"weight_smoothing_off"`
	DexaCalibrationOff bool   `json:"dexa_calibration_off"`
	WeightUnit         string `json:"weight_unit"`
	HeightUnit         string `json:"height_unit"`
	StrengthLevelAuto  bool   `json:"strength_level_auto"`
	StrengthLevelBulk  bool   `json:"strength_level_bulk"`
	DataVersion        int64  `json:"data_version"`
	// WithingsDetails is whether the verbose Withings details are allowed and switched on; the web
	// uses it to show the pages behind them.
	WithingsDetails bool `json:"withings_details"`
}

// NewSessionUser copies a user for the wire.
func NewSessionUser(u models.User) SessionUser {
	return SessionUser{User: u, HiddenColumns: u.HiddenColumns, ChartFields: u.ChartFields, StrengthLevelAuto: u.StrengthLevelAuto,
		HideSDChart: u.HideSDChart, HideSDTiles: u.HideSDTiles, StrengthLevelBulk: u.StrengthLevelBulk, DataVersion: u.DataVersion,
		WeightUnit: u.WeightUnit, HeightUnit: u.HeightUnit,
		WeightSmoothingOff: u.WeightSmoothingOff, DexaCalibrationOff: u.DexaCalibrationOff,
		WithingsDetails: u.WithingsVerboseAllowed && u.WithingsVerbose}
}

// Model returns the user with every field filled in again.
func (s SessionUser) Model() models.User {
	u := s.User
	u.HiddenColumns, u.ChartFields, u.StrengthLevelAuto, u.StrengthLevelBulk, u.DataVersion =
		s.HiddenColumns, s.ChartFields, s.StrengthLevelAuto, s.StrengthLevelBulk, s.DataVersion
	u.HideSDChart, u.HideSDTiles = s.HideSDChart, s.HideSDTiles
	u.WeightUnit, u.HeightUnit = s.WeightUnit, s.HeightUnit
	u.WeightSmoothingOff, u.DexaCalibrationOff = s.WeightSmoothingOff, s.DexaCalibrationOff
	u.WithingsVerboseAllowed, u.WithingsVerbose = s.WithingsDetails, s.WithingsDetails
	return u
}

// Session returns the user behind the visitor's session cookie, or nil if nobody is signed in.
func (c *Client) Session(ctx context.Context) (*models.User, error) {
	var su SessionUser
	err := c.Get(ctx, "/session", &su)
	if IsCode(err, CodeUnauthorized) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u := su.Model()
	return &u, nil
}
