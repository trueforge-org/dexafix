package apiclient

import (
	"context"
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
)

// WithingsModelUser is the Withings model of one user: the monthly table, the eras and the fit of
// their own readings.
type WithingsModelUser struct {
	Username string                 `json:"username"`
	Model    estimate.WithingsModel `json:"model"`
}

// WithingsModelPage is the administrator's Withings model page: how Withings turns its measurements
// into body composition, month by month, fitted for each user on their own readings. Users are never
// pooled: the formulas depend on settings the API does not show (athlete mode above all). Only users
// who have the Withings details allowed and switched on are in it. DEXA scans play no part in it.
type WithingsModelPage struct {
	Fitted     bool                `json:"fitted"`                // false until the first fit has run
	ComputedAt string              `json:"computed_at,omitempty"` // when it ran, in UTC
	Users      []WithingsModelUser `json:"users"`
}

// AdminWithingsModel returns the latest fit.
func (c *Client) AdminWithingsModel(ctx context.Context) (*WithingsModelPage, error) {
	var p WithingsModelPage
	if err := c.Get(ctx, "/admin/withings-model", &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// AdminRefitWithingsModel fits the model again now.
func (c *Client) AdminRefitWithingsModel(ctx context.Context) (AdminResult, error) {
	return c.adminDo(ctx, http.MethodPost, "/admin/withings-model/refit", nil)
}

// WithingsVersionsPage is the hidden research page: the algorithm versions seen in the Withings
// measurements of all users, summed per model of device.
type WithingsVersionsPage struct {
	Devices []models.DeviceVersions `json:"devices"`
}

// AdminWithingsVersions returns the versions per model of device.
func (c *Client) AdminWithingsVersions(ctx context.Context) (*WithingsVersionsPage, error) {
	var p WithingsVersionsPage
	if err := c.Get(ctx, "/admin/withings-versions", &p); err != nil {
		return nil, err
	}
	return &p, nil
}
