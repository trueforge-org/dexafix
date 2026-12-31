// Package matbackend authenticates Sleep mats and sends their validated uploads to the body service.
package matbackend

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	scale "github.com/trueforge-org/dexafix/pkg/withings/backend"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

const (
	DeviceKind  = "wsm02-sleep"
	AuditFailed = "wsm02_login_failed"
	AuditUpload = "wsm02_upload"
)

// Service uses the same failure counters and audit sink as scales, but separate keys and sessions.
type Service struct {
	matstore.Registry
	matstore.State
	Failures         scale.Failures
	Limits           scale.Limits
	Audit            scale.Audit
	HashToken, Keyed func(string) string
	Device           func(context.Context, int64) (models.SharedDevice, error)
	Active           func(context.Context, int64) (map[int64]models.HouseholdMember, error)
	Touch            func(context.Context, int64, *int, time.Time) error
	PutSleep         func(context.Context, string, int64, []models.SleepMinute, []models.SleepRecord) (bodyapi.SleepResult, error)
	// LiveTarget returns the IPv4:port the mat must send its live UDP stream to; "" turns the
	// live command and its key off. It is sent only on TLS replies.
	LiveTarget func(context.Context) string
	// Calibration returns what a running calibration of the mat adds to an authenticated TLS reply:
	// the control packets for the gateway and how long to hold the live stream. nil adds nothing.
	Calibration func(context.Context, int64, int) ([]matapi.Control, int)
	// extras holds the firmware-extras repository and clip body hook, when configured.
	extras *extrasIntegration
	// UpdateOffer returns the firmware update offer for a successful login of a mat reporting
	// currentBuild, or nil when no offer is to be sent. Errors inside the callback are handled by
	// the callback: a missing answer means no offer.
	UpdateOffer func(ctx context.Context, deviceID int64, currentBuild int) *p.SessionOffer
	// NudgeOffer reports whether an authenticated request of the mat must be answered 2555 so it
	// logs in again and picks up an update offer or starts its download.
	NudgeOffer func(ctx context.Context, deviceID int64) bool

	bedMu sync.Mutex
	beds  map[int64]bedObservation
}

// withControls adds a running calibration to a successful TLS reply.
func (s *Service) withControls(ctx context.Context, mat matstore.Device, tls bool, resp matapi.Response) matapi.Response {
	if tls && resp.Status == 200 && s.Calibration != nil {
		resp.Controls, resp.LiveSeconds = s.Calibration(ctx, mat.DeviceID, mat.Firmware)
	}
	return resp
}

func ok(body []byte) matapi.Response { return matapi.Response{Status: 200, Body: body} }
func refused(status int) matapi.Response {
	return matapi.Response{Status: status, Body: p.LoginAgainReply()}
}

var routes = map[p.Kind]string{
	p.KindOnce: p.PathOnce, p.KindProbe: p.PathOnce, p.KindSessionNew: p.PathSession, p.KindSessionDelete: p.PathSession,
	p.KindSummary: p.PathMaint, p.KindDetail: p.PathMaint, p.KindOther: p.PathMaint, p.KindMeasure: p.PathMeasure,
	p.KindActivityStore: p.PathActivity, p.KindActivityUpdate: p.PathActivity, p.KindAssociation: p.PathAssociation,
	p.KindDevice: p.PathDevice, p.KindEvent: p.PathEvent,
}

