package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Withings: a source of scale readings that users connect to by OAuth. The worker (pkg/workers/
// withings) talks to Withings; this is what the backend does around it: it holds the application's
// credentials (Admin settings) and each user's tokens, hands them to a worker only inside a lease,
// and stores what comes back by the rules in reconcile.go.

const (
	providerWithings = workerapi.ProviderWithings

	settingWithingsClientID = "withings.client_id"
	settingWithingsSecret   = "withings.client_secret"
	settingWithingsRedirect = "withings.redirect_url"

	// maxImportReadings bounds what one import result may hold.
	maxImportReadings = 200000
	// maxImportDevices bounds the devices of one import result: a person has a handful.
	maxImportDevices = 100
	// maxImportSeries bounds the series of one import result: the ECG signals of one run and the heart rate of the days it covers.
	maxImportSeries = 2000
	// scheduledImportWindow is how far back an automatic import looks: the last two days, so a daily
	// run stays light for Withings and for us.
	scheduledImportWindow = 48 * time.Hour
	// scheduledImportHours is how often the automatic import runs by default; an administrator can
	// change it on the workers page.
	scheduledImportHours = 24

	// The options of the import kind. The worker reads them by these names (withings.Option*).
	optionWithingsRequestDelay  = "request_delay_ms"
	optionWithingsMaxECG        = "max_ecg_signals"
	optionWithingsIntradayDays  = "intraday_days"
	defaultWithingsRequestDelay = 300 * time.Millisecond
	defaultWithingsMaxECG       = 100
	defaultWithingsIntradayDays = 90
)

var (
	kindWithingsConnect = workerapi.Kind(providerWithings, workerapi.ActionConnect)
	kindWithingsImport  = workerapi.Kind(providerWithings, workerapi.ActionImport)

	// withingsAuthBase is where users are sent to grant access; tests point it elsewhere.
	withingsAuthBase = "https://account.withings.com"
)

// importPayload is the parameters of an import job, kept with the job (the credentials are not: they
// are read when the job is leased).
type importPayload struct {
	Since time.Time `json:"since,omitempty"`
	Day   string    `json:"day,omitempty"` // YYYY-MM-DD
}

// connectPayload is the parameters of a connect job: the one-time code from the provider.
type connectPayload struct {
	Code string `json:"code"`
}

// withingsApp reads the application's credentials, as an administrator saved them, now: a change
// reaches every backend and every worker at once because nothing keeps a copy.
func (s *Backend) withingsApp(ctx context.Context) (app workerapi.OAuthApp, configured bool, err error) {
	for _, f := range []struct {
		name string
		dst  *string
	}{{settingWithingsClientID, &app.ClientID}, {settingWithingsSecret, &app.ClientSecret}, {settingWithingsRedirect, &app.RedirectURL}} {
		if *f.dst, err = s.settingOrEmpty(ctx, f.name); err != nil {
			return app, false, err
		}
	}
	return app, app.ClientID != "" && app.ClientSecret != "" && app.RedirectURL != "", nil
}

func withingsProvider() workerProvider {
	return workerProvider{
		Name: providerWithings, Label: "Withings", Integration: providerWithings,
		OAuth: &oauthSpec{
			Configured: func(ctx context.Context, s *Backend) (bool, error) {
				_, ok, err := s.withingsApp(ctx)
				return ok, err
			},
			AuthURL: func(ctx context.Context, s *Backend, state string) (string, error) {
				app, _, err := s.withingsApp(ctx)
				if err != nil {
					return "", err
				}
				q := url.Values{
					"response_type": {"code"},
					"client_id":     {app.ClientID},
					"redirect_uri":  {app.RedirectURL},
					"scope":         {"user.metrics,user.info,user.activity"}, // user.info lists the devices, user.activity the daily heart rate, sleep and heart rate through the day
					"state":         {state},
				}
				return withingsAuthBase + "/oauth2_user/authorize2?" + q.Encode(), nil
			},
		},
		Kinds: []kindSpec{
			{
				Kind: kindWithingsConnect, Label: "Withings connect",
				// The code Withings hands out is short-lived and works once, so a job that waits is useless.
				Defaults: kindDefaults{MaxRunning: 4, MaxAttempts: 2, RetryBase: 3 * time.Second, Timeout: time.Minute, PauseAfter: 0, Breaker: 0},
				Lease:    leaseWithingsConnect,
				Apply:    applyWithingsConnect,
				Credentials: func(ctx context.Context, s *Backend, j models.Job, data json.RawMessage) error {
					return s.storeWithingsTokens(ctx, j, data, true)
				},
			},
			{
				Kind: kindWithingsImport, Label: "Withings import",
				Defaults: kindDefaults{MaxRunning: 4, MaxAttempts: 3, RetryBase: time.Minute, Timeout: 5 * time.Minute, ScheduleHours: scheduledImportHours, PauseAfter: 5, Breaker: 10},
				Options: []optionField{
					{Name: optionWithingsRequestDelay, Label: "Pause between two Withings calls for heart data", Default: int(defaultWithingsRequestDelay / time.Millisecond), Min: 0, Max: 10000, Millis: true},
					{Name: optionWithingsMaxECG, Label: "ECG signals fetched per import", Default: defaultWithingsMaxECG, Min: 0, Max: 1000},
					{Name: optionWithingsIntradayDays, Label: "Days of heart rate through the day fetched per import", Default: defaultWithingsIntradayDays, Min: 0, Max: 3650},
				},
				ScheduleFor: scheduleWithingsImport,
				Lease:       leaseWithingsImport,
				Apply:       applyWithingsImport,
				Credentials: func(ctx context.Context, s *Backend, j models.Job, data json.RawMessage) error {
					return s.storeWithingsTokens(ctx, j, data, false)
				},
			},
		},
	}
}

// scheduleWithingsImport targets the users who are connected, whom an administrator allowed the
// daily sync and who switched it on.
func scheduleWithingsImport(ctx context.Context, s *Backend) ([]scheduleTarget, error) {
	ids, err := s.store.ListUsersWithIntegration(ctx, providerWithings)
	if err != nil {
		return nil, err
	}
	since := time.Now().UTC().Add(-scheduledImportWindow).Truncate(time.Hour)
	out := make([]scheduleTarget, 0, len(ids))
	for _, id := range ids {
		if u, err := s.store.GetUser(ctx, id); err == nil && u.WithingsAutoAllowed && u.WithingsAuto {
			out = append(out, scheduleTarget{UserID: id, Payload: importPayload{Since: since}})
		}
	}
	return out, nil
}

func leaseWithingsConnect(ctx context.Context, s *Backend, j models.Job) (any, error) {
	app, ok, err := s.withingsApp(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, permanent(errors.New("Withings is not configured on this server."))
	}
	var in connectPayload
	if err := json.Unmarshal([]byte(j.Payload), &in); err != nil || in.Code == "" {
		return nil, permanent(errors.New("the connection has no authorisation code"))
	}
	return workerapi.ConnectPayload{App: app, Code: in.Code}, nil
}

func leaseWithingsImport(ctx context.Context, s *Backend, j models.Job) (any, error) {
	app, ok, err := s.withingsApp(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, permanent(errors.New("Withings is not configured on this server."))
	}
	data, err := s.store.GetIntegration(ctx, j.UserID, providerWithings)
	if errors.Is(err, store.ErrNotFound) {
		return nil, permanent(errors.New("Withings is not connected."))
	}
	if err != nil {
		return nil, err
	}
	u, err := s.store.GetUser(ctx, j.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, permanent(errors.New("the user no longer exists"))
	}
	if err != nil {
		return nil, err
	}
	var in importPayload
	if j.Payload != "" {
		if err := json.Unmarshal([]byte(j.Payload), &in); err != nil {
			return nil, permanent(errors.New("unreadable import parameters"))
		}
	}
	// The ECG signals the body service already holds, so that the worker fetches only new ones. When
	// the body service cannot say, the worker fetches up to its cap again: replacing is harmless.
	known, err := s.body.SeriesIDs(ctx, u, providerWithings, models.SeriesECG)
	if err != nil && !errors.Is(err, bodyapi.ErrUnavailable) {
		return nil, err
	}
	return workerapi.ImportPayload{App: app, Credentials: data, Since: in.Since, Day: in.Day, Zone: u.Timezone, KnownSeries: known}, nil
}

// storeWithingsTokens keeps a token pair a worker obtained. A refresh token works once, so a worker
// hands over the new pair before using it. A job that only refreshes (an import) must not bring
// back a connection the user removed meanwhile.
func (s *Backend) storeWithingsTokens(ctx context.Context, j models.Job, data json.RawMessage, connecting bool) error {
	// Only the fields the worker's token format knows are kept: the worker cannot store anything else
	// in the user's connection.
	var t struct {
		AccessToken  string    `json:"access_token"`
		RefreshToken string    `json:"refresh_token"`
		ExpiresAt    time.Time `json:"expires_at"`
		UserID       string    `json:"withings_userid,omitempty"`
		Scope        string    `json:"scope,omitempty"`
	}
	if err := json.Unmarshal(data, &t); err != nil || t.AccessToken == "" || t.RefreshToken == "" {
		return errBadResult
	}
	data = must.Value(json.Marshal(t)) // cannot fail: strings and a time
	if !connecting {
		if _, err := s.store.GetIntegration(ctx, j.UserID, providerWithings); errors.Is(err, store.ErrNotFound) {
			return nil
		}
	}
	return s.store.PutIntegration(ctx, j.UserID, providerWithings, data)
}

func applyWithingsConnect(ctx context.Context, s *Backend, j models.Job, _ json.RawMessage) (string, error) {
	// The tokens were stored when the worker handed them over; without them the job did not work.
	if _, err := s.store.GetIntegration(ctx, j.UserID, providerWithings); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", errBadResult
		}
		return "", err
	}
	s.resumeSchedule(ctx, j.UserID, kindWithingsImport) // a user who fixed the connection is scheduled again
	s.auditBackground(j.UserID, auditConnect, providerWithings)
	return "", nil
}

