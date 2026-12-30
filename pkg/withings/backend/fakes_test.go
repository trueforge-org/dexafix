package scalebackend

import (
	"context"
	"errors"
	"net/url"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

var errBoom = errors.New("boom")

var t0 = time.Unix(1766000000, 0).UTC()

const (
	macText = "00:24:E4:AA:BB:CC"
	macKey  = "0024E4AABBCC"
	secret  = "0123456789abcdef-secret"
)

// faults makes the named calls of the fakes fail.
type faults struct {
	mu sync.Mutex
	on map[string]error
}

func (f *faults) set(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.on == nil {
		f.on = map[string]error{}
	}
	f.on[name] = errBoom
}

func (f *faults) err(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.on[name]
}

type fakeStore struct {
	*faults
	scales    map[string]yowstore.Scale
	slots     []yowstore.Slot
	codes     []yowstore.Code            // oldest first
	sessions  map[string]yowstore.Session
	consumed  int
	raceLost  bool
	ecg       []yowstore.ECGResult
	nextECGID int64
}

func (s *fakeStore) ScaleByMAC(_ context.Context, mac string) (yowstore.Scale, error) {
	if err := s.err("ScaleByMAC"); err != nil {
		return yowstore.Scale{}, err
	}
	sc, ok := s.scales[mac]
	if !ok {
		return sc, yowstore.ErrNotFound
	}
	return sc, nil
}

func (s *fakeStore) ScaleByDevice(_ context.Context, id int64) (yowstore.Scale, error) {
	if err := s.err("ScaleByDevice"); err != nil {
		return yowstore.Scale{}, err
	}
	for _, sc := range s.scales {
		if sc.DeviceID == id {
			return sc, nil
		}
	}
	return yowstore.Scale{}, yowstore.ErrNotFound
}

func (s *fakeStore) ListSlots(context.Context, int64) ([]yowstore.Slot, error) {
	if err := s.err("ListSlots"); err != nil {
		return nil, err
	}
	return s.slots, nil
}

func (s *fakeStore) UpdateFMSent(_ context.Context, _ int64, id int, history string) error {
	if err := s.err("UpdateFMSent"); err != nil {
		return err
	}
	for i := range s.slots {
		if s.slots[i].YOWUserID == id {
			s.slots[i].FMSent = history
			return nil
		}
	}
	return yowstore.ErrNotFound
}

func (s *fakeStore) UpdateReference(_ context.Context, _ int64, id int, ref string) error {
	if err := s.err("UpdateReference"); err != nil {
		return err
	}
	for i := range s.slots {
		if s.slots[i].YOWUserID == id {
			s.slots[i].Reference = ref
		}
	}
	return nil
}

func (s *fakeStore) IssueCode(_ context.Context, addr, code string, now time.Time, _ time.Duration, perAddr int) error {
	if err := s.err("IssueCode"); err != nil {
		return err
	}
	n := 0
	for _, c := range s.codes {
		if c.AddrKey == addr {
			n++
		}
	}
	if n >= perAddr {
		return yowstore.ErrTooManyCodes
	}
	s.codes = append(s.codes, yowstore.Code{AddrKey: addr, Code: code, IssuedAt: now})
	return nil
}

func (s *fakeStore) LiveCodes(_ context.Context, now time.Time, ttl time.Duration) ([]yowstore.Code, error) {
	if err := s.err("LiveCodes"); err != nil {
		return nil, err
	}
	var out []yowstore.Code
	for _, c := range s.codes {
		if now.Sub(c.IssuedAt) < ttl {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].IssuedAt.After(out[j].IssuedAt) })
	return out, nil
}

func (s *fakeStore) ConsumeCode(_ context.Context, code string, _ time.Time, _ time.Duration) error {
	if err := s.err("ConsumeCode"); err != nil {
		return err
	}
	if s.raceLost {
		return yowstore.ErrNotFound
	}
	for i, c := range s.codes {
		if c.Code == code {
			s.codes = append(s.codes[:i], s.codes[i+1:]...)
			s.consumed++
			return nil
		}
	}
	return yowstore.ErrNotFound
}

func (s *fakeStore) CreateSession(_ context.Context, sess yowstore.Session, _ time.Time) error {
	if err := s.err("CreateSession"); err != nil {
		return err
	}
	s.sessions[sess.TokenHash] = sess
	return nil
}

func (s *fakeStore) Session(_ context.Context, hash string, now time.Time) (yowstore.Session, error) {
	if err := s.err("Session"); err != nil {
		return yowstore.Session{}, err
	}
	sess, ok := s.sessions[hash]
	if !ok || !sess.ExpiresAt.After(now) {
		return sess, yowstore.ErrNotFound
	}
	return sess, nil
}

