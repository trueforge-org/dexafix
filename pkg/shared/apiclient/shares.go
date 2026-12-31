package apiclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
)

// Shares: health metrics an account lets somebody else read, named by their e-mail address
// (docs/developer/42-sharing-design.md). The backend decides who may see what and answers only with
// what is shared.

// HeaderShareToken carries the token of a share's link, which must not be in a URL of the internal API.
const HeaderShareToken = "X-Dexafix-Share-Token" // #nosec G101 -- the name of a header

// The states of a share as its owner sees it: those of models.Share, and two that follow from time.
const (
	ShareExpired = "expired"
	ShareEnded   = "ended"
)

// Share is one share as its owner sees it.
type Share struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
	State string `json:"state"`
	// Recipient is the name of the account that accepted it.
	Recipient string     `json:"recipient,omitempty"`
	Metrics   []string   `json:"metrics"` // keys of models.ShareMetrics
	Since     *time.Time `json:"since,omitempty"`
	EndsAt    *time.Time `json:"ends_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	ViewedAt  *time.Time `json:"viewed_at,omitempty"`
}

// SharesPage is the Shares section of the settings.
type SharesPage struct {
	Shares []Share `json:"shares"`
	// CanShare is false when the server cannot send e-mail: nothing new can be shared then.
	CanShare bool `json:"can_share"`
}

// ShareForm is what an owner chooses. The dates are YYYY-MM-DD in the owner's time zone; empty is no
// limit. EndsOn is the last day the share works.
type ShareForm struct {
	Email   string   `json:"email,omitempty"` // only for a new share
	Metrics []string `json:"metrics"`
	Since   string   `json:"since"`
	EndsOn  string   `json:"ends_on"`
}

// ReceivedShare is a share as its recipient sees it.
type ReceivedShare struct {
	ID        int64      `json:"id"`
	Owner     string     `json:"owner"` // the name
	State     string     `json:"state"` // models.SharePending or models.ShareActive
	Metrics   []string   `json:"metrics"`
	Since     *time.Time `json:"since,omitempty"`
	EndsAt    *time.Time `json:"ends_at,omitempty"`
	ExpiresAt time.Time  `json:"expires_at"`
}

// FriendsPage is what others share with the person.
type FriendsPage struct {
	Pending []ReceivedShare `json:"pending"`
	Active  []ReceivedShare `json:"active"`
	// Unverified says that the address must be confirmed before a share can be accepted.
	Unverified bool `json:"unverified,omitempty"`
}

// FriendScan is a DEXA scan without notes and without how and where it was made.
type FriendScan struct {
	Date              time.Time `json:"date"`
	WeightKg          *float64  `json:"weight_kg,omitempty"`
	FatRatioPct       *float64  `json:"fat_ratio_pct,omitempty"`
	FatMassKg         *float64  `json:"fat_mass_kg,omitempty"`
	FatFreeMassKg     *float64  `json:"fat_free_mass_kg,omitempty"`
	LeanMassKg        *float64  `json:"lean_mass_kg,omitempty"`
	BoneMassKg        *float64  `json:"bone_mass_kg,omitempty"`
	VisceralFatMassKg *float64  `json:"visceral_fat_mass_kg,omitempty"`
	BMDGCm2           *float64  `json:"bmd_g_cm2,omitempty"`
	TScore            *float64  `json:"t_score,omitempty"`
	ZScore            *float64  `json:"z_score,omitempty"`
	AndroidFatPct     *float64  `json:"android_fat_pct,omitempty"`
	GynoidFatPct      *float64  `json:"gynoid_fat_pct,omitempty"`
}

// FriendMeasurement is one measurement of a section: its time and the shared values.
type FriendMeasurement struct {
	At     time.Time          `json:"at"`
	Values map[string]float64 `json:"values"`
}

// FriendECG is one recording. A list leaves out the samples.
type FriendECG struct {
	ID         int64              `json:"id"`
	At         time.Time          `json:"at"`
	Channel    int                `json:"channel,omitempty"`
	N          int                `json:"n"`
	SamplingHz float64            `json:"sampling_hz,omitempty"`
	Values     map[string]float64 `json:"values,omitempty"`
	Samples    []float64          `json:"samples,omitempty"`
}

// FriendData is everything one share shows, holding only what is shared and nothing from before the
// first shared day. Times are to be shown in Timezone, which is the owner's.
type FriendData struct {
	Share    ReceivedShare `json:"share"`
	Timezone string        `json:"timezone"`
	// Days are the daily estimates, newest first. A value has V, Origin and SD only.
	Days  []estimate.DayEstimate `json:"days,omitempty"`
	Scans []FriendScan           `json:"scans,omitempty"` // newest first
	// Sections are the newest measurements (at most FriendRows) of each shared section, by its key.
	Sections map[string][]FriendMeasurement `json:"sections,omitempty"`
	// Points are the values of every shared section for the charts, oldest first.
	Points []ChartPoint `json:"points,omitempty"`
	ECGs   []FriendECG  `json:"ecgs,omitempty"` // newest first, at most FriendRows
	// HeartDay is the newest day with a heart rate series.
	HeartDay []models.SeriesPoint `json:"heart_day,omitempty"`
	// Nights are those of the requested window, newest first, without the name of the device.
	Nights []SleepNightSummary `json:"nights,omitempty"`
	// Down says that a part could not be read now.
	Down bool `json:"down,omitempty"`
}

// FriendRows is how many rows of a table a friend's page shows.
const FriendRows = 50

// The answers to a share.
const (
	ShareAccept  = "accept"
	ShareDecline = "decline"
)

// ShareInvite is what the page of a link shows.
type ShareInvite struct {
	Owner   string   `json:"owner"`
	Email   string   `json:"email"` // the address it was sent to
	Metrics []string `json:"metrics"`
	// SignedIn says that somebody is signed in, Match that it is the account with that address (UserID).
	SignedIn bool  `json:"signed_in"`
	Match    bool  `json:"match"`
	UserID   int64 `json:"user_id,omitempty"`
	// CanSignUp says that an account can be made now for the address.
	CanSignUp bool `json:"can_sign_up"`
}

func sharePath(userID, id int64, tail string) string {
	return userPath(userID, "/shares/"+strconv.FormatInt(id, 10)+tail)
}

func friendPath(userID, id int64, tail string) string {
	return userPath(userID, "/friends/"+strconv.FormatInt(id, 10)+tail)
}

// Shares returns what the user shares.
func (c *Client) Shares(ctx context.Context, userID int64) (SharesPage, error) {
	var p SharesPage
	err := c.Get(ctx, userPath(userID, "/shares"), &p)
	return p, err
}

// CreateShare shares with an address and sends the e-mail. The answer is the same whether or not the
// address has an account.
func (c *Client) CreateShare(ctx context.Context, userID int64, f ShareForm) error {
	return c.Post(ctx, userPath(userID, "/shares"), f, nil)
}

// UpdateShare changes what a share holds; the address stays.
func (c *Client) UpdateShare(ctx context.Context, userID, id int64, f ShareForm) error {
	return c.Post(ctx, sharePath(userID, id, ""), f, nil)
}

// ResendShare sends the e-mail of a pending share again, with a new link and 30 more days.
func (c *Client) ResendShare(ctx context.Context, userID, id int64) error {
	return c.Post(ctx, sharePath(userID, id, "/resend"), nil, nil)
}

// RevokeShare ends a share.
func (c *Client) RevokeShare(ctx context.Context, userID, id int64) error {
	return c.Delete(ctx, sharePath(userID, id, ""))
}

// Friends returns what others share with the user.
func (c *Client) Friends(ctx context.Context, userID int64) (FriendsPage, error) {
	var p FriendsPage
	err := c.Get(ctx, userPath(userID, "/friends"), &p)
	return p, err
}

// AnswerShare accepts or declines (ShareAccept, ShareDecline) a pending share.
func (c *Client) AnswerShare(ctx context.Context, userID, id int64, answer string) error {
	return c.Post(ctx, friendPath(userID, id, "/answer"), map[string]string{"answer": answer}, nil)
}

// LeaveShare removes an accepted share, by its recipient.
func (c *Client) LeaveShare(ctx context.Context, userID, id int64) error {
	return c.Delete(ctx, friendPath(userID, id, ""))
}

// Friend returns the data of a share for the last days (0: everything that is shared).
func (c *Client) Friend(ctx context.Context, userID, id int64, days int) (FriendData, error) {
	var d FriendData
	err := c.Get(ctx, friendPath(userID, id, "?days="+strconv.Itoa(days)), &d)
	return d, err
}

// FriendECG returns one recording of a share with its signal.
func (c *Client) FriendECG(ctx context.Context, userID, id, ecg int64) (FriendECG, error) {
	var x FriendECG
	err := c.Get(ctx, friendPath(userID, id, "/ecg/"+strconv.FormatInt(ecg, 10)), &x)
	return x, err
}

// ShareInvite reads the invitation of a link. For the account with its address it also proves the
// address. Without anybody signed in the backend remembers the link in a cookie, so that the next
// sign-in or sign-up ends on the Friends page. An unknown, answered or expired link is CodeNotFound.
func (c *Client) ShareInvite(ctx context.Context, token string) (ShareInvite, error) {
	var i ShareInvite
	err := c.shareToken(ctx, http.MethodGet, "/pages/share", token, &i)
	return i, err
}

// DeclineShareLink declines the share of a link, without an account.
func (c *Client) DeclineShareLink(ctx context.Context, token string) error {
	return c.shareToken(ctx, http.MethodPost, "/share/decline", token, nil)
}

func (c *Client) shareToken(ctx context.Context, method, path, token string, out any) error {
	resp, err := c.Raw(ctx, method, path, nil, http.Header{HeaderShareToken: {token}})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return errorFrom(resp)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("backend answer: %w", err)
	}
	return nil
}
