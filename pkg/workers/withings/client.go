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
	// Scope is what the user allowed, as Withings last said it. A connection made before the
	// activity scope was asked for lacks it (and one stored before the scope was kept has none).
	Scope string `json:"scope,omitempty"`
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
	Scope        string      `json:"scope"`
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
		Scope:        b.Scope,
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

// skinConductanceType is the type of the raw electrochemical skin conductance (ESC) of the Body Scan.
// getmeas without a type filter has never returned it, so it is asked for by itself.
const skinConductanceType = 229

// getSkinConductance fetches the groups that hold a skin conductance value in [start, end]. It is
// extra: a failure is the caller's to ignore.
func (w *Worker) getSkinConductance(ctx context.Context, accessToken string, start, end time.Time) ([]measureGroup, error) {
	var all []measureGroup
	offset := 0
	for page := 0; page < 100; page++ {
		form := url.Values{"action": {"getmeas"}, "category": {"1"}, "meastypes": {strconv.Itoa(skinConductanceType)}}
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
		if b.More == 0 || len(all) > maxMeasureGroups {
			return all, nil
		}
		offset = b.Offset
	}
	return all, nil
}

// mergeGroups adds the groups of extra to groups: a group both have gets the measures and metadata
// of the extra one it lacks (its raw form stays the first one's); a group only extra has is added.
func mergeGroups(groups, extra []measureGroup) []measureGroup {
	at := make(map[int64]int, len(groups))
	for i, g := range groups {
		at[g.GrpID] = i
	}
	for _, e := range extra {
		i, ok := at[e.GrpID]
		if !ok {
			at[e.GrpID] = len(groups)
			groups = append(groups, e)
			continue
		}
		g := &groups[i]
		for _, m := range e.Measures {
			if !hasMeasure(g.Measures, m) {
				g.Measures = append(g.Measures, m)
			}
		}
		for k, v := range e.Info.Meta {
			if g.Info.Meta == nil {
				g.Info.Meta = map[string]models.ValueMeta{}
			}
			if _, has := g.Info.Meta[k]; !has {
				g.Info.Meta[k] = v
			}
		}
	}
	return groups
}

func hasMeasure(ms []measure, m measure) bool {
	for _, x := range ms {
		if x.Type == m.Type && (x.Position == nil) == (m.Position == nil) && (x.Position == nil || *x.Position == *m.Position) {
			return true
		}
	}
	return false
}

// deviceBody is the answer of getdevice.
type deviceBody struct {
	Devices []struct {
		Type         string `json:"type"`
		Model        string `json:"model"`
		ModelID      *int   `json:"model_id"`
		Battery      string `json:"battery"`
		DeviceID     string `json:"deviceid"`
		Hash         string `json:"hash_deviceid"`
		Timezone     string `json:"timezone"`
		Firmware     string `json:"fw"`
		FirstSession int64  `json:"first_session_date"`
		LastSession  int64  `json:"last_session_date"`
	} `json:"devices"`
}

// getDevices lists the devices linked to the account. The scope user.info is needed; a connection
// made before that scope was asked for is refused, which the caller ignores.
func (w *Worker) getDevices(ctx context.Context, accessToken string) ([]models.Device, error) {
	var b deviceBody
	if err := w.callRetry(ctx, "/v2/user", accessToken, url.Values{"action": {"getdevice"}}, &b); err != nil {
		return nil, err
	}
	out := make([]models.Device, 0, len(b.Devices))
	for _, d := range b.Devices {
		id := d.Hash
		if id == "" {
			id = d.DeviceID
		}
		if id == "" {
			continue
		}
		dev := models.Device{Source: Provider, ExternalID: id, Type: d.Type, Model: d.Model, ModelID: d.ModelID,
			Battery: d.Battery, Firmware: d.Firmware, Timezone: d.Timezone}
		if d.FirstSession > 0 {
			t := time.Unix(d.FirstSession, 0).UTC()
			dev.FirstSession = &t
		}
		if d.LastSession > 0 {
			t := time.Unix(d.LastSession, 0).UTC()
			dev.LastSession = &t
		}
		out = append(out, dev)
	}
	return out, nil
}
