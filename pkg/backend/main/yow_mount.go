package mainbackend

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/shared/tlsutil"
	"github.com/trueforge-org/dexafix/pkg/store"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalebackend "github.com/trueforge-org/dexafix/pkg/withings/backend"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
)

// This is the mount file of the YOW scale protocol in the main backend (design section 16.3): the
// only file of this package that imports them. It makes the adapters that the scale module needs
// (its ports), serves the gateway's endpoints behind the yow secret, and holds the YOW settings of
// the Admin page.

// YOWStores are the tables of the YOW module: Registry is SQL always; State (one-time codes and
// scale sessions) is the same SQL store, or Valkey.
type yowStores struct {
	yowstore.Registry
	yowstore.State
}

// The requests one scale address may make: a weigh-in is about nine.
const (
	yowScaleRate  = 10
	yowScaleBurst = 60
)

// yowFeature is the YOW module inside the backend.
type yowFeature struct {
	mats   *matFeature
	stores yowStores
	svc    *scalebackend.Service
	quota  *windowQuota
	rate   *edge.Limiter // requests per scale address
	bridge *bridgebackend.Broker
}

// WithYOW gives the backend the YOW tables: reg is the registry (SQL), state the one-time codes and
// scale sessions (the same SQL store, or Valkey with --valkey-url). Without it the gateway's door
// has no scale route.
func WithYOW(reg yowstore.Registry, state yowstore.State) Option {
	return func(s *Backend) {
		s.yow = &yowFeature{stores: yowStores{reg, state}, quota: &windowQuota{counts: map[string]*windowCount{}}, rate: &edge.Limiter{Rate: yowScaleRate, Burst: yowScaleBurst}}
	}
}

// initYow builds the scale service. It runs after the options, so that WithState has been applied.
func (s *Backend) initYow() {
	if s.yow == nil {
		return
	}
	s.initWSM02()
	s.yow.svc = scalebackend.New(scalebackend.Config{
		Store: s.yow.stores, Members: yowMembers{s}, Readings: yowReadings{s}, Failures: yowFailures{s},
		Limits: s.yow.quota, Audit: yowAudit{s},
		Settings: func(context.Context) scalebackend.Settings {
			y := s.cfg().yow
			return scalebackend.Settings{Enabled: y.enabled, BindAddress: y.bind}
		},
		HashToken: hashToken, Keyed: s.yowKeyed,
	})
	s.devices = yowDevices{s}
	s.initYowBridge()
}

func init() {
	auditLabels[scalebackend.AuditLoginFailed] = "YOW scale login failed"
	auditLabels[scalebackend.AuditUpload] = "YOW scale upload"
	noisyAudit[scalebackend.AuditLoginFailed] = true
}

// yowKeyed is a keyed hash for failure counters: the key cannot be enumerated from the database.
func (s *Backend) yowKeyed(v string) string {
	m := hmac.New(sha256.New, s.cookieKey)
	m.Write([]byte("dexa-fix yow failure key\x00" + v))
	return hex.EncodeToString(m.Sum(nil))
}

// internalAdminSaveFirmware saves how long firmware is kept.
func (s *Backend) internalAdminSaveFirmware(w http.ResponseWriter, r *http.Request, _ models.User) {
	if s.yow == nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	var in apiclient.FirmwareSettingsForm
	if !internalDecode(w, r, &in) {
		return
	}
	if in.Days < 0 || in.Days > maxSettingDays {
		adminMsg(w, "The number of days is between 0 and "+strconv.Itoa(maxSettingDays)+".")
		return
	}
	ctx := r.Context()
	if err := s.store.PutSetting(ctx, settingFirmwareDays, strconv.Itoa(in.Days)); err != nil {
		internalError(w, err)
		return
	}
	if err := s.reloadSettings(ctx); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditSettingChanged, "yow_firmware")
	adminMsg(w, "The firmware settings were saved.")
}

// ---- ports ----

type yowMembers struct{ s *Backend }

func (m yowMembers) Device(ctx context.Context, id int64) (scalebackend.Device, error) {
	d, err := m.s.store.GetSharedDevice(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return scalebackend.Device{}, yowstore.ErrNotFound
	}
	if err != nil {
		return scalebackend.Device{}, err
	}
	return scalebackend.Device{ID: d.ID, Label: d.Label, TimeZone: d.TimeZone, Enabled: d.Enabled, CreatedAt: d.CreatedAt}, nil
}