func (s *fakeStore) DeleteSession(_ context.Context, hash string) error {
	if err := s.err("DeleteSession"); err != nil {
		return err
	}
	delete(s.sessions, hash)
	return nil
}

func (s *fakeStore) StageECGResult(_ context.Context, in yowstore.ECGResult) (yowstore.ECGResult, bool, error) {
	if err := s.err("StageECGResult"); err != nil {
		return yowstore.ECGResult{}, false, err
	}
	for i := range s.ecg {
		if s.ecg[i].DeviceID == in.DeviceID && s.ecg[i].ClaimedUserID == in.ClaimedUserID && s.ecg[i].MeasTime == in.MeasTime {
			return s.ecg[i], false, nil
		}
	}
	s.nextECGID++
	in.ID = s.nextECGID
	s.ecg = append(s.ecg, in)
	return in, true, nil
}

func (s *fakeStore) ECGResultByGrpID(_ context.Context, deviceID, grpid int64) (yowstore.ECGResult, error) {
	if err := s.err("ECGResultByGrpID"); err != nil {
		return yowstore.ECGResult{}, err
	}
	for _, r := range s.ecg {
		if r.ID == grpid && r.DeviceID == deviceID {
			return r, nil
		}
	}
	return yowstore.ECGResult{}, yowstore.ErrNotFound
}

func (s *fakeStore) MarkECGSignalReceived(_ context.Context, deviceID, id int64, at time.Time) error {
	if err := s.err("MarkECGSignalReceived"); err != nil {
		return err
	}
	for i := range s.ecg {
		if s.ecg[i].ID == id && s.ecg[i].DeviceID == deviceID {
			s.ecg[i].SignalReceivedAt = at
			return nil
		}
	}
	return yowstore.ErrNotFound
}

func (s *fakeStore) DeleteECGResult(_ context.Context, deviceID, id int64) error {
	if err := s.err("DeleteECGResult"); err != nil {
		return err
	}
	for i := range s.ecg {
		if s.ecg[i].ID == id && s.ecg[i].DeviceID == deviceID {
			s.ecg = append(s.ecg[:i], s.ecg[i+1:]...)
			return nil
		}
	}
	return nil
}

type fakeMembers struct {
	*faults
	devs    map[int64]Device
	members []Member
	touches []*int
}

func (m *fakeMembers) Device(_ context.Context, id int64) (Device, error) {
	if err := m.err("Device"); err != nil {
		return Device{}, err
	}
	d, ok := m.devs[id]
	if !ok {
		return d, yowstore.ErrNotFound
	}
	return d, nil
}

func (m *fakeMembers) Active(context.Context, int64) ([]Member, error) {
	if err := m.err("Active"); err != nil {
		return nil, err
	}
	return m.members, nil
}

func (m *fakeMembers) Touch(_ context.Context, _ int64, battery *int, _ time.Time) error {
	m.touches = append(m.touches, battery)
	return m.err("Touch")
}

type unattributedCall struct {
	in         bodyapi.UnattributedInput
	candidates []int64
}

type reconcileCall struct {
	user int64
	req  bodyapi.ReconcileRequest
}

type fakeReadings struct {
	*faults
	result       bodyapi.ImportResult
	reconciles   []reconcileCall
	unattributed []unattributedCall
	weight       float64
	weightOK     bool
}

func (r *fakeReadings) Healthy(context.Context) error { return r.err("Healthy") }

func (r *fakeReadings) Reconcile(_ context.Context, u int64, req bodyapi.ReconcileRequest) (bodyapi.ImportResult, error) {
	if err := r.err("Reconcile"); err != nil {
		return bodyapi.ImportResult{}, err
	}
	r.reconciles = append(r.reconciles, reconcileCall{u, req})
	return r.result, nil
}

func (r *fakeReadings) Unattributed(_ context.Context, _ int64, in bodyapi.UnattributedInput, c []int64) error {
	if err := r.err("Unattributed"); err != nil {
		return err
	}
	r.unattributed = append(r.unattributed, unattributedCall{in, c})
	return nil
}

func (r *fakeReadings) LatestWeight(context.Context, int64) (float64, time.Time, bool, error) {
	if err := r.err("LatestWeight"); err != nil {
		return 0, time.Time{}, false, err
	}
	return r.weight, t0.Add(-time.Hour), r.weightOK, nil
}

type fakeFailures struct {
	counts  map[string]int
	resets  []string
	blocked map[string]bool
}

