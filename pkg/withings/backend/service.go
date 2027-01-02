package scalebackend

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// Lifetimes and limits (design 6.1, 6.4 and 17).
const (
	CodeTTL        = 120 * time.Second
	SessionTTL     = time.Hour
	OncePerAddr    = 32
	PairMax        = 10  // failed logins of one (MAC, address) pair
	MACMax         = 100 // failed logins of one known scale from every address
	AddrMax        = 30  // failed logins of one address (any MAC) after which it no longer adds to a scale's count
	GroupsPerDay   = 200
	RosterCacheTTL = 60 * time.Second
	// FailureWindow is how long a failed login counts (300 seconds).
	FailureWindow = 5 * time.Minute
	// closedSession marks a session that was deleted: it opens nothing, and a second delete is
	// answered like the first. No client address has this key.
	closedSession = "closed"
	textUnavail   = "service unavailable"
	textQuota     = "upload quota reached"
)

// The audit actions of the service.
const (
	AuditLoginFailed = "yow_scale_login_failed"
	AuditUpload      = "yow_scale_upload"
)

// The reasons a group is kept for somebody to look at.
const (
	ReasonUnsure    = "unsure_user"
	ReasonUntrusted = "untrusted_time"
	ReasonDayTaken  = "day_taken"
)

// Config is what a Service is built from.
type Config struct {
	Store    Store
	Members  Members
	Readings Readings
	Failures Failures
	Limits   Limits
	Audit    Audit
	// Settings returns the admin settings in force.
	Settings func(ctx context.Context) Settings
	// HashToken hashes a session id for storage; Keyed is a keyed hash for failure counters. Both
	// are the backend's own (design section 18).
	HashToken func(string) string
	Keyed     func(string) string
	// Clock and Rand default to time.Now and crypto/rand.Reader.
	Clock func() time.Time
	Rand  io.Reader
	// Verify defaults to scaleproto.VerifyLogin; a test wraps it to count the hashes.
	Verify func(m devicemodel.Model, f scaleproto.Form, secret string, codes []string) (string, bool)
}

// Service answers the scale protocol.
type Service struct {
	c      Config
	mu     sync.Mutex
	roster map[int64]rosterEntry
	// dummySecret is what a login of an unknown or disabled scale is checked against. It is random,
	// so that nobody can send a hash that matches it and so changes how long the check takes.
	dummySecret string
}

type rosterEntry struct {
	at    time.Time
	users []scaleproto.RosterUser
}

// New returns a Service.
func New(c Config) *Service {
	if c.Clock == nil {
		c.Clock = time.Now
	}
	if c.Rand == nil {
		c.Rand = rand.Reader
	}
	if c.Verify == nil {
		c.Verify = scaleproto.VerifyLogin
	}
	var dummy [8]byte          // as long as a scale's secret: 16 hex digits
	_, _ = rand.Read(dummy[:]) // never fails: since Go 1.24 a broken random source ends the program
	return &Service{c: c, roster: map[int64]rosterEntry{}, dummySecret: hex.EncodeToString(dummy[:])}
}

// Enabled reports whether the YOW scales setting is on.
func (s *Service) Enabled(ctx context.Context) bool { return s.c.Settings(ctx).Enabled }

// InvalidateRoster forgets the cached roster of a device: call it after its members or slots change.
func (s *Service) InvalidateRoster(deviceID int64) {
	s.mu.Lock()
	delete(s.roster, deviceID)
	s.mu.Unlock()
}

// call is one request in progress.
type call struct {
	s    *Service
	ctx  context.Context
	now  time.Time
	addr string
	req  scaleapi.ScaleCallRequest
}

func answer(m devicemodel.Model, r scaleproto.Reply) scaleapi.ScaleCallResponse {
	return scaleapi.ScaleCallResponse{Status: r.Status, Body: r.Body, Model: m.Name}
}

func fail(m devicemodel.Model, status int, text string) scaleapi.ScaleCallResponse {
	return answer(m, scaleproto.ErrorReply(m, status, text))
}

