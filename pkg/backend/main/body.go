package mainbackend

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// The scale readings, the DEXA scans and the estimates are held by the body service, not by this
// backend: it reaches them through a bodyapi.Client, with a short-lived token for one user and one
// scope on every call. This backend authenticates people and decides who may see what; the body
// service only trusts the token. Nothing here reads the scans or readings from the store.

// WithBody gives the backend the body service to call. A backend cannot be built without one.
func WithBody(c *bodyapi.Client) Option {
	return func(s *Backend) {
		s.body = bodyService{c: c}
	}
}

// bodyService wraps the client: it builds the subject of each call from the user's row and turns
// the service's errors into the ones the handlers already understand.
type bodyService struct {
	c *bodyapi.Client
}

// health asks the service whether it is up.
func (b bodyService) health(ctx context.Context) error { return b.c.Health(ctx) }

func (b bodyService) subject(u models.User) bodyapi.Subject {
	return bodyapi.Subject{ID: u.ID, Params: bodyapi.EstimateParams{
		Timezone: u.Timezone, Ranking: u.MethodRanking, AthleteDefault: u.AthleteDefault, HeightCm: u.HeightCm,
		WeightSmoothingOff: u.WeightSmoothingOff, DexaCalibrationOff: u.DexaCalibrationOff,
	}}
}

// bodyInvalid is a refusal by the body service. It reads like the store's own ErrInvalid errors
// (same text) and matches them with errors.Is.
type bodyInvalid struct{ msg string }

func (e bodyInvalid) Error() string        { return e.msg }
func (e bodyInvalid) Is(target error) bool { return target == store.ErrInvalid }

// bodyErr maps an error from the body service onto the errors the handlers map to answers. An
// unreachable or failing service stays a bodyapi.ErrUnavailable; a refusal of the service's own
// credentials is a bug or a misconfiguration, so it is logged and answered as an internal error.
func bodyErr(err error) error {
	var be *bodyapi.Error
	if err == nil || !errors.As(err, &be) {
		return err
	}
	switch be.Code {
	case bodyapi.CodeNotFound:
		return store.ErrNotFound
	case bodyapi.CodeConflict:
		return store.ErrExists
	case bodyapi.CodeInvalid:
		return bodyInvalid{be.Message}
	case bodyapi.CodeUnavailable:
		return err
	}
	log.Error().Str("code", be.Code).Str("message", be.Message).Msg("the body service refused a call")
	return fmt.Errorf("body service: %s", be.Message)
}

func (b bodyService) Scans(ctx context.Context, u models.User, p bodyapi.Page) ([]models.DexaScan, string, error) {
	s, next, err := b.c.Scans(ctx, b.subject(u), p)
	return s, next, bodyErr(err)
}

func (b bodyService) CreateScan(ctx context.Context, u models.User, s *models.DexaScan) error {
	return bodyErr(b.c.CreateScan(ctx, b.subject(u), s))
}

func (b bodyService) DeleteScan(ctx context.Context, u models.User, id int64) error {
	return bodyErr(b.c.DeleteScan(ctx, b.subject(u), id))
}

func (b bodyService) Readings(ctx context.Context, u models.User, p bodyapi.Page) ([]models.ScaleReading, string, error) {
	r, next, err := b.c.Readings(ctx, b.subject(u), p)
	return r, next, bodyErr(err)
}

func (b bodyService) UpsertReadings(ctx context.Context, u models.User, rs []models.ScaleReading) (int, error) {
	n, err := b.c.UpsertReadings(ctx, b.subject(u), rs)
	return n, bodyErr(err)
}

func (b bodyService) DeleteReading(ctx context.Context, u models.User, id int64) error {
	return bodyErr(b.c.DeleteReading(ctx, b.subject(u), id))
}

func (b bodyService) Measurements(ctx context.Context, u models.User, p bodyapi.Page) ([]models.Measurement, string, error) {
	m, next, err := b.c.Measurements(ctx, b.subject(u), p)
	return m, next, bodyErr(err)
}