func (m yowMembers) Active(ctx context.Context, deviceID int64) ([]scalebackend.Member, error) {
	members, err := m.s.activeMembers(ctx, deviceID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []scalebackend.Member
	for _, id := range slices.Sorted(maps.Keys(members)) {
		u, err := m.s.store.GetUser(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		x := scalebackend.Member{UserID: u.ID, Name: strings.TrimSpace(u.FirstName + " " + u.LastName), Timezone: u.Timezone}
		if x.Name == "" {
			x.Name = u.Username
		}
		if u.HeightCm != nil {
			x.HeightCM = *u.HeightCm
		}
		if u.BirthDate != nil {
			x.Birth = u.BirthDate.UTC().Format("2006-01-02")
		}
		x.NoSex = u.Sex == ""
		if u.Sex == models.SexFemale {
			x.Sex = 1
		}
		out = append(out, x)
	}
	return out, nil
}

func (m yowMembers) Touch(ctx context.Context, deviceID int64, battery *int, at time.Time) error {
	return m.s.store.TouchSharedDevice(ctx, deviceID, battery, at)
}

type yowReadings struct{ s *Backend }

func (r yowReadings) Healthy(ctx context.Context) error { return r.s.body.health(ctx) }

func (r yowReadings) Reconcile(ctx context.Context, userID int64, req bodyapi.ReconcileRequest) (bodyapi.ImportResult, error) {
	u, err := r.s.store.GetUser(ctx, userID)
	if err != nil {
		return bodyapi.ImportResult{}, err
	}
	res, err := r.s.body.Reconcile(ctx, u, req)
	return res, yowRejected(err)
}

// yowRejected marks a refusal of the content, which the scale module does not send again.
func yowRejected(err error) error {
	if errors.As(err, &bodyInvalid{}) {
		return fmt.Errorf("%w: %w", scalebackend.ErrRejected, err)
	}
	return err
}

func (r yowReadings) Unattributed(ctx context.Context, deviceID int64, in bodyapi.UnattributedInput, candidates []int64) error {
	id, err := r.s.body.c.AddUnattributed(ctx, scalebackend.DeviceRef(deviceID), in)
	if err != nil {
		return yowRejected(bodyErr(err))
	}
	// A resend gets the id it got before, so the pointer may be there already.
	err = r.s.store.AddUnattributedRef(ctx, models.UnattributedRef{ID: id, DeviceID: deviceID, MeasuredAt: in.MeasuredAt, Candidates: candidates})
	if err != nil && !errors.Is(err, store.ErrExists) {
		return err
	}
	// The body service keeps only the newest groups of a device; the pointers go with them.
	return r.s.store.TrimUnattributedRefs(ctx, deviceID, store.MaxUnattributedPerScale)
}

func (r yowReadings) LatestWeight(ctx context.Context, userID int64) (float64, time.Time, bool, error) {
	u, err := r.s.store.GetUser(ctx, userID)
	if err != nil {
		return 0, time.Time{}, false, err
	}
	rs, _, err := r.s.body.Readings(ctx, u, bodyapi.Page{Limit: 20})
	if err != nil {
		return 0, time.Time{}, false, err
	}
	var kg float64
	var at time.Time
	limit := time.Now().Add(24 * time.Hour)
	for _, x := range rs {
		if x.WeightKg != nil && x.MeasuredAt.After(at) && x.MeasuredAt.Before(limit) {
			kg, at = *x.WeightKg, x.MeasuredAt
		}
	}
	return kg, at, !at.IsZero(), nil
}

type yowFailures struct{ s *Backend }

func (f yowFailures) Blocked(ctx context.Context, key string, max int) bool {
	return f.s.limiter.blockedWithin(ctx, key, max, scalebackend.FailureWindow)
}
func (f yowFailures) Attempt(ctx context.Context, key string, max int) bool {
	return f.s.limiter.attemptWithin(ctx, key, max, scalebackend.FailureWindow)
}
func (f yowFailures) Fail(ctx context.Context, key string)  { f.s.limiter.Fail(ctx, key) }
func (f yowFailures) Reset(ctx context.Context, key string) { f.s.limiter.Reset(ctx, key) }

type yowAudit struct{ s *Backend }

func (a yowAudit) Record(ctx context.Context, e scalebackend.Event) {
	if noisyAudit[e.Action] {
		// One entry per address (IPv6 by its /64), whichever scale or MAC it tried: failed logins
		// name made-up scales too, and one entry per MAC would let them fill the log.
		if ok, _ := a.s.auditNoise.allow(e.Action+"|"+scalebackend.AddrKey(e.Addr), time.Now()); !ok {
			return
		}
	}
	ev := models.AuditEvent{Action: e.Action, Detail: strings.TrimSpace(fmt.Sprintf("device=%d %s", e.DeviceID, e.Detail)), IP: e.Addr}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := a.s.store.AddAuditEvent(ctx, &ev); err != nil {
		log.Error().Err(err).Str("action", e.Action).Msg("audit log write failed")
	}
}

// windowQuota counts what a device did within a window, in this process. The daily quota of groups
// is a protection against a runaway scale, not state that must agree across processes: the counters
// of the other limits are in the database or Valkey.
type windowQuota struct {
	mu     sync.Mutex
	counts map[string]*windowCount
}

type windowCount struct {
	start time.Time
	n     int
}

func (q *windowQuota) Allow(_ context.Context, key string, n, max int, per time.Duration) bool {
	now := time.Now()
	q.mu.Lock()
	defer q.mu.Unlock()
	c := q.counts[key]
	if c == nil || now.Sub(c.start) >= per {
		c = &windowCount{start: now}
		q.counts[key] = c
	}
	if n > 0 && c.n+n > max {
		return false
	}
	c.n = nonNegative(c.n + n)
	return true
}

func nonNegative(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

// ---- the gateway's endpoints ----

const maxYowCall = 512 << 10 // the form is at most 128 KiB, and JSON encodes bytes as base64

func (s *Backend) yowMountRoutes(mux *http.ServeMux, p string) {
	s.mountWSM02(mux)
	s.mountSleepLive(mux)
	mux.HandleFunc("POST "+p+"/scale", s.yowScale)
	mux.HandleFunc("GET "+p+"/config", s.yowConfig)
	mux.HandleFunc("POST "+p+"/heartbeat", s.yowHeartbeat)
	mux.HandleFunc("POST "+p+"/unsupported-calls", s.yowUnsupportedIngest)
}

func (s *Backend) yowScale(w http.ResponseWriter, r *http.Request) {
	if !s.yow.svc.Enabled(r.Context()) {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	var in scaleapi.ScaleCallRequest
	if err := decodeLimited(w, r, maxYowCall, &in); err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid request")
		return
	}
	internalJSON(w, http.StatusOK, s.yowHandle(r.Context(), in))
}

// yowHandle admits a scale request as outside traffic (design P7): a rate per scale address, not per
// gateway, and a place in the budget the public API has, which is at most half of the database
// connections. A refusal is an answer for the scale, which tries again later.
func (s *Backend) yowHandle(ctx context.Context, in scaleapi.ScaleCallRequest) scaleapi.ScaleCallResponse {
	refused := func(status int, text string) scaleapi.ScaleCallResponse {
		rep := scaleproto.BareErrorReply(devicemodel.Model{}, status, text)
		return scaleapi.ScaleCallResponse{Status: rep.Status, Body: rep.Body}
	}
	if !s.yow.rate.Allow(scalebackend.AddrKey(in.ClientAddr)) {
		return refused(http.StatusTooManyRequests, "too many requests")
	}
	release, ok := s.publicGate().Acquire(ctx)
	if !ok {
		return refused(http.StatusServiceUnavailable, "service unavailable")
	}
	defer release()
	// The scale site can be a catch-all. Never process a named mat site as a scale.
	if s.yow.mats != nil && in.Host != "" {
		cfg, err := s.wsm02Config(ctx)
		if err != nil {
			return refused(http.StatusServiceUnavailable, "service unavailable")
		}
		if cfg.Host != "" && strings.EqualFold(matHost(cfg.Host), matHost(in.Host)) {
			return refused(http.StatusNotFound, scaleproto.TextNotFound)
		}
	}
	return s.yow.svc.Handle(ctx, in)
}

func (s *Backend) yowConfig(w http.ResponseWriter, r *http.Request) {
	l := s.cfg()
	cfg := scaleapi.GatewayConfig{WSM02: l.wsm02.Config, Enabled: l.yow.enabled, Host: l.yow.host, ProxyProtocol: l.proxyProtocol,
		ObserveUnsupported: l.yow.observeUnsupported, IncludeUnverified: l.yow.observeUnverified}
	var hosts []string
	for _, h := range l.yow.deviceHosts {
		if h != "" {
			hosts = append(hosts, h)
		}
	}
	slices.Sort(hosts)
	cfg.DeviceHosts = slices.Compact(hosts)
	if l.yow.cert != "" && l.yow.key != "" {
		cfg.TLSCert, cfg.TLSKey = l.yow.cert, l.yow.key
	}
	for _, p := range l.trusted {
		cfg.TrustedProxies = append(cfg.TrustedProxies, p.String())
	}
	internalJSON(w, http.StatusOK, cfg)
}

func (s *Backend) yowHeartbeat(w http.ResponseWriter, r *http.Request) {
	var in scaleapi.Heartbeat
	if err := decodeLimited(w, r, 4<<10, &in); err != nil || len(in.Addr) > 128 || len(in.Version) > 64 {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid heartbeat")
		return
	}
	// The gateway is listed with the workers on the Admin page, by its address.
	if err := s.store.TouchWorker(r.Context(), "yow-gateway:"+in.Addr, nil, in.Version, time.Now()); err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func decodeLimited(w http.ResponseWriter, r *http.Request, max int64, v any) error {
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, max)).Decode(v)
}

// ---- maintenance ----

// purgeYow drops the expired one-time codes, scale sessions and bridge invitations.
func (s *Backend) purgeYow(ctx context.Context, now time.Time) {
	if s.yow == nil {
		return
	}
	s.purgeWSM02(ctx, now)
	s.yowRequeueCaptures(ctx)
	if _, err := s.yow.stores.PurgeExpired(ctx, now, scalebackend.CodeTTL); err != nil && ctx.Err() == nil {
		log.Error().Err(err).Msg("purge YOW codes and sessions")
	}
	if _, err := s.yow.stores.PurgeInvitations(ctx, now); err != nil && ctx.Err() == nil {
		log.Error().Err(err).Msg("purge YOW invitations")
	}
	s.purgeUnsupportedCalls(ctx, now)
}

// yowRemoveUser takes a deleted user off every scale they had a slot on.
func (s *Backend) yowRemoveUser(ctx context.Context, userID int64) {
	if s.yow == nil {
		return
	}
	s.removeWSM02User(ctx, userID)
	slots, err := s.yow.stores.SlotsOfUser(ctx, userID)
	if err != nil {
		log.Warn().Err(err).Int64("user", userID).Msg("could not look up the scale slots of a deleted user")
		return
	}
	for _, sl := range slots {
		if err := (yowDevices{s}).RemoveMember(ctx, sl.DeviceID, userID); err != nil {
			log.Warn().Err(err).Int64("device", sl.DeviceID).Msg("could not remove the slot of a deleted user")
		}
	}
}

// ---- what the shared devices tell the scales (deviceHooks) ----

type yowDevices struct{ s *Backend }

func (y yowDevices) DeviceID(ctx context.Context, deviceID int64) (string, error) {
	sc, err := y.s.yow.stores.ScaleByDevice(ctx, deviceID)
	return sc.MAC, yowNotFound(err)
}

func (y yowDevices) Slots(ctx context.Context, deviceID int64) (map[int64]deviceSlot, error) {
	slots, err := y.s.yow.stores.ListSlots(ctx, deviceID)
	out := make(map[int64]deviceSlot, len(slots))
	for _, sl := range slots {
		out[sl.UserID] = deviceSlot{ShortName: sl.ShortName, Screens: sl.Screens, BodyType: sl.BodyType, Pacemaker: sl.Pacemaker}
	}
	return out, err
}

func (y yowDevices) BodyTypes(ctx context.Context, deviceID int64) (bool, error) {
	sc, err := y.s.yow.stores.ScaleByDevice(ctx, deviceID)
	m, _ := devicemodel.Lookup(sc.Model) // no scale: no model, and so no body types
	if errors.Is(err, yowstore.ErrNotFound) {
		err = nil
	}
	return m.BodyTypes, err
}

func (y yowDevices) Pacemakers(ctx context.Context, deviceID int64) (bool, error) {
	sc, err := y.s.yow.stores.ScaleByDevice(ctx, deviceID)
	m, _ := devicemodel.Lookup(sc.Model)
	if errors.Is(err, yowstore.ErrNotFound) {
		err = nil
	}
	return m.Features, err
}

// shortName makes up a free short name from a person's name: up to three letters or digits.
func shortName(u models.User, used map[string]bool) string {
	var letters []byte
	for _, c := range []byte(strings.ToUpper(userDisplayName(u) + u.Username)) {
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			letters = append(letters, c)
		}
	}
	base := string(letters[:min(len(letters), 3)])
	for n := 1; base == "" || used[base]; n++ { // at most 8 slots: a few tries
		base = string(letters[:min(len(letters), 1)]) + strconv.Itoa(n)
	}
	return base
}

// withReference starts a new slot with the person's latest weight, so the scale recognises them.
func (y yowDevices) withReference(ctx context.Context, sl *yowstore.Slot) {
	kg, at, ok, err := yowReadings{y.s}.LatestWeight(ctx, sl.UserID)
	if err != nil { // the next login tries again
		log.Warn().Err(err).Int64("user", sl.UserID).Msg("could not read the latest weight of a person on a scale")
	} else if ok {
		sl.Reference = scalebackend.Reference(kg, at.Unix())
	}
}

// slotNumbers are the numbers of the slots.
func slotNumbers(slots []yowstore.Slot) []int {
	out := make([]int, len(slots))
	for i, sl := range slots {
		out[i] = sl.YOWUserID
	}
	return out
}

// full says whether the scale has no place for another slot: captured people who are on none count.
func full(model devicemodel.Model, stored string, slots []yowstore.Slot) bool {
	return len(slots)+len(scalebackend.KeptIDs(model, stored, slotNumbers(slots))) >= yowstore.MaxSlots
}

// newSlot is a slot for u next to the others: the lowest number that is free and not a captured
// person's (in reserved), and a free short name.
func (y yowDevices) newSlot(deviceID int64, u models.User, others []yowstore.Slot, reserved []int) yowstore.Slot {
	ids, names := map[int]bool{}, map[string]bool{}
	for _, id := range reserved {
		ids[id] = true
	}
	for _, o := range others {
		ids[o.YOWUserID], names[o.ShortName] = true, true
	}
	n := 1
	for ids[n] {
		n++
	}
	return yowstore.Slot{DeviceID: deviceID, YOWUserID: n, UserID: u.ID, ShortName: shortName(u, names)}
}

// update changes the slots of a device in one step of the YOW store.
func (y yowDevices) update(ctx context.Context, deviceID int64, change func([]yowstore.Slot) ([]yowstore.Slot, error)) error {
	if err := y.s.yow.stores.UpdateSlots(ctx, deviceID, change); err != nil {
		return err
	}
	y.s.yow.svc.InvalidateRoster(deviceID)
	return nil
}

func hasSlot(slots []yowstore.Slot, userID int64) int {
	return slices.IndexFunc(slots, func(sl yowstore.Slot) bool { return sl.UserID == userID })
}

// referenceFor is the recognition weight a new slot of u starts with. It is read before the slots
// are changed: nothing may wait for the body service inside that transaction.
func (y yowDevices) referenceFor(ctx context.Context, u models.User) string {
	sl := yowstore.Slot{UserID: u.ID}
	y.withReference(ctx, &sl)
	return sl.Reference
}

func (y yowDevices) AddMember(ctx context.Context, deviceID int64, u models.User) error {
	if mat, err := y.s.isWSM02(ctx, deviceID); mat || err != nil {
		return err
	} // joining does not grant sleep consent
	slots, err := y.s.yow.stores.ListSlots(ctx, deviceID)
	if err != nil {
		return err
	}
	y.s.yow.svc.InvalidateRoster(deviceID) // the member is on the roster from now
	sc, err := y.s.yow.stores.ScaleByDevice(ctx, deviceID)
	if err != nil {
		return yowNotFound(err)
	}
	model, _ := devicemodel.Lookup(sc.Model) // enrolment only stores a known model
	reserved := scalebackend.KeptIDs(model, sc.Captured, nil)
	if full(model, sc.Captured, slots) || hasSlot(slots, u.ID) >= 0 {
		return nil
	}
	reference := y.referenceFor(ctx, u)
	return y.update(ctx, deviceID, func(slots []yowstore.Slot) ([]yowstore.Slot, error) {
		if full(model, sc.Captured, slots) || hasSlot(slots, u.ID) >= 0 {
			return slots, nil
		}
		sl := y.newSlot(deviceID, u, slots, reserved)
		sl.Reference = reference
		return append(slots, sl), nil
	})
}

func (y yowDevices) RemoveMember(ctx context.Context, deviceID, userID int64) error {
	if mat, err := y.s.isWSM02(ctx, deviceID); err != nil {
		return err
	} else if mat {
		return y.s.closeWSM02Sleeper(ctx, deviceID, userID)
	}
	var removed []int
	err := y.update(ctx, deviceID, func(slots []yowstore.Slot) ([]yowstore.Slot, error) {
		removed = nil
		return slices.DeleteFunc(slots, func(sl yowstore.Slot) bool {
			if sl.UserID == userID {
				removed = append(removed, sl.YOWUserID)
			}
			return sl.UserID == userID
		}), nil
	})
	if err != nil {
		return yowNotFound(err)
	}
	return y.s.yowForgetCaptured(ctx, deviceID, removed)
}

func (y yowDevices) LeftOut(ctx context.Context, deviceID int64) (map[int64]string, error) {
	if y.s.yow == nil { // without the YOW tables there is no scale to be left off
		return nil, nil
	}
	return y.s.yow.svc.LeftOut(ctx, deviceID)
}

// errSlotRefused stops a change of slots that has a message for the person.
var errSlotRefused = errors.New("the slot is refused")

func (y yowDevices) SetSlot(ctx context.Context, deviceID int64, u models.User, in deviceSlot) (string, error) {
	sc, err := y.s.yow.stores.ScaleByDevice(ctx, deviceID)
	if err != nil {
		return "", yowNotFound(err)
	}
	slots, err := y.s.yow.stores.ListSlots(ctx, deviceID)
	if err != nil {
		return "", err
	}
	var reference string
	if hasSlot(slots, u.ID) < 0 {
		reference = y.referenceFor(ctx, u)
	}
	model, _ := devicemodel.Lookup(sc.Model) // enrolment only stores a known model
	var refusal string
	err = y.update(ctx, deviceID, func(slots []yowstore.Slot) ([]yowstore.Slot, error) {
		i := hasSlot(slots, u.ID)
		if i < 0 {
			if full(model, sc.Captured, slots) {
				refusal = "A scale has room for at most 8 people."
				return nil, errSlotRefused
			}
			sl := y.newSlot(deviceID, u, slots, scalebackend.KeptIDs(model, sc.Captured, nil))
			sl.Reference = reference
			slots, i = append(slots, sl), len(slots)
		}
		slots[i].ShortName, slots[i].Screens, slots[i].BodyType, slots[i].Pacemaker = in.ShortName, in.Screens, in.BodyType, in.Pacemaker
		all := make([]scalebackend.SlotInput, len(slots))
		for k, sl := range slots {
			all[k] = scalebackend.SlotInput{YOWUserID: sl.YOWUserID, UserID: sl.UserID, ShortName: sl.ShortName, Screens: sl.Screens, BodyType: sl.BodyType, Pacemaker: sl.Pacemaker}
		}
		checked, err := scalebackend.CheckSlotsWithCapture(model, deviceID, all, sc.Captured)
		if err != nil {
			refusal = err.Error()
			return nil, errSlotRefused
		}
		for k := range checked {
			checked[k].Reference = slots[k].Reference
			checked[k].FMSent = slots[k].FMSent
		}
		return checked, nil
	})
	if errors.Is(err, errSlotRefused) {
		return refusal, nil
	}
	return "", err
}

func (y yowDevices) ReadingsChanged(ctx context.Context, userIDs ...int64) {
	for _, id := range userIDs {
		slots, err := y.s.yow.stores.SlotsOfUser(ctx, id)
		if err != nil {
			log.Warn().Err(err).Int64("user", id).Msg("could not look up the scale slots of a person")
			continue
		}
		for _, sl := range slots {
			y.s.yow.svc.RefreshReference(ctx, sl.DeviceID, sl.YOWUserID, id)
		}
	}
}

// ---- settings ----

// yowSettings are the YOW settings in force.
type yowSettings struct {
	enabled, bind                         bool
	observeUnsupported, observeUnverified bool
	host, origin                          string
	cert, key                             string            // in use
	saved                                 [2]string         // the certificate and key an administrator stored, in use or not
	defaultCert                           bool              // the default certificate, issued by secrets init, is in use
	deviceHosts                           map[string]string // host name per device model, see yow_device_hosts.go
	firmwareDays                          int               // for how long firmware is kept; 0 is without end
	// firmwareClientCerts are the administrator-supplied TLS client certificates for a firmware lookup
	// that needs one (yowprofile.Profile.RequiresClientCert), keyed by our model name. None ship with
	// the server: a real scale's client identity is not in any public firmware image.
	firmwareClientCerts map[string]clientIdentity
}

func (s *Backend) loadYowSettings(ctx context.Context) (y yowSettings, err error) {
	get := func(name string) string {
		if err != nil {
			return ""
		}
		var v string
		v, err = s.settingValue(ctx, name)
		return v
	}
	y.enabled, y.bind = get(settingYowEnabled) == valueEnabled, get(settingYowBind) == valueEnabled
	y.observeUnsupported = get(settingYowUnsupportedCalls) == valueEnabled
	y.observeUnverified = y.observeUnsupported && get(settingYowUnsupportedUnverified) == valueEnabled
	y.host, y.origin, y.cert, y.key = get(settingYowHost), get(settingYowOrigin), get(settingYowCert), get(settingYowKey)
	y.saved = [2]string{y.cert, y.key}
	choice := get(settingYowDefaultCert)
	if _, p, _ := s.issued.get(); p.cert != nil && (choice == valueEnabled || choice == "" && (y.cert == "" || y.key == "")) {
		y.cert, y.key, y.defaultCert = p.certPEM, p.keyPEM, true
	}
	if err != nil {
		return y, err
	}
	if y.deviceHosts, err = s.deviceHostsSetting(ctx); err != nil {
		return y, err
	}
	y.firmwareDays, err = s.settingDays(ctx, settingFirmwareDays, defaultFirmwareDays)
	if err != nil {
		return y, err
	}
	v, err := s.settingValue(ctx, settingFirmwareClientCerts)
	if err != nil {
		return y, err
	}
	y.firmwareClientCerts, err = decodeFirmwareClientCerts(v)
	if err != nil {
		log.Warn().Err(err).Msg("ignoring the stored firmware client certificates")
		y.firmwareClientCerts, err = map[string]clientIdentity{}, nil
	}
	return y, err
}

func (s *Backend) yowView() apiclient.YOWView {
	if s.yow == nil {
		return apiclient.YOWView{}
	}
	y := s.cfg().yow
	v := apiclient.YOWView{Available: true, Enabled: y.enabled, Host: y.host, BindAddress: y.bind, PublicOrigin: y.origin,
		FirmwareDays: y.firmwareDays, DeviceHostModels: devicemodel.HostModels()}
	describe := func(i *tlsutil.Info) string { return i.Subject + ", expires " + i.NotAfter.UTC().Format("2006-01-02") }
	if _, p, _ := s.issued.get(); p.cert != nil {
		v.DefaultInfo, v.DefaultCert = describe(p.info), y.defaultCert
	}
	if y.saved[0] != "" && y.saved[1] != "" {
		v.CertSaved = true
		if _, info, err := tlsutil.Parse(y.saved[0], y.saved[1]); err == nil {
			v.CertInfo = describe(info)
		} else {
			v.CertInfo = err.Error()
		}
	}
	var certNames []string
	if _, info, err := tlsutil.Parse(y.cert, y.key); err == nil {
		certNames = info.Names
	}
	for _, m := range slices.Sorted(maps.Keys(y.deviceHosts)) {
		h := y.deviceHosts[m]
		v.DeviceHosts = append(v.DeviceHosts, apiclient.DeviceHost{Model: m, Host: h, InDefaultCert: certNamesHost(certNames, h)})
	}
	return v
}

var yowHostRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]{1,5})?$`)

// maxYowRecord is the biggest handshake record a scale accepts (design section 2).
const maxYowRecord = 4096

// checkYowCertificate refuses a certificate a scale could not use: it makes a TLS handshake with it
// on the loopback, with the settings of the YOW listener, and holds it to the limits of a scale (a
// P-256 key and handshake records of at most 4096 bytes), as `dexafix tls-check` does.
func checkYowCertificate(cert *tls.Certificate) error {
	ln := must.Value(net.Listen("tcp", "127.0.0.1:0")) // the loopback is always there
	defer ln.Close()
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12, Certificates: []tls.Certificate{*cert},
		CipherSuites:     []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256},
		CurvePreferences: []tls.CurveID{tls.CurveP256},
	}
	go func() {
		if c, err := ln.Accept(); err == nil { // an error means the check is over already
			defer c.Close()
			_ = tls.Server(c, cfg).Handshake() // the client reports what went wrong
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rep, err := tlsutil.Check(ctx, ln.Addr().String(), tlsutil.CheckOptions{MaxRecord: maxYowRecord})
	if err != nil {
		return errors.New("The certificate cannot be used for a scale: it needs an ECDSA P-256 key (the handshake failed).")
	}
	if len(rep.Problems) > 0 {
		return errors.New("The certificate does not suit a scale: " + strings.Join(rep.Problems, "; ") + ".")
	}
	return nil
}

func validYowOrigin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	return u.Scheme + "://" + u.Host, true
}

func (s *Backend) internalAdminSaveYow(w http.ResponseWriter, r *http.Request, _ models.User) {
	if s.yow == nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	var in apiclient.YOWForm
	if !internalDecode(w, r, &in) {
		return
	}
	ctx := r.Context()
	host, origin := strings.TrimSpace(in.Host), strings.TrimSpace(in.PublicOrigin)
	if host != "" && (len(host) > 253 || !yowHostRE.MatchString(host)) {
		adminMsg(w, "The YOW host is a host name or an address, with an optional port, and no scheme or path.")
		return
	}
	if origin != "" {
		o, ok := validYowOrigin(origin)
		if !ok {
			adminMsg(w, "The public origin is an address like https://yow.example.com, with no path.")
			return
		}
		origin = o
	}
	// The gateway answers only the YOW host; a bridge that connects to another origin gets 403.
	name, _, _ := strings.Cut(host, ":")
	if name != "" && origin != "" {
		if u, err := url.Parse(origin); err == nil && !strings.EqualFold(u.Hostname(), name) {
			adminMsg(w, "The public origin must use the same host name as the YOW host, or leave the YOW host empty.")
			return
		}
	}
	devices, err := s.deviceHostsSetting(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	if hostClashes(name, devices) || originClashes(origin, devices) {
		adminMsg(w, deviceHostConflict)
		return
	}
	cert, key := strings.TrimSpace(in.CertPEM), strings.TrimSpace(in.KeyPEM)
	change := cert != "" || key != ""
	_, defaultPair, _ := s.issued.get()
	if change && !in.ClearCert && in.DefaultCert && defaultPair.cert != nil {
		adminMsg(w, "Turn off the default self-signed certificate to use your own.")
		return
	}
	if change && !in.ClearCert {
		c, _, err := tlsutil.Parse(cert, key)
		if err != nil {
			adminMsg(w, "The YOW certificate: "+err.Error())
			return
		}
		if err := checkYowCertificate(c); err != nil {
			adminMsg(w, err.Error())
			return
		}
	}
	onOff := func(on bool) string {
		if on {
			return valueEnabled
		}
		return valueDisabled
	}
	puts := []struct{ name, value string }{
		{settingYowEnabled, onOff(in.Enabled)}, {settingYowBind, onOff(in.BindAddress)}, {settingYowHost, host}, {settingYowOrigin, origin},
	}
	if defaultPair.cert != nil { // the page shows the choice only then
		puts = append(puts, struct{ name, value string }{settingYowDefaultCert, onOff(in.DefaultCert)})
	}
	switch {
	case in.ClearCert:
		puts = append(puts, struct{ name, value string }{settingYowCert, ""}, struct{ name, value string }{settingYowKey, ""})
	case change:
		puts = append(puts, struct{ name, value string }{settingYowCert, cert}, struct{ name, value string }{settingYowKey, key})
	}
	for _, p := range puts {
		if err := s.putOrClear(ctx, p.name, p.value); err != nil {
			internalError(w, err)
			return
		}
	}
	if err := s.reloadSettings(ctx); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditSettingChanged, "yow")
	adminMsg(w, "YOW settings saved. The gateway picks them up within 30 seconds.")
}
