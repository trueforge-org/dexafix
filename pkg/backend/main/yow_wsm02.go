package mainbackend

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	scalebackend "github.com/trueforge-org/dexafix/pkg/withings/backend"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	matproto "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

type matFeature struct {
	*matbackend.Service
	rate   *edge.Limiter
	fwRate *edge.Limiter
	ota    *sleepOTA
}

// WithWSM02 adds the mats to the gateway door installed by WithYOW. Apply it after WithYOW.
func WithWSM02(reg matstore.Registry, state matstore.State) Option {
	return func(s *Backend) {
		s.yow.mats = &matFeature{
			Service: &matbackend.Service{Registry: reg, State: state},
			rate:    &edge.Limiter{Rate: yowScaleRate, Burst: yowScaleBurst},
			fwRate:  &edge.Limiter{Rate: matFirmwareRate, Burst: matFirmwareBurst},
		}
	}
}

func init() {
	auditLabels[matbackend.AuditFailed] = "Sleep mat login failed"
	noisyAudit[matbackend.AuditFailed] = true
	auditLabels[matbackend.AuditUpload] = "Sleep mat upload"
}

func (s *Backend) initWSM02() {
	m := s.yow.mats
	if m == nil {
		return
	}
	m.Failures, m.Limits, m.Audit = yowFailures{s}, s.yow.quota, yowAudit{s}
	m.HashToken, m.Keyed = hashToken, s.yowKeyed
	m.Device, m.Active, m.Touch = s.store.GetSharedDevice, s.activeMembers, s.store.TouchSharedDevice
	m.PutSleep = s.body.c.PutSleep
	s.initWSM02Extras()
	m.ota = newSleepOTA(s, m.BedEmpty, time.Now)
	m.Service.UpdateOffer = func(ctx context.Context, deviceID int64, currentBuild int) *matproto.SessionOffer {
		return m.ota.offer(ctx, deviceID, currentBuild)
	}
	m.Service.NudgeOffer = func(ctx context.Context, deviceID int64) bool {
		return m.ota.nudge(ctx, deviceID)
	}
}

func (s *Backend) mountWSM02(mux *http.ServeMux) {
	if s.yow.mats != nil {
		mux.HandleFunc("POST "+matapi.PathRequest, s.wsm02Request)
		mux.HandleFunc("POST "+matapi.PathFirmware, s.wsm02Firmware)
	}
}

func matHost(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	return strings.Trim(h, "[]")
}

func (s *Backend) wsm02Request(w http.ResponseWriter, r *http.Request) {
	var in matapi.Request
	if decodeLimited(w, r, matapi.MaxRequest, &in) != nil {
		internalFail(w, 400, apiclient.CodeInvalid, "invalid request")
		return
	}
	m := s.yow.mats
	if !m.rate.Allow(scalebackend.AddrKey(in.ClientAddr)) {
		internalJSON(w, 200, matapi.Response{Status: 429, Body: []byte(`{"status":429}`)})
		return
	}
	ctx := r.Context()
	release, ok := s.publicGate().Acquire(ctx)
	if !ok {
		internalFail(w, 503, apiclient.CodeUnavailable, "service unavailable")
		return
	}
	defer release()
	cfg, err := s.wsm02Config(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	if !cfg.Enabled || cfg.Host == "" || !strings.EqualFold(matHost(cfg.Host), matHost(in.Host)) || strings.EqualFold(matHost(cfg.Host), matHost(s.cfg().yow.host)) {
		internalFail(w, 404, apiclient.CodeNotFound, "not found")
		return
	}
	internalJSON(w, 200, m.Handle(ctx, in))
}

func (s *Backend) purgeWSM02(ctx context.Context, now time.Time) {
	if m := s.yow.mats; m != nil {
		if _, err := m.Purge(ctx, now, 1000); err != nil && ctx.Err() == nil {
			log.Error().Msg("purge Sleep mat codes and sessions")
		}
		if _, err := m.PurgeExtras(ctx, now, 1000); err != nil && ctx.Err() == nil {
			log.Error().Msg("purge Sleep mat extras state")
		}
		if days := s.cfg().unattributedDays; days > 0 {
			if _, err := s.body.c.PurgeUnassignedSleep(ctx, days); err != nil && ctx.Err() == nil {
				log.Error().Msg("purge unassigned Sleep mat data")
			}
		}
		if _, err := s.body.c.PurgeSleepClips(ctx, models.DefaultSleepClipRetentionDays); err != nil && ctx.Err() == nil {
			log.Error().Msg("purge Sleep mat snoring clips")
		}
	}
}

// isSleepMat reports whether a loaded shared device is a Sleep mat. The kind is on the row itself,
// so this needs no YOW setting or second query.
func isSleepMat(d models.SharedDevice) bool { return d.Kind == matbackend.DeviceKind }

func (s *Backend) isWSM02(ctx context.Context, id int64) (bool, error) {
	if s.yow.mats == nil {
		return false, nil
	}
	d, err := s.store.GetSharedDevice(ctx, id)
	return d.Kind == matbackend.DeviceKind, err
}

func (s *Backend) closeWSM02Sleeper(ctx context.Context, id, user int64) error {
	m := s.yow.mats
	if err := m.CloseSleepersOfUser(ctx, user, []int64{id}, time.Now()); err != nil {
		return err
	}
	return m.DeleteDeviceSessions(ctx, id)
}

// clearWSM02Update drops a mat's staged firmware update and the build it stopped offering.
func (s *Backend) clearWSM02Update(id int64) {
	if m := s.yow.mats; m != nil && m.ota != nil {
		m.ota.clearDevice(id)
	}
}

// deleteWSM02Sessions drops the sessions of a mat when it is switched off or removed.
func (s *Backend) deleteWSM02Sessions(ctx context.Context, id int64) error {
	if m := s.yow.mats; m != nil {
		return m.DeleteDeviceSessions(ctx, id)
	}
	return nil
}

func (s *Backend) removeWSM02User(ctx context.Context, user int64) {
	m := s.yow.mats
	if m == nil {
		return
	}
	devices, err := m.ListDevices(ctx)
	if err == nil {
		for _, d := range devices {
			rows, e := m.Sleepers(ctx, d.DeviceID)
			if e != nil {
				err = e
				continue
			}
			for _, sl := range rows {
				if sl.UserID == user {
					if e := m.DeleteDeviceSessions(ctx, d.DeviceID); e != nil {
						err = e
					}
					break
				}
			}
		}
	}
	if m.DeleteUser(ctx, user) != nil || err != nil {
		log.Warn().Msg("could not fully remove a deleted Sleep mat user")
	}
}