func (b bodyService) Points(ctx context.Context, u models.User, keys []string, since time.Time) ([]bodyapi.Point, error) {
	p, err := b.c.Points(ctx, b.subject(u), keys, since)
	return p, bodyErr(err)
}

func (b bodyService) Devices(ctx context.Context, u models.User) ([]models.Device, error) {
	d, err := b.c.Devices(ctx, b.subject(u))
	return d, bodyErr(err)
}

func (b bodyService) Series(ctx context.Context, u models.User, p bodyapi.Page) ([]models.Series, string, error) {
	s, next, err := b.c.Series(ctx, b.subject(u), p)
	return s, next, bodyErr(err)
}

func (b bodyService) SeriesIDs(ctx context.Context, u models.User, source, kind string) ([]string, error) {
	ids, err := b.c.SeriesIDs(ctx, b.subject(u), source, kind)
	return ids, bodyErr(err)
}

func (b bodyService) GetSeries(ctx context.Context, u models.User, id int64) (models.Series, error) {
	s, err := b.c.GetSeries(ctx, b.subject(u), id)
	return s, bodyErr(err)
}

func (b bodyService) DeleteSeries(ctx context.Context, u models.User, id int64) error {
	return bodyErr(b.c.DeleteSeries(ctx, b.subject(u), id))
}

func (b bodyService) DeviceVersions(ctx context.Context, u models.User) ([]models.DeviceVersions, error) {
	v, err := b.c.DeviceVersions(ctx, b.subject(u))
	return v, bodyErr(err)
}

func (b bodyService) WithingsVersions(ctx context.Context) ([]models.DeviceVersions, error) {
	v, err := b.c.WithingsVersions(ctx)
	return v, bodyErr(err)
}

func (b bodyService) DeleteMeasurement(ctx context.Context, u models.User, id int64) error {
	return bodyErr(b.c.DeleteMeasurement(ctx, b.subject(u), id))
}

func (b bodyService) Reconcile(ctx context.Context, u models.User, req bodyapi.ReconcileRequest) (bodyapi.ImportResult, error) {
	r, err := b.c.Reconcile(ctx, b.subject(u), req)
	return r, bodyErr(err)
}

func (b bodyService) Estimates(ctx context.Context, u models.User, ifNoneMatch string) (bodyapi.EstimatesReply, error) {
	return b.EstimatesWindow(ctx, u, ifNoneMatch, 0)
}

// EstimatesWindow is Estimates for a caller that needs only the days within days of the newest one
// (0: all of them).
func (b bodyService) EstimatesWindow(ctx context.Context, u models.User, ifNoneMatch string, days int) (bodyapi.EstimatesReply, error) {
	r, err := b.c.EstimatesWindow(ctx, b.subject(u), ifNoneMatch, days)
	return r, bodyErr(err)
}

func (b bodyService) Export(ctx context.Context, u models.User) (bodyapi.Export, error) {
	e, err := b.c.Export(ctx, b.subject(u))
	return e, bodyErr(err)
}

func (b bodyService) Stats(ctx context.Context) (bodyapi.Stats, error) {
	s, err := b.c.Stats(ctx)
	return s, bodyErr(err)
}

// Diagnostics reads the body service's bounded recent operational events.
func (b bodyService) Diagnostics(ctx context.Context) ([]diagnostics.Event, error) {
	snap, err := b.c.Diagnostics(ctx)
	if err != nil {
		return nil, bodyErr(err)
	}
	return snap.Events, nil
}

// computeEstimates asks the body service for a user's estimates. The result is shared with the
// body service's cache, so callers must not modify it.
func (s *Backend) computeEstimates(ctx context.Context, u models.User) (estimate.Result, error) {
	return s.computeEstimatesWindow(ctx, u, 0)
}