// unavail answers 503 for a failure of the store or the body service: the scale keeps its reading
// and tries again. The error is logged without anything the scale sent.
func (c *call) unavail(err error, m devicemodel.Model) scaleapi.ScaleCallResponse {
	log.Warn().Err(err).Str("path", c.req.Path).Msg("a scale request could not be served")
	return fail(m, 503, textUnavail)
}

// AddrKey is the key of a client address for the counters and the limit: an IPv6 address by its /64.
func AddrKey(addr string) string {
	a, err := netip.ParseAddr(strings.TrimSpace(addr))
	if err != nil {
		return "unknown"
	}
	a = a.Unmap()
	if a.Is6() {
		p, _ := a.Prefix(64) // 64 is a valid length for an IPv6 address
		return p.Masked().String()
	}
	return a.String()
}

// Handle answers one scale request (design 6.1 and 6.2).
func (s *Service) Handle(ctx context.Context, req scaleapi.ScaleCallRequest) scaleapi.ScaleCallResponse {
	c := &call{s: s, ctx: ctx, now: s.c.Clock(), addr: AddrKey(req.ClientAddr), req: req}
	none := devicemodel.Model{}
	endpoint, ok := scaleproto.Route("POST", req.Path)
	if !ok {
		// The body is still checked against the form size limit, as for every real path: a device
		// cannot make an arbitrary path cheaper to answer than a real one.
		if _, err := scaleproto.ParseForm(req.Query, req.Form); err != nil {
			return answer(none, scaleproto.BareErrorReply(none, 413, scaleproto.TextBodyTooLarge))
		}
		rep := fail(none, 404, scaleproto.TextNotFound)
		rep.UnsupportedReason = "unknown-path"
		return rep
	}
	// /v2/signal carries a raw binary recording, not form-encoded pairs: its body is never given to
	// the pair decoder, only its query string is (ParseForm with no body parses the query alone).
	var form scaleproto.Form
	var err error
	if endpoint == scaleproto.EndpointSignal {
		form, err = scaleproto.ParseForm(req.Query, nil)
	} else {
		form, err = scaleproto.ParseForm(req.Query, req.Form)
	}
	if err != nil {
		return answer(none, scaleproto.BareErrorReply(none, 413, scaleproto.TextBodyTooLarge))
	}
	kind, ok := scaleproto.Dispatch(endpoint, form)
	if !ok {
		rep := fail(none, 400, scaleproto.TextUnsupportedAct)
		rep.UnsupportedReason = "unsupported-action"
		return rep
	}
	switch kind {
	case scaleproto.CallOnce:
		return c.once()
	case scaleproto.CallProbe:
		return answer(none, scaleproto.ProbeReply())
	case scaleproto.CallNewSession:
		return c.newSession(form)
	}
	sc, rep := c.requireSession(form, kind == scaleproto.CallDeleteSession)
	if rep != nil {
		return *rep
	}
	switch kind {
	case scaleproto.CallDeleteSession:
		if err := c.closeSession(sc, s.c.HashToken(form.Get("sessionid"))); err != nil {
			return c.unavail(err, sc.model)
		}
		return answer(sc.model, scaleproto.DeleteReply(sc.model))
	case scaleproto.CallMeasure:
		return c.measure(sc, form)
	case scaleproto.CallStore:
		if !sc.model.ECG {
			return fail(sc.model, 400, scaleproto.TextUnsupportedAct)
		}
		return c.storeResult(sc, form)
	case scaleproto.CallSignalStore:
		if !sc.model.ECG {
			return fail(sc.model, 400, scaleproto.TextUnsupportedAct)
		}
		return c.signalStore(sc, form, req.Form)
	case scaleproto.CallScreen:
		users, err := s.rosterEntries(ctx, sc, c.now)
		if err != nil {
			return c.unavail(err, sc.model)
		}
		return answer(sc.model, scaleproto.ScreenReply(sc.model, users, sc.captured.Screen))
	case scaleproto.CallSummary:
		return answer(sc.model, scaleproto.SummaryReply(sc.model, sc.captured.Summary))
	case scaleproto.CallWeather:
		return answer(sc.model, scaleproto.WeatherReply(sc.model))
	case scaleproto.CallEvent:
		ev, err := scaleproto.ParseEvent(form)
		if err != nil {
			return fail(sc.model, 400, scaleproto.TextInvalidEvent)
		}
		log.Debug().Int64("device", sc.dev.ID).Int64("type", ev.Type).Msg("a scale fired an event")
		return answer(sc.model, scaleproto.EventReply(sc.model))
	}
	if endpoint == scaleproto.EndpointFeature && form.Get("action") == "getbydevice" && sc.model.Queries && sc.model.Features {
		roster, err := s.rosterUsers(ctx, sc.dev, c.now)
		if err != nil {
			return c.unavail(err, sc.model)
		}
		return answer(sc.model, scaleproto.FeatureReply(sc.model, roster.users))
	}
	out := answer(sc.model, scaleproto.QueryReply(sc.model, endpoint, form))
	if out.Status == 400 { // QueryReply's only 400 is an action it does not implement
		out.UnsupportedReason = "unsupported-action"
	}
	return out
}