// Handle is called only after the mount checked the site and admitted the request to the public budget.
func (s *Service) Handle(ctx context.Context, r matapi.Request) matapi.Response {
	now := time.Now().UTC()
	addr := scale.AddrKey(r.ClientAddr)
	if r.Route == "" || routes[r.Kind] != r.Route || addr == "unknown" || len(r.Payload) > p.BodyLimit(r.Route) || len(r.Binary) > p.MaxBody {
		return refused(400)
	}
	if r.Kind == p.KindSummary && (r.Source != 1 || r.Type != 1) || r.Kind == p.KindDetail && (r.Source != 1 || r.Type != 4) {
		return refused(400)
	}
	switch r.Kind {
	case p.KindProbe:
		return ok(p.ProbeReply())
	case p.KindOnce:
		code := rand.Text()
		if err := s.IssueCode(ctx, addr, code, now); err != nil {
			if errors.Is(err, matstore.ErrTooManyCodes) {
				return refused(429)
			}
			return refused(503)
		}
		b, _ := p.OnceReply(code)
		return ok(b)
	case p.KindSessionNew:
		return s.login(ctx, r, addr, now)
	}
	if r.SessionID == "" || len(r.SessionID) > p.MaxSessionID {
		return refused(200)
	}
	hash := s.HashToken(r.SessionID)
	sess, err := s.Session(ctx, hash, now)
	if err != nil && !errors.Is(err, matstore.ErrNotFound) {
		return refused(503)
	}
	if err != nil || sess.AddrKey != addr {
		return refused(200)
	}
	if r.Kind == p.KindSessionDelete {
		if s.NudgeOffer != nil && s.NudgeOffer(ctx, sess.DeviceID) {
			return refused(200)
		}
		if s.DeleteSession(ctx, hash) != nil {
			return refused(503)
		}
		mat, err := s.DeviceByID(ctx, sess.DeviceID)
		if err != nil || mat.State != matstore.StateActive || r.MAC != "" && r.MAC != mat.MAC {
			return ok(p.OKReply())
		}
		dev, err := s.Device(ctx, mat.DeviceID)
		if err != nil || !enabled(dev) {
			return ok(p.OKReply())
		}
		resp := ok(p.OKReply())
		resp.Headers = s.extrasHeaders(ctx, mat, r.TLS)
		return s.withControls(ctx, mat, r.TLS, resp)
	}
	mat, err := s.DeviceByID(ctx, sess.DeviceID)
	if err != nil || mat.State != matstore.StateActive || r.MAC != "" && r.MAC != mat.MAC {
		return refused(200)
	}
	dev, err := s.Device(ctx, mat.DeviceID)
	if err != nil {
		return refused(503)
	}
	if !enabled(dev) {
		if s.DeleteDeviceSessions(ctx, mat.DeviceID) != nil {
			return refused(503)
		}
		return refused(200)
	}
	if s.NudgeOffer != nil && s.NudgeOffer(ctx, mat.DeviceID) {
		return refused(200)
	}
	switch r.Kind {
	case p.KindAssociation:
		return s.withControls(ctx, mat, r.TLS, ok(p.AssociationReply()))
	case p.KindDevice:
		return s.withControls(ctx, mat, r.TLS, ok(p.DeviceReply()))
	case p.KindEvent:
		event, err := p.ParseEvent(r.Proto(), now)
		if err != nil || !event.Trusted {
			return refused(400)
		}
		if err := s.handleExtrasEvent(ctx, mat, event); err != nil {
			return refused(503)
		}
		if empty, ok := eventBedState(int(event.Type)); ok {
			s.ObserveBed(mat.DeviceID, empty, time.Unix(event.Time, 0).UTC())
		}
		resp := ok(p.OKReply())
		resp.Headers = s.extrasHeaders(ctx, mat, r.TLS)
		return s.withControls(ctx, mat, r.TLS, resp)
	case p.KindOther:
		if r.Source == 1 && (r.Type == 1 || r.Type == 4) {
			return refused(400)
		}
		if err := s.handleExtrasUpload(ctx, mat, r, now); err != nil {
			return refused(503)
		}
		resp := ok(p.OKReply())
		resp.Headers = s.extrasHeaders(ctx, mat, r.TLS)
		return s.withControls(ctx, mat, r.TLS, resp) // non-sleep telemetry or an extras upload
	}
	resp := s.upload(ctx, mat.DeviceID, r, now)
	if resp.Status == 200 {
		resp.Headers = append(resp.Headers, s.extrasHeaders(ctx, mat, r.TLS)...)
		resp = s.withControls(ctx, mat, r.TLS, resp)
	}
	return resp
}

// AccountNumber is the account a mat works for: the number of the open sleeper, or the one the next
// sleeper will get. Set-up writes it into the mat and every login reply repeats it.
func AccountNumber(sleepers []matstore.Sleeper) uint32 {
	var last, open int
	for _, sl := range sleepers {
		if sl.WireID > last {
			last = sl.WireID
		}
		if sl.ValidUntil.IsZero() && sl.WireID > 0 {
			open = sl.WireID
		}
	}
	if open > 0 {
		return uint32(open)
	}
	return uint32(last + 1)
}

func enabled(d models.SharedDevice) bool {
	return d.Enabled && d.Kind == DeviceKind && d.HouseholdID > 0
}