func applyWithingsImport(ctx context.Context, s *Backend, j models.Job, result json.RawMessage) (string, error) {
	var res workerapi.ImportResult
	if err := json.Unmarshal(result, &res); err != nil || len(res.Readings) > maxImportReadings || len(res.Measurements) > maxImportReadings || len(res.Devices) > maxImportDevices || len(res.Series) > maxImportSeries {
		return "", errBadResult
	}
	var in importPayload
	if j.Payload != "" {
		if err := json.Unmarshal([]byte(j.Payload), &in); err != nil {
			return "", errBadResult
		}
	}
	u, err := s.store.GetUser(ctx, j.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return "", errBadResult // the user was deleted meanwhile
	}
	if err != nil {
		return "", err
	}
	// A result may only hold what the job asked for: readings since the job's start, or of its day
	// (a day later or earlier is let in for the time zone), and never a time that cannot be real. A
	// worker cannot overwrite the readings of any other day.
	now := time.Now()
	from, to := earliestMeasurement, now.Add(measurementAhead)
	if !in.Since.IsZero() {
		from = in.Since.Add(-24 * time.Hour)
	}
	if in.Day != "" {
		day, err := time.ParseInLocation(dateLayout, in.Day, userLocation(u.Timezone))
		if err != nil {
			return "", errBadResult
		}
		from, to = day.Add(-24*time.Hour), day.Add(48*time.Hour)
	}
	for i := range res.Readings {
		r := &res.Readings[i]
		if r.Source != providerWithings || r.ExternalID == nil || *r.ExternalID == "" || r.MeasuredAt.IsZero() ||
			r.MeasuredAt.Before(from) || r.MeasuredAt.After(to) || !plausibleMeasurementTime(r.MeasuredAt, now) {
			return "", errBadResult
		}
		r.ID, r.UserID = 0, j.UserID // a worker never chooses whose readings these are
	}
	for i := range res.Measurements {
		m := &res.Measurements[i]
		if m.Source != providerWithings || m.ExternalID == "" || m.MeasuredAt.IsZero() ||
			m.MeasuredAt.Before(from) || m.MeasuredAt.After(to) || !plausibleMeasurementTime(m.MeasuredAt, now) {
			return "", errBadResult
		}
		// A worker never chooses whose measurements these are, nor what kind they are: the body
		// service decides that from the values.
		m.ID, m.UserID, m.Kind = 0, j.UserID, ""
	}
	for i := range res.Devices {
		d := &res.Devices[i]
		if d.Source != providerWithings || d.ExternalID == "" {
			return "", errBadResult
		}
		d.ID, d.UserID, d.LastSeen = 0, j.UserID, now // a worker never chooses whose devices these are
	}
	for i := range res.Series {
		x := &res.Series[i]
		if x.Source != providerWithings || x.ExternalID == "" || !models.ValidSeriesKind(x.Kind) || x.MeasuredAt.IsZero() ||
			x.MeasuredAt.Before(from) || x.MeasuredAt.After(to) || !plausibleMeasurementTime(x.MeasuredAt, now) {
			return "", errBadResult
		}
		x.ID, x.UserID = 0, j.UserID // a worker never chooses whose series these are
	}
	for _, f := range res.Families {
		if !models.ValidFamily(f) {
			return "", errBadResult
		}
	}
	out, err := s.body.Reconcile(ctx, u, bodyapi.ReconcileRequest{
		Source: providerWithings, Fetched: res.Readings, Measurements: res.Measurements, Devices: res.Devices, Series: res.Series, Families: res.Families,
		Seen: res.Seen, DayMode: in.Day != "", Day: in.Day,
	})
	if err != nil {
		return "", err
	}
	if out.Imported+out.Updated+out.Removed > 0 {
		s.pushStrengthLevelAfterScale(ctx, u)
	}
	b, err := json.Marshal(out)
	return string(b), err
}

// userLocation is the user's time zone, or UTC when it is empty or unknown.
func userLocation(zone string) *time.Location {
	if loc, err := time.LoadLocation(zone); err == nil {
		return loc
	}
	return time.UTC
}