// closeSession ends a session and leaves a mark until it would have expired, so that a second
// delete answers status 0.
func (c *call) closeSession(sc *sessionCtx, hash string) error {
	if sc.session.AddrKey == closedSession {
		return nil
	}
	if err := c.s.c.Store.DeleteSession(c.ctx, hash); err != nil {
		return err
	}
	mark := sc.session
	mark.AddrKey = closedSession
	return c.s.c.Store.CreateSession(c.ctx, mark, c.now)
}

// once issues a one-time code (design 6.1).
func (c *call) once() scaleapi.ScaleCallResponse {
	none := devicemodel.Model{}
	code, err := scaleproto.NewCode(c.s.c.Rand)
	if err != nil {
		return c.unavail(err, none)
	}
	err = c.s.c.Store.IssueCode(c.ctx, c.addr, code, c.now, CodeTTL, OncePerAddr)
	switch {
	case errors.Is(err, yowstore.ErrTooManyCodes):
		return answer(none, scaleproto.BareErrorReply(none, 429, scaleproto.TextTooManyCodes))
	case err != nil:
		return c.unavail(err, none)
	}
	return answer(none, scaleproto.OnceReply(code))
}

// sessionCtx is what a call that follows a login knows.
type sessionCtx struct {
	scale    yowstore.Scale
	dev      Device
	model    devicemodel.Model
	captured captured
	session  yowstore.Session
}

// dummyModel is the model an unknown scale is checked as: SHA-256 when the form carries a
// hashmethod, MD5 otherwise.
func dummyModel(f scaleproto.Form) devicemodel.Model {
	name := "WS30"
	if f.Has("hashmethod") {
		name = "WBS13"
	}
	m, _ := devicemodel.Lookup(name)
	return m
}

func (c *call) failureKeys(mac string) (pair, byMAC, byAddr string) {
	k := c.s.c.Keyed
	return "yow:pair:" + k(mac+"|"+c.addr), "yow:mac:" + k(mac), "yow:addr:" + k(c.addr)
}

// lookup finds the scale of a MAC and its device. known is false for an unknown or disabled scale.
// An unknown MAC reads a device too (id 0, which no device has), so that it costs what a known one
// does.
func (c *call) lookup(mac string) (sc yowstore.Scale, dev Device, m devicemodel.Model, known bool, err error) {
	sc, err = c.s.c.Store.ScaleByMAC(c.ctx, mac)
	found := err == nil
	if err != nil && !errors.Is(err, yowstore.ErrNotFound) {
		return sc, dev, m, false, err
	}
	dev, err = c.s.c.Members.Device(c.ctx, sc.DeviceID)
	if errors.Is(err, yowstore.ErrNotFound) {
		return sc, dev, m, false, nil
	}
	if err != nil {
		return sc, dev, m, false, err
	}
	m, hasModel := devicemodel.Lookup(sc.Model)
	return sc, dev, m, found && hasModel && dev.Enabled, nil
}

