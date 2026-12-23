package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Guest and child profiles of a household (design section 24.13): people who cannot sign in. Only the
// household's owners may call these.

// ProfileHeightRefused is the message for a profile height outside the limits, in cm. The pages say
// it in feet to an owner who types in feet.
const ProfileHeightRefused = "Height must be between 50 and 280 cm."

// HouseholdProfileForm is what an owner enters about a profile. Height, birth date and sex may be
// empty; a scale is told about the person only once all three and a weight are known.
type HouseholdProfileForm struct {
	Name      string `json:"name"`
	HeightCm  string `json:"height_cm"`
	BirthDate string `json:"birth_date"` // YYYY-MM-DD
	Sex       string `json:"sex"`
}

// HouseholdProfileReading is one reading of a profile.
type HouseholdProfileReading struct {
	ID          int64     `json:"id"`
	MeasuredAt  time.Time `json:"measured_at"`
	WeightKg    *float64  `json:"weight_kg,omitempty"`
	FatRatioPct *float64  `json:"fat_ratio_pct,omitempty"`
}

// HouseholdProfileView is a profile with a page of its readings, newest first; Next asks for the
// older ones.
type HouseholdProfileView struct {
	HouseholdID int64                     `json:"household_id"`
	Household   string                    `json:"household"`
	UserID      int64                     `json:"user_id"`
	Name        string                    `json:"name"`
	HeightCm    *float64                  `json:"height_cm,omitempty"`
	BirthDate   string                    `json:"birth_date,omitempty"`
	Sex         string                    `json:"sex,omitempty"`
	Readings    []HouseholdProfileReading `json:"readings"`
	Next        string                    `json:"next,omitempty"`
}

func profilePath(userID, householdID, profileID int64, tail string) string {
	return householdPath(userID, householdID, "/profiles/"+strconv.FormatInt(profileID, 10)+tail)
}

// CreateProfile adds a profile to a household.
func (c *Client) CreateProfile(ctx context.Context, userID, householdID int64, f HouseholdProfileForm) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodPost, householdPath(userID, householdID, "/profiles"), f)
}

// Profile is a profile with its readings. before is the Next of the page before, or empty.
func (c *Client) Profile(ctx context.Context, userID, householdID, profileID int64, before string) (HouseholdProfileView, error) {
	var out HouseholdProfileView
	tail := ""
	if before != "" {
		tail = "?" + url.Values{"before": {before}}.Encode()
	}
	err := c.Get(ctx, profilePath(userID, householdID, profileID, tail), &out)
	return out, err
}

// UpdateProfile changes a profile.
func (c *Client) UpdateProfile(ctx context.Context, userID, householdID, profileID int64, f HouseholdProfileForm) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodPost, profilePath(userID, householdID, profileID, ""), f)
}

// DeleteProfile removes a profile and its readings (with step-up).
func (c *Client) DeleteProfile(ctx context.Context, userID, householdID, profileID int64, current string) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodDelete, profilePath(userID, householdID, profileID, ""), PasswordForm{Current: current})
}

// DeleteProfileReading removes one reading of a profile.
func (c *Client) DeleteProfileReading(ctx context.Context, userID, householdID, profileID, readingID int64) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodDelete, profilePath(userID, householdID, profileID, "/readings/"+strconv.FormatInt(readingID, 10)), nil)
}