// computeEstimatesWindow is computeEstimates for a caller that needs only the days within days of
// the newest one (0: all of them), so that the rest never crosses the network.
func (s *Backend) computeEstimatesWindow(ctx context.Context, u models.User, days int) (estimate.Result, error) {
	r, err := s.body.EstimatesWindow(ctx, u, "", days)
	return r.Result, err
}

// deleteBodyData removes everything the body service holds for a user who was just deleted. If the
// service cannot be reached the data stays until the maintenance sweep finds it (sweepBodyOrphans),
// so a failure here is only logged: the person is gone either way.
func (s *Backend) deleteBodyData(ctx context.Context, userID int64) {
	if err := s.body.c.DeleteUser(ctx, userID); err != nil {
		log.Warn().Err(err).Int64("user", userID).Msg("could not remove a deleted user's readings and scans yet; the maintenance sweep will")
	}
}

// sweepBodyOrphans removes the body data of users that no longer exist. Ids are never reused, so
// an id that has no user is gone for good. The body service is asked first and the users after, so
// a user created in between cannot look like an orphan.
func (s *Backend) sweepBodyOrphans(ctx context.Context) error {
	withData, err := s.body.c.UserIDs(ctx)
	if err != nil || len(withData) == 0 {
		return err
	}
	users, err := s.everyone(ctx)
	if err != nil {
		return err
	}
	known := make(map[int64]bool, len(users))
	for _, u := range users {
		known[u.ID] = true
	}
	for _, id := range withData {
		if known[id] {
			continue
		}
		if err := s.body.c.DeleteUser(ctx, id); err != nil {
			return err
		}
		log.Info().Int64("user", id).Msg("removed the readings and scans of a deleted user")
	}
	return nil
}

// How long a relay message may wait, and how often the old ones are removed; variables, so that tests
// shorten them.
var (
	relayMessageLife = time.Hour
	relayPurgeEvery  = 5 * time.Minute
)

// deviceNoticeLife is how long a notice of the shared devices is kept.
const deviceNoticeLife = 90 * 24 * time.Hour

// startRelayMaintenance ages the rows of the relay more often than the rest of the maintenance: one
// that nobody took may hold what a bridge said or was told.
func (s *Backend) startRelayMaintenance() {
	every := relayPurgeEvery // read here: the loop may outlive a change of it
	s.bg.Start(func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-s.bg.Ctx.Done():
				return
			case <-t.C:
				s.purgeRelay(s.bg.Ctx)
			}
		}
	})
}

// purgeRelay removes the relay rows older than relayMessageLife.
func (s *Backend) purgeRelay(ctx context.Context) {
	if _, err := s.store.PurgeRelayMessages(ctx, time.Now().Add(-relayMessageLife)); err != nil && ctx.Err() == nil {
		log.Error().Err(err).Msg("purge relay messages")
	}
}

// purgeSharedDevices drops what has expired: the relay messages nobody fetched, the notices, and the
// weigh-ins nobody owns, both the groups in the body service (under the unattributed_days setting;
// 0 keeps them) and the pointers to them here, which expire together.
func (s *Backend) purgeSharedDevices(ctx context.Context) {
	now := time.Now()
	fail := func(what string, err error) {
		if err != nil && ctx.Err() == nil {
			log.Error().Err(err).Msg(what)
		}
	}
	s.purgeYow(ctx, now)
	s.purgeRelay(ctx)
	_, err := s.store.PurgeDeviceNotices(ctx, now.Add(-deviceNoticeLife))
	fail("purge device notices", err)
	_, err = s.store.PurgeHouseholdInvites(ctx, now.Add(-pendingInviteLife))
	fail("purge household invitations", err)
	days := s.cfg().unattributedDays
	if days == 0 {
		return
	}
	_, err = s.store.PurgeUnattributedRefs(ctx, now.AddDate(0, 0, -days))
	fail("purge unattributed references", err)
	n, err := s.body.c.PurgeUnattributed(ctx, days)
	fail("purge unattributed readings", err)
	if err == nil && n > 0 {
		log.Info().Int("deleted", n).Msg("purged old unassigned weigh-ins")
	}
}