// newSession is /session action=new (design 6.3).
func (c *call) newSession(f scaleproto.Form) scaleapi.ScaleCallResponse {
	s := c.s
	ctx := c.ctx
	mac, macOK := yowprofile.CanonicalMAC(f.Get("auth"))
	var (
		sc    yowstore.Scale
		dev   Device
		model devicemodel.Model
		known bool
	)
	if macOK {
		var err error
		if sc, dev, model, known, err = c.lookup(mac); err != nil {
			return c.unavail(err, devicemodel.Model{})
		}
	}
	pair, byMAC, byAddr := c.failureKeys(mac)
	// The attempt is counted before it is checked, so that parallel ones cannot all pass the cap. A
	// pair or a scale that is already locked out counts nothing more, so the lock ends.
	// A MAC no scale has is counted like one that has, under its own keys, so that both cost the same
	// reads and writes; known alone decides who may log in.
	allowed := macOK && !s.c.Failures.Blocked(ctx, pair, PairMax) && !s.c.Failures.Blocked(ctx, byMAC, MACMax) &&
		s.c.Failures.Attempt(ctx, pair, PairMax)
	codes, err := s.c.Store.LiveCodes(ctx, c.now, CodeTTL)
	if err != nil {
		return c.unavail(err, devicemodel.Model{})
	}
	texts := make([]string, len(codes))
	for i, code := range codes {
		texts[i] = code.Code
	}
	// An unknown or disabled scale costs the same hashes as a known one: the same list of codes is
	// checked against a dummy secret.
	checked, secret := dummyModel(f), s.dummySecret
	if known {
		checked, secret = model, sc.Secret
		if !scaleproto.LoginShapeOK(checked, f) {
			s.c.Verify(dummyModel(f), f, s.dummySecret, texts)
		}
	}
	once, matched := s.c.Verify(checked, f, secret, texts)
	if matched && allowed && known {
		matched = false
		for _, code := range codes {
			if code.Code != once {
				continue
			}
			bound := s.c.Settings(ctx).BindAddress
			matched = !bound || code.AddrKey == c.addr
		}
		if matched {
			err := s.c.Store.ConsumeCode(ctx, once, c.now, CodeTTL)
			if err != nil && !errors.Is(err, yowstore.ErrNotFound) {
				return c.unavail(err, devicemodel.Model{})
			}
			matched = err == nil
		}
	} else {
		matched = false
	}
	if !matched {
		// Every failure counts for the address. Only one whose pair was not locked counts for the MAC,
		// and not from an address that keeps failing: so neither a locked pair nor guessing from one
		// address locks a scale out of every address. A made-up MAC has keys of its own, so it locks
		// out no real scale.
		noisy := s.c.Failures.Blocked(ctx, byAddr, AddrMax)
		s.c.Failures.Fail(ctx, byAddr)
		if macOK {
			if allowed && !noisy {
				s.c.Failures.Fail(ctx, byMAC)
			}
			s.c.Audit.Record(ctx, Event{Action: AuditLoginFailed, DeviceID: dev.ID, Addr: c.req.ClientAddr})
		}
		return fail(devicemodel.Model{}, 403, scaleproto.TextAuthFailed)
	}
	s.c.Failures.Reset(ctx, pair)

	capt := parseCaptured(sc.Captured)
	users, err := s.rosterEntries(ctx, &sessionCtx{scale: sc, dev: dev, model: model, captured: capt}, c.now)
	if err != nil {
		return c.unavail(err, model)
	}
	if model.LocalRoster && len(users) == 0 {
		return fail(model, 503, scaleproto.TextNotConfigured)
	}
	if rep, refused := scaleproto.SessionRefusal(model, scaleproto.SessionState{
		SettingsReady: sc.Captured != "" || model.LocalRoster, HasScreenFixture: len(capt.Screen) > 0, HasSummaryFixture: len(capt.Summary) > 0,
	}); refused {
		return answer(model, rep)
	}
	in := scaleproto.SessionInput{UTC: c.now.Unix()}
	if model.SendsRoster(len(capt.Roster) > 0 && len(users) > 0) {
		in.Users = users
	}
	if model.SendsTimeZone(dev.TimeZone != "") {
		zone := dev.TimeZone
		if zone == "" {
			zone = "UTC"
		}
		ctp, err := scaleproto.ZoneTriplet(zone, c.now.Unix())
		if err != nil {
			return fail(model, 503, scaleproto.TextTimeZone)
		}
		in.CTP = &ctp
		if dev.TimeZone == "" && capt.CTP != nil { // without a zone of our own, the captured offsets
			in.CTP = capt.CTP
		}
	}
	in.FeatureMask, in.TempCode, in.WeightCode = int64(model.IndFM), int64(model.IndTemp), int64(model.IndWeight)
	if capt.Ind != nil {
		pick := func(dst *int64, v *int64) {
			if v != nil {
				*dst = *v
			}
		}
		pick(&in.FeatureMask, capt.Ind.FM)
		pick(&in.BetaWS, capt.Ind.WS)
		pick(&in.TempCode, capt.Ind.TMP)
		pick(&in.WeightCode, capt.Ind.W)
	}
	in.Setup, _ = effectiveSetup(model, capt, sc.SetupSettings)
	token, err := scaleproto.NewCode(s.c.Rand)
	if err != nil {
		return c.unavail(err, model)
	}
	sess := yowstore.Session{TokenHash: s.c.HashToken(token), DeviceID: dev.ID, ExpiresAt: c.now.Add(SessionTTL)}
	if s.c.Settings(ctx).BindAddress {
		sess.AddrKey = c.addr
	}
	if err := s.c.Store.CreateSession(ctx, sess, c.now); err != nil {
		return c.unavail(err, model)
	}
	in.SessionID = token
	if model.BodyTypes && in.Users != nil { // a reply that could not be noted would mislabel weigh-ins
		if err := s.recordFM(ctx, dev.ID, in.Users, c.now.Unix()); err != nil {
			return c.unavail(err, model)
		}
	}
	var battery *int
	if n, ok := scaleproto.BatteryLevel(f); ok {
		battery = &n
	}
	if err := s.c.Members.Touch(ctx, dev.ID, battery, c.now); err != nil {
		log.Warn().Err(err).Int64("device", dev.ID).Msg("could not record that a scale was heard from")
	}
	return answer(model, scaleproto.SessionReply(model, in))
}

