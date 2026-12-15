package withings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
)

const (
	defaultAPIBase  = "https://wbsapi.withings.net"
	defaultAuthBase = "https://account.withings.com"
)

// Config holds what only a test changes; the application's credentials come with every job.
type Config struct {
	// APIBase overrides the Withings API address (used by tests).
	APIBase string
}

// tokens is what the backend keeps per user (user_integrations, provider "withings"). The format
// is part of stored data: do not rename the fields.
type tokens struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	UserID       string    `json:"withings_userid,omitempty"`
}

type envelope struct {
	Status int             `json:"status"`
	Error  string          `json:"error"`
	Body   json.RawMessage `json:"body"`
}

type tokenBody struct {
	UserID       json.Number `json:"userid"`
	AccessToken  string      `json:"access_token"`
	RefreshToken string      `json:"refresh_token"`
	ExpiresIn    int64       `json:"expires_in"`
}

type measure struct {
	Value int64 `json:"value"`
	Type  int   `json:"type"`
	Unit  int   `json:"unit"`
	// Position is the body segment of a segmental value (types 173-175).
	Position *int `json:"position,omitempty"`
}

type measureGroup struct {
	GrpID    int64     `json:"grpid"`
	Attrib   int       `json:"attrib"`
	Date     int64     `json:"date"`
	Category int       `json:"category"`
	Measures []measure `json:"measures"`
	// Raw is the group as Withings sent it, every field included. It is left out when it is larger
	// than models.MaxMeasurementRaw. Set by UnmarshalJSON.
	Raw json.RawMessage `json:"-"`
	// Info is the device, time zone and the per-value metadata of the group, read from all of it
	// (also when Raw was left out). Set by UnmarshalJSON; empty when the group cannot be read so.
	Info models.WithingsGroupInfo `json:"-"`
}

// UnmarshalJSON reads a group and keeps its raw form for the measurement that is stored with it.
func (g *measureGroup) UnmarshalJSON(b []byte) error {
	type plain measureGroup // no methods, so no recursion
	if err := json.Unmarshal(b, (*plain)(g)); err != nil {
		return err
	}
	g.Raw = rawGroup(b)
	// The metadata is only extra: a group whose device or settings are of a shape we do not know
	// still gives its values.
	g.Info, _ = models.ParseWithingsGroup(b)
	return nil
}

// rawGroup returns the group exactly as Withings sent it, every field and every measure included
// (the undocumented ones too, such as algo, fm and appliver), compacted; nil when it is larger than
// models.MaxMeasurementRaw. b has been read into a measureGroup before, so it is valid JSON.
func rawGroup(b []byte) json.RawMessage {
	var out bytes.Buffer
	_ = json.Compact(&out, b)
	if out.Len() > models.MaxMeasurementRaw {
		return nil
	}
	return out.Bytes()
}

type measBody struct {
	Groups []measureGroup `json:"measuregrps"`
	More   int            `json:"more"`
	Offset int            `json:"offset"`
}

func (c Config) apiBase() string { return strings.TrimRight(orDefault(c.APIBase, defaultAPIBase), "/") }

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// Retry settings for read-only calls: a transport error, an HTTP 5xx or 429, or the Withings
// "too many requests" status is tried again after a growing pause. Tests shorten the pause.
var (
	maxAttempts  = 3
	backoffBase  = 500 * time.Millisecond
	errRetryable = errors.New("retryable")
)

// withingsTooManyRequests is the status Withings returns when an application sends too many
// requests; 100-series and 5xx statuses are temporary failures on their side as well.
const withingsTooManyRequests = 601

// retryBackoff returns the pause before retry number attempt+1: exponential, with jitter.
func retryBackoff(attempt int) time.Duration {
	d := backoffBase << attempt
	return d/2 + time.Duration(rand.Int64N(int64(d/2)+1))
}

// callRetry is call for requests that are safe to repeat (reading measurements). Token requests
// are not: a refresh token is single use.
func (w *Worker) callRetry(ctx context.Context, path, bearer string, form url.Values, out any) error {
	var err error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err = w.call(ctx, path, bearer, form, out); err == nil || !errors.Is(err, errRetryable) {
			return err
		}
		if attempt == maxAttempts-1 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(retryBackoff(attempt)):
		}
	}
	return err
}

// call POSTs a form to the Withings API and decodes the "body" of a status-0 response into out.
func (w *Worker) call(ctx context.Context, path, bearer string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.cfg.apiBase()+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := w.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("withings request: %w", err)
		}
		return fmt.Errorf("withings request: %w: %w", errRetryable, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("withings response: %w", err)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
			return fmt.Errorf("withings response (HTTP %d): %w", resp.StatusCode, errRetryable)
		}
		return fmt.Errorf("withings response (HTTP %d): not JSON", resp.StatusCode)
	}
	if env.Status != 0 {
		err := fmt.Errorf("withings api status %d: %s", env.Status, env.Error)
		if env.Status == withingsTooManyRequests || resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
			err = fmt.Errorf("%w: %w", errRetryable, err)
		}
		return err
	}
	return json.Unmarshal(env.Body, out)
}

// requestToken exchanges an authorisation code or refresh token for a new token set.
func (w *Worker) requestToken(ctx context.Context, app workerapi.OAuthApp, form url.Values) (tokens, error) {
	form.Set("action", "requesttoken")
	form.Set("client_id", app.ClientID)
	form.Set("client_secret", app.ClientSecret)
	var b tokenBody
	if err := w.call(ctx, "/v2/oauth2", "", form, &b); err != nil {
		return tokens{}, err
	}
	if b.AccessToken == "" || b.RefreshToken == "" {
		return tokens{}, fmt.Errorf("withings token response is missing tokens")
	}
	return tokens{
		AccessToken:  b.AccessToken,
		RefreshToken: b.RefreshToken,
		ExpiresAt:    w.now().Add(time.Duration(b.ExpiresIn) * time.Second).UTC(),
		UserID:       b.UserID.String(),
	}, nil
}

// maxMeasureGroups is the most measurement groups one import collects; the backend refuses a result
// with more readings than this anyway.
const maxMeasureGroups = 200000

// getMeas fetches all real measurement groups (category 1) in [start, end]; zero times are open ends.
// It asks for no particular types, so Withings returns every single-value measure it has, including
// types this code has no name for (see models.UnknownTypeKey).
func (w *Worker) getMeas(ctx context.Context, accessToken string, start, end time.Time) ([]measureGroup, error) {
	var all []measureGroup
	offset := 0
	for page := 0; page < 1000; page++ {
		form := url.Values{"action": {"getmeas"}, "category": {"1"}}
		if !start.IsZero() {
			form.Set("startdate", strconv.FormatInt(start.Unix(), 10))
		}
		if !end.IsZero() {
			form.Set("enddate", strconv.FormatInt(end.Unix(), 10))
		}
		if offset > 0 {
			form.Set("offset", strconv.Itoa(offset))
		}
		var b measBody
		if err := w.callRetry(ctx, "/measure", accessToken, form, &b); err != nil {
			return nil, err
		}
		all = append(all, b.Groups...)
		if len(all) > maxMeasureGroups { // more than the backend takes in one result, and all of it in memory
			return nil, fmt.Errorf("withings getmeas: more than %d measurements; import a shorter period", maxMeasureGroups)
		}
		if b.More == 0 {
			return all, nil
		}
		offset = b.Offset
	}
	return nil, fmt.Errorf("withings getmeas: too many pages")
}
