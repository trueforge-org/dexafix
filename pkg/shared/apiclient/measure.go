package apiclient

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// ScalePage is one page of a user's scale readings, newest first.
type ScalePage struct {
	Readings []models.ScaleReading `json:"readings"`
	// Next is the cursor of the next (older) page; empty on the last page.
	Next string `json:"next,omitempty"`
}

func userPath(id int64, rest string) string { return "/users/" + strconv.FormatInt(id, 10) + rest }

// ScalePage returns the page of readings before the cursor (empty: the newest).
func (c *Client) ScalePage(ctx context.Context, userID int64, before string) (ScalePage, error) {
	var p ScalePage
	path := userPath(userID, "/pages/scale")
	if before != "" {
		path += "?before=" + url.QueryEscape(before)
	}
	err := c.Get(ctx, path, &p)
	return p, err
}

// CreateScaleReading stores a manual reading. The backend checks the values again.
func (c *Client) CreateScaleReading(ctx context.Context, userID int64, rd models.ScaleReading) error {
	return c.Post(ctx, userPath(userID, "/scale"), rd, nil)
}

func (c *Client) DeleteScaleReading(ctx context.Context, userID, id int64) error {
	return c.Delete(ctx, userPath(userID, "/scale/"+strconv.FormatInt(id, 10)))
}

// MeasurementPage is one page of a user's measurements of one kind, newest first.
type MeasurementPage struct {
	Measurements []models.Measurement `json:"measurements"`
	// Devices are the devices a source reported, on the first page of the Withings details only.
	Devices []models.Device `json:"devices,omitempty"`
	// Versions are the algorithm versions and the firmware guess of each device, on the first page.
	Versions []models.DeviceVersions `json:"versions,omitempty"`
	// Next is the cursor of the next (older) page; empty on the last page.
	Next string `json:"next,omitempty"`
}

// MeasurementPage returns the page of measurements of a kind (models.KindBloodPressure or
// models.KindTemperature) before the cursor (empty: the newest).
func (c *Client) MeasurementPage(ctx context.Context, userID int64, kind, before string) (MeasurementPage, error) {
	var p MeasurementPage
	path := userPath(userID, "/pages/measurements/"+url.PathEscape(kind))
	if before != "" {
		path += "?before=" + url.QueryEscape(before)
	}
	err := c.Get(ctx, path, &p)
	return p, err
}

// SectionPage returns the page of measurements that have a value of a section (a key of
// models.MeasurementSections), of any kind, before the cursor (empty: the newest).
func (c *Client) SectionPage(ctx context.Context, userID int64, section, before string) (MeasurementPage, error) {
	var p MeasurementPage
	path := userPath(userID, "/pages/sections/"+url.PathEscape(section))
	if before != "" {
		path += "?before=" + url.QueryEscape(before)
	}
	err := c.Get(ctx, path, &p)
	return p, err
}

// ChartPoint is one value of one key at one time, for the charts of the Heart and General pages.
type ChartPoint struct {
	T   time.Time `json:"t"`
	Key string    `json:"key"`
	V   float64   `json:"v"`
}

// MeasurementPoints returns the values of every key of the given sections (keys of
// models.MeasurementSections), of any kind, oldest first. When there are very many it holds the
// newest.
func (c *Client) MeasurementPoints(ctx context.Context, userID int64, sections []string) ([]ChartPoint, error) {
	var out struct {
		Points []ChartPoint `json:"points"`
	}
	err := c.Get(ctx, userPath(userID, "/pages/points?sections="+url.QueryEscape(strings.Join(sections, ","))), &out)
	return out.Points, err
}

func (c *Client) DeleteMeasurement(ctx context.Context, userID, id int64) error {
	return c.Delete(ctx, userPath(userID, "/measurements/"+strconv.FormatInt(id, 10)))
}

// DexaScans returns all of a user's scans.
func (c *Client) DexaScans(ctx context.Context, userID int64) ([]models.DexaScan, error) {
	var scans []models.DexaScan
	err := c.Get(ctx, userPath(userID, "/pages/dexa"), &scans)
	return scans, err
}

func (c *Client) CreateDexaScan(ctx context.Context, userID int64, sc models.DexaScan) error {
	return c.Post(ctx, userPath(userID, "/dexa"), sc, nil)
}

func (c *Client) DeleteDexaScan(ctx context.Context, userID, id int64) error {
	return c.Delete(ctx, userPath(userID, "/dexa/"+strconv.FormatInt(id, 10)))
}