// requireSession checks the session of a call that follows the login; a failure is the reply to send.
func (c *call) requireSession(f scaleproto.Form, closedToo bool) (*sessionCtx, *scaleapi.ScaleCallResponse) {
	none := devicemodel.Model{}
	deny := func(r scaleapi.ScaleCallResponse) (*sessionCtx, *scaleapi.ScaleCallResponse) { return nil, &r }
	id := f.Get("sessionid")
	if id == "" {
		return deny(fail(none, 403, scaleproto.TextInvalidSession))
	}
	sess, err := c.s.c.Store.Session(c.ctx, c.s.c.HashToken(id), c.now)
	if errors.Is(err, yowstore.ErrNotFound) {
		return deny(fail(none, 403, scaleproto.TextInvalidSession))
	}
	if err != nil {
		return deny(c.unavail(err, none))
	}
	if sess.AddrKey != "" && sess.AddrKey != c.addr && !(closedToo && sess.AddrKey == closedSession) {
		return deny(fail(none, 403, scaleproto.TextInvalidSession))
	}
	sc, err := c.s.c.Store.ScaleByDevice(c.ctx, sess.DeviceID)
	if errors.Is(err, yowstore.ErrNotFound) {
		return deny(fail(none, 403, scaleproto.TextInvalidSession))
	}
	if err != nil {
		return deny(c.unavail(err, none))
	}
	dev, err := c.s.c.Members.Device(c.ctx, sc.DeviceID)
	if errors.Is(err, yowstore.ErrNotFound) {
		return deny(fail(none, 403, scaleproto.TextInvalidSession))
	}
	if err != nil {
		return deny(c.unavail(err, none))
	}
	model, ok := devicemodel.Lookup(sc.Model)
	if !ok || !dev.Enabled {
		return deny(fail(none, 403, scaleproto.TextInvalidSession))
	}
	return &sessionCtx{scale: sc, dev: dev, model: model, captured: parseCaptured(sc.Captured), session: sess}, nil
}
