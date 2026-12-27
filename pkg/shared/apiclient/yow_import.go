package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// The import of a YourOwnWeigh backup into the members of a household. The backend decides who may
// and into whom.

// The largest file, and the largest form that confirms an import (the previewed data, compressed).
const (
	MaxImportFile = 10 << 20
	MaxImportForm = 14 << 20
)

// ImportPerson is a person of the backup, with what of theirs can be imported.
type ImportPerson struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
	// Weighins are the groups with a weight, Others those without, Left those that are not imported.
	Weighins int        `json:"weigh_ins"`
	Others   int        `json:"others"`
	Left     int        `json:"left"`
	From     *time.Time `json:"from,omitempty"`
	To       *time.Time `json:"to,omitempty"`
}

// ImportTarget is someone a person of the backup can be imported into.
type ImportTarget struct {
	UserID int64  `json:"user_id"`
	Name   string `json:"name"`
}

// ImportPreview is what a backup holds. Nothing is stored yet.
type ImportPreview struct {
	// Data is what the confirmation sends back: the readings of the backup without its secrets.
	Data    string         `json:"data"`
	People  []ImportPerson `json:"people"`
	Targets []ImportTarget `json:"targets"`
	// Nobody counts the readings that YOW gave to nobody.
	Nobody int `json:"nobody"`
}

// ImportConfirm imports a previewed backup. People maps a person of the backup to a user of the
// household; who is not in it is skipped. Current is the password.
type ImportConfirm struct {
	Data    string          `json:"data"`
	People  map[int64]int64 `json:"people"`
	Current string          `json:"current,omitempty"`
}

// HouseholdImportPreview reads a backup (owners).
func (c *Client) HouseholdImportPreview(ctx context.Context, userID, householdID int64, file []byte) (ImportPreview, error) {
	var out ImportPreview
	resp, err := c.Raw(ctx, http.MethodPost, householdPath(userID, householdID, "/import/preview"), bytes.NewReader(file),
		http.Header{"Content-Type": {"application/octet-stream"}})
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return out, errorFrom(resp)
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return out, fmt.Errorf("backend answer: %w", err)
	}
	return out, nil
}

// HouseholdImport imports a previewed backup (owners, with step-up).
func (c *Client) HouseholdImport(ctx context.Context, userID, householdID int64, in ImportConfirm) (DeviceResult, error) {
	return c.householdDo(ctx, http.MethodPost, householdPath(userID, householdID, "/import"), in)
}