func (f *fakeFailures) Blocked(_ context.Context, key string, max int) bool {
	return f.blocked[key] || f.counts[key] >= max
}
func (f *fakeFailures) Attempt(_ context.Context, key string, max int) bool {
	f.counts[key]++
	return !f.blocked[key] && f.counts[key] <= max
}
func (f *fakeFailures) Fail(_ context.Context, key string) { f.counts[key]++ }
func (f *fakeFailures) Reset(_ context.Context, key string) {
	f.resets = append(f.resets, key)
	delete(f.counts, key)
}

type fakeLimits struct {
	deny bool
	used int // what was taken and not given back
}

func (l *fakeLimits) Allow(_ context.Context, _ string, n, _ int, _ time.Duration) bool {
	if !l.deny {
		l.used += n
	}
	return !l.deny
}

type fakeAudit struct{ events []Event }

func (a *fakeAudit) Record(_ context.Context, e Event) { a.events = append(a.events, e) }

// rig is a Service over fakes, with one WBS13 scale (device 7, owner "Bathroom").
type rig struct {
	t        *testing.T
	svc      *Service
	st       *fakeStore
	mem      *fakeMembers
	rd       *fakeReadings
	fl       *fakeFailures
	lim      *fakeLimits
	aud      *fakeAudit
	faults   *faults
	settings Settings
	now      time.Time
	verified int
	randBuf  []byte
}

func newRig(t *testing.T) *rig {
	t.Helper()
	fa := &faults{}
	r := &rig{
		t: t, faults: fa, now: t0, settings: Settings{Enabled: true},
		st: &fakeStore{faults: fa, scales: map[string]yowstore.Scale{
			macKey: {DeviceID: 7, MAC: macKey, Model: "WBS13", Secret: secret, FirmwareVersion: 103},
		}, sessions: map[string]yowstore.Session{}},
		mem: &fakeMembers{faults: fa, devs: map[int64]Device{7: {ID: 7, Label: "Bathroom", TimeZone: "Europe/Amsterdam", Enabled: true, CreatedAt: t0.Add(-48 * time.Hour)}}},
		rd:  &fakeReadings{faults: fa},
		fl:  &fakeFailures{counts: map[string]int{}, blocked: map[string]bool{}},
		lim: &fakeLimits{}, aud: &fakeAudit{},
	}
	r.mem.members = []Member{{UserID: 100, Name: "Alex", HeightCM: 180, Sex: 0, Birth: "1985-03-04", Timezone: "Europe/Amsterdam"}}
	r.st.slots = []yowstore.Slot{{DeviceID: 7, YOWUserID: 17, UserID: 100, ShortName: "ALX", Screens: "2,1,3", Reference: Reference(80, 0)}}
	r.build()
	return r
}

func (r *rig) build() {
	r.svc = New(Config{
		Store: r.st, Members: r.mem, Readings: r.rd, Failures: r.fl, Limits: r.lim, Audit: r.aud,
		Settings:  func(context.Context) Settings { return r.settings },
		HashToken: func(s string) string { return "h:" + s },
		Keyed:     func(s string) string { return "k:" + s },
		Clock:     func() time.Time { return r.now },
		Verify: func(m modelT, f formT, secret string, codes []string) (string, bool) {
			r.verified++
			return verifyLogin(m, f, secret, codes)
		},
	})
}

func values(kv ...string) []byte {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Add(kv[i], kv[i+1])
	}
	return []byte(v.Encode())
}

func (r *rig) do(path string, kv ...string) scaleapi.ScaleCallResponse {
	return r.from("203.0.113.9", path, kv...)
}

func (r *rig) from(addr, path string, kv ...string) scaleapi.ScaleCallResponse {
	r.t.Helper()
	return r.svc.Handle(context.Background(), scaleapi.ScaleCallRequest{Path: path, Form: values(kv...), ClientAddr: addr})
}

// signal sends a raw /v2/signal request: its query is form-encoded (like every other endpoint's),
// but body is given exactly as sent, never through values() (it is binary, not form pairs).
func (r *rig) signal(body []byte, kv ...string) scaleapi.ScaleCallResponse {
	r.t.Helper()
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Add(kv[i], kv[i+1])
	}
	return r.svc.Handle(context.Background(), scaleapi.ScaleCallRequest{
		Path: "/v2/signal", Query: v.Encode(), Form: body, ClientAddr: "203.0.113.9",
	})
}

// session makes a logged-in session for the scale and returns its id.
func (r *rig) session(id string) string {
	r.st.sessions["h:"+id] = yowstore.Session{TokenHash: "h:" + id, DeviceID: 7, ExpiresAt: r.now.Add(time.Hour)}
	return id
}