func (s *Service) login(ctx context.Context, r matapi.Request, addr string, now time.Time) matapi.Response {
	l := r.Login
	if l == nil || len(l.Auth) > 32 || len(l.Hash) != 64 {
		return refused(200)
	}
	mac, valid := p.NormalizeMAC(l.Auth)
	if !valid || mac != l.MAC {
		return refused(200)
	}
	pair := s.Keyed("mat/pair/" + mac + "/" + addr)
	byMAC := s.Keyed("mat/mac/" + mac)
	byAddr := s.Keyed("mat/addr/" + addr)
	allowed := !s.Failures.Blocked(ctx, pair, scale.PairMax) && !s.Failures.Blocked(ctx, byMAC, scale.MACMax) && s.Failures.Attempt(ctx, pair, scale.PairMax)
	mat, err := s.DeviceByMAC(ctx, mac)
	if err != nil && !errors.Is(err, matstore.ErrNotFound) {
		return refused(503)
	}
	var dev models.SharedDevice
	if err == nil {
		dev, err = s.Device(ctx, mat.DeviceID)
		if err != nil {
			return refused(503)
		}
	}
	known := enabled(dev) && mat.Secret != ""
	secret := s.Keyed("mat/dummy")[:32]
	if known {
		secret = mat.Secret
	}
	codes, err := s.LiveCodes(ctx, now)
	if err != nil {
		return refused(503)
	}
	// Always check the full pool, also for unknown, disabled and locked-out mats.
	var once string
	for _, c := range codes {
		if p.VerifyHash(l.Auth, secret, c.Code, l.Hash) && c.AddrKey == addr {
			once = c.Code
		}
	}
	matched := known && allowed && once != ""
	if matched {
		err = s.ConsumeCode(ctx, once, now)
		if err != nil && !errors.Is(err, matstore.ErrNotFound) {
			return refused(503)
		}
		matched = err == nil
	}
	if !matched {
		if allowed && !s.Failures.Blocked(ctx, byAddr, scale.AddrMax) {
			s.Failures.Fail(ctx, byMAC)
		}
		s.Failures.Fail(ctx, byAddr)
		s.Audit.Record(ctx, scale.Event{Action: AuditFailed, Addr: r.ClientAddr})
		return refused(200)
	}
	s.Failures.Reset(ctx, pair)
	s.Failures.Reset(ctx, byMAC)
	zone := dev.TimeZone
	if zone == "" {
		zone = "UTC"
	}
	ctp, err := scaleproto.ZoneTriplet(zone, now.Unix())
	if err != nil {
		return refused(503)
	}
	in := p.SessionInput{SessionID: rand.Text(), UTC: now.Unix(), CTP: &ctp, Ind: p.Ind{LG: "en_US", STP: new(int), TMP: new(int)}}
	if mat.Settings != "" && json.Unmarshal([]byte(mat.Settings), &in.Ind) != nil {
		return refused(503)
	}
	rows, sleepers, err := s.sleepers(ctx, dev.ID)
	if err != nil {
		return refused(503)
	}
	// Always a user, also with no sleeper mapped: a mat that is told of none takes itself for not
	// installed and stays away for 24 hours. This grants nobody anything: what a number that is
	// mapped to no active member uploads stays unassigned.
	in.Person = &p.Person{ID: int64(AccountNumber(rows)), FirstName: "Sleeper"}
	fw := mat.Firmware
	if l.Firmware != nil && *l.Firmware > 0 && *l.Firmware <= math.MaxInt32 {
		fw = int(*l.Firmware)
	}
	var battery *int
	if l.Battery != nil && *l.Battery >= 0 && *l.Battery <= 100 {
		v := int(*l.Battery)
		battery = &v
	}
	session := matstore.Session{DeviceID: dev.ID, TokenHash: s.HashToken(in.SessionID), AddrKey: addr, ExpiresAt: now.Add(scale.SessionTTL)}
	if s.Touch(ctx, dev.ID, battery, now) != nil || s.UpdateAfterLogin(ctx, dev.ID, fw, r.TLS, now) != nil || s.CreateSession(ctx, session, now) != nil {
		return refused(503)
	}
	mat.Firmware = fw
	headers := s.extrasHeaders(ctx, mat, r.TLS)
	pending := s.extrasChangePending(ctx, mat.DeviceID, now)
	if len(headers) == 0 && !pending && s.UpdateOffer != nil {
		if offer := s.UpdateOffer(ctx, dev.ID, fw); offer != nil {
			in.Offer = offer
		}
	}
	body, err := p.SessionReply(in)
	if err != nil {
		return refused(503)
	}
	s.queueClipCommand(ctx, mat, fw, sleepers, now)
	resp := ok(body)
	resp.Headers = headers
	if len(headers) == 0 && !pending && in.Offer == nil {
		resp.Headers = s.liveHeaders(ctx, mat, r.TLS)
	}
	return s.withControls(ctx, mat, r.TLS, resp)
}
