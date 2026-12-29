// Package matoa is the server-side authority for the Sleep mat's firmware updates over HTTP
// (WSM02 build 103 and newer). It stages a verified, pinned patched build for a mat, offers it in
// the /session reply at most three times while the bed is empty, serves the image with HEAD, GET
// and byte ranges on /fw/<token>, keeps an expiry with grace for a transfer under way, and decides
// from the mat's next currentfw whether the update was applied, rolled back or must be retried.
//
// The wire contract is in docs/developer/38-wsm02-extras-protocol.md. The package does no I/O of
// its own: the clock, the bed-empty check and the token source are supplied by the caller, and
// replies are values the caller frames. It is bounded: at most Options.MaxStages staged mats, a
// bounded image cache and MaxImageBytes for each image. It is safe for concurrent use.
package matoa

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
)

// Protocol limits and defaults of a Service.
const (
	// Model is the only mat model firmware updates are for.
	Model = "WSM02"
	// KindPatched is the kind of an OpenThings build; a stock image is not an update target.
	KindPatched = "patched"
	// VerifiedPinned is the verification of an image whose bytes match a pinned build.
	VerifiedPinned = "pinned"

	// MaxOffers is how often one staged image is offered in a session reply.
	MaxOffers = 3
	// OfferLifetime is how long a staged image waits for its first download; one with a part
	// served within OfferGrace is kept until OfferGrace after the last served part.
	OfferLifetime = 2 * time.Hour
	OfferGrace    = 10 * time.Minute
	// TokenSize is the number of hex digits of an image token.
	TokenSize = 16
	// RetryAfter is the value of Retry-After on a 503 while the bed is occupied.
	RetryAfter = "120"
	// MaxImageBytes is the largest image the mat stages (0xfa000), the pinned profile's MaxSize.
	MaxImageBytes = 1024000

	DefaultMaxStages     = 64
	DefaultMaxImages     = 8
	DefaultMaxImageTotal = 8 << 20

	// buildFirstPatched and buildLastPatched are the patched builds; the stock image is 6201.
	buildFirstPatched = 100
	buildLastPatched  = 999

	tokenTries = 8
)

// Errors returned by the service.
var (
	ErrDevice      = errors.New("matoa: no device id")
	ErrModel       = errors.New("matoa: image is not for a WSM02 mat")
	ErrNotPinned   = errors.New("matoa: image is not verified and pinned")
	ErrKind        = errors.New("matoa: image is not a patched build")
	ErrBuild       = errors.New("matoa: target build is not a patched build")
	ErrImageSize   = errors.New("matoa: image is empty or too large")
	ErrImageHash   = errors.New("matoa: image SHA-256 does not match its bytes")
	ErrOffer       = matextras.ErrOffer
	ErrToken       = errors.New("matoa: cannot make a unique image token")
	ErrFull        = errors.New("matoa: too many staged updates")
	ErrBedOccupied = errors.New("matoa: someone is in the bed")
)

// Image is a firmware image to stage. Its fields are those of the stored firmware record
// (yowstore.Firmware: Model, Version as Build, Kind, Verified, SHA256 and Data), so the caller maps
// them directly. Only a verified, pinned patched build of Model is accepted, and its bytes are
// checked again against SHA256 and MaxImageBytes.
type Image struct {
	Model    string
	Build    int
	Kind     string
	Verified string
	SHA256   string
	Data     []byte
}

// Offer is what the syp object of the /session new reply carries beside utc. BLC holds the token,
// so do not log it.
type Offer struct {
	BLC  string `json:"blc"`
	SHA1 string `json:"sha1"`
	// Build and Token tie the offer to the staged target and its download route; they are not
	// sent to the mat in syp.
	Build int    `json:"-"`
	Token string `json:"-"`
}

// Outcome is the server's decision about a staged update when a mat checks in with currentfw.
type Outcome int

const (
	// OutcomeNone: this mat has no staged update.
	OutcomeNone Outcome = iota
	// OutcomeOffered: an offer is in Offer. RolledBack says a completed transfer did not become
	// currentfw, so this is a retry after a bootloader rollback or a boot that kept the old image.
	OutcomeOffered
	// OutcomeHeld: someone is in the bed; no offer is spent and the next empty-bed check-in gets it.
	OutcomeHeld
	// OutcomeApplied: currentfw is the target; the update is complete and the stage is cleared.
	OutcomeApplied
	// OutcomeExhausted: all MaxOffers offers were made without currentfw reaching the target; the
	// stage is cleared. RolledBack says a completed transfer had still not taken.
	OutcomeExhausted
	// OutcomeExpired: the stage outlived OfferLifetime (and OfferGrace after its last served part).
	OutcomeExpired
	// OutcomeNoDowngrade: the mat reports a newer patched build than the target, so no downgrade
	// is offered and the stage is cleared.
	OutcomeNoDowngrade
)

// String returns a short name for the outcome.
func (o Outcome) String() string {
	switch o {
	case OutcomeNone:
		return "none"
	case OutcomeOffered:
		return "offered"
	case OutcomeHeld:
		return "held"
	case OutcomeApplied:
		return "applied"
	case OutcomeExhausted:
		return "exhausted"
	case OutcomeExpired:
		return "expired"
	case OutcomeNoDowngrade:
		return "no_downgrade"
	default:
		return "unknown"
	}
}

// Result is Session's answer. Offer is set only for OutcomeOffered.
type Result struct {
	Offer   *Offer
	Outcome Outcome
	// Build is the staged target build the decision was made for (zero when none is staged).
	Build int
	// RolledBack reports a completed download whose next currentfw is not the target: the server
	// does not trust the download as applied and retries only while offers remain.
	RolledBack bool
}

// Nudge is the status 2555 decision for an authenticated request of a mat with a session.
type Nudge int

const (
	// NudgeNone: the reply keeps its normal status.
	NudgeNone Nudge = iota
	// NudgeReopen: no offer was delivered yet; answer 2555 once so the mat opens a session and
	// receives the offer.
	NudgeReopen
	// NudgeClose: an offer was delivered; answer 2555 once per offer so the mat closes or reopens
	// its session and starts the download.
	NudgeClose
)

// String returns a short name for the nudge.
func (n Nudge) String() string {
	switch n {
	case NudgeNone:
		return "none"
	case NudgeReopen:
		return "reopen"
	case NudgeClose:
		return "close"
	default:
		return "unknown"
	}
}

// Options configure a Service.
type Options struct {
	// Scheme and Host form the image address: scheme://host/fw/<token>?v=1. Scheme defaults to
	// "https"; Host (with a port when needed) is required to stage an image.
	Scheme string
	Host   string
	// BedEmpty reports whether both sides of the mat's bed are empty. It is called for staging,
	// for an offer and for a download before any byte was sent. Nil means not empty (fail closed).
	// It must not call back into the Service.
	BedEmpty func(deviceID int64) bool
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// NewToken makes a fresh 16 lower-case hex token; nil means crypto/rand. It must not call back
	// into the Service.
	NewToken func() string
	// MaxStages, MaxImages and MaxImageTotal bound the staged mats and the image cache
	// (DefaultMaxStages, DefaultMaxImages, DefaultMaxImageTotal).
	MaxStages, MaxImages, MaxImageTotal int
}

type cachedImage struct {
	sha256 string
	data   []byte
	refs   int
}

type stage struct {
	deviceID int64
	build    int
	token    string
	offer    Offer
	image    *cachedImage
	offers   int
	// bytesServed is how many image bytes were sent; completed is set when a served range reached
	// the last byte or the whole image was served.
	bytesServed int64
	completed   bool
	held        bool
	stagedAt    time.Time
	lastServed  time.Time
	lastBuild   int
	reopen      int
	close       int
}

func (st *stage) expired(now time.Time) bool {
	if now.Sub(st.stagedAt) <= OfferLifetime {
		return false
	}
	return st.lastServed.IsZero() || now.Sub(st.lastServed) >= OfferGrace
}

// Status is a snapshot of one staged update, for the administrator and for tests.
type Status struct {
	DeviceID     int64
	Build        int
	Token        string
	SHA256       string
	SHA1         string
	Size         int
	Offers       int
	MaxOffers    int
	BytesServed  int64
	Completed    bool
	Held         bool
	StagedAt     time.Time
	LastServed   time.Time
	ReopenNudges int
	CloseNudges  int
}

// Service is the staged update authority for the mats. It is safe for concurrent use.
type Service struct {
	o          Options
	mu         sync.Mutex
	stages     map[int64]*stage
	byToken    map[string]*stage
	images     map[string]*cachedImage
	imageBytes int
}

// New returns a Service with no staged updates.
func New(o Options) *Service {
	if o.Scheme == "" {
		o.Scheme = "https"
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.NewToken == nil {
		o.NewToken = randomToken
	}
	if o.MaxStages <= 0 {
		o.MaxStages = DefaultMaxStages
	}
	if o.MaxImages <= 0 {
		o.MaxImages = DefaultMaxImages
	}
	if o.MaxImageTotal <= 0 {
		o.MaxImageTotal = DefaultMaxImageTotal
	}
	return &Service{
		o:       o,
		stages:  map[int64]*stage{},
		byToken: map[string]*stage{},
		images:  map[string]*cachedImage{},
	}
}

// SetOrigin changes the scheme and host used for offers staged from now on. Offers already staged
// keep their address and token. An empty scheme means "https"; an empty host makes Stage fail closed.
func (s *Service) SetOrigin(scheme, host string) {
	if scheme == "" {
		scheme = "https"
	}
	s.mu.Lock()
	s.o.Scheme, s.o.Host = scheme, host
	s.mu.Unlock()
}

func randomToken() string {
	var b [TokenSize / 2]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read does not fail since Go 1.24
	return hex.EncodeToString(b[:])
}

func validToken(token string) bool {
	return len(token) == TokenSize && strings.Trim(token, "0123456789abcdef") == ""
}

func patched(build int) bool {
	return build >= buildFirstPatched && build <= buildLastPatched
}

func checkImage(img Image) error {
	switch {
	case img.Model != Model:
		return ErrModel
	case img.Verified != VerifiedPinned:
		return ErrNotPinned
	case img.Kind != KindPatched:
		return ErrKind
	case !patched(img.Build):
		return ErrBuild
	case len(img.Data) == 0 || len(img.Data) > MaxImageBytes:
		return ErrImageSize
	}
	sum := sha256.Sum256(img.Data)
	if !strings.EqualFold(img.SHA256, hex.EncodeToString(sum[:])) {
		return ErrImageHash
	}
	return nil
}

func (s *Service) bedEmpty(deviceID int64) bool {
	return s.o.BedEmpty != nil && s.o.BedEmpty(deviceID)
}

func (s *Service) removeLocked(st *stage) {
	delete(s.stages, st.deviceID)
	if s.byToken[st.token] == st {
		delete(s.byToken, st.token)
	}
	st.image.refs--
	if st.image.refs == 0 {
		delete(s.images, st.image.sha256)
		s.imageBytes -= len(st.image.data)
	}
}

func (s *Service) expireLocked(now time.Time) int {
	n := 0
	for _, st := range s.stages {
		if st.expired(now) {
			s.removeLocked(st)
			n++
		}
	}
	return n
}

func statusOf(st *stage) Status {
	return Status{
		DeviceID: st.deviceID, Build: st.build, Token: st.token,
		SHA256: st.image.sha256, SHA1: st.offer.SHA1, Size: len(st.image.data),
		Offers: st.offers, MaxOffers: MaxOffers, BytesServed: st.bytesServed,
		Completed: st.completed, Held: st.held, StagedAt: st.stagedAt,
		LastServed: st.lastServed, ReopenNudges: st.reopen, CloseNudges: st.close,
	}
}

// Stage replaces any staged update of the mat with img and a fresh token. It refuses an image that
// is not a verified, pinned patched build of Model, whose bytes do not match its SHA-256, or that
// is too large; a bed that is not empty; and a stage table or image cache that is full.
func (s *Service) Stage(deviceID int64, img Image) (Status, error) {
	if deviceID == 0 {
		return Status{}, ErrDevice
	}
	if err := checkImage(img); err != nil {
		return Status{}, err
	}
	if !s.bedEmpty(deviceID) {
		return Status{}, ErrBedOccupied
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	s.expireLocked(now)
	old := s.stages[deviceID]
	if old == nil && len(s.stages) >= s.o.MaxStages {
		return Status{}, ErrFull
	}
	hash := strings.ToLower(img.SHA256)
	cached := s.images[hash]
	if cached == nil {
		projectedImages, projectedBytes := len(s.images), s.imageBytes
		if old != nil && old.image.refs == 1 {
			projectedImages--
			projectedBytes -= len(old.image.data)
		}
		if projectedImages >= s.o.MaxImages || projectedBytes+len(img.Data) > s.o.MaxImageTotal {
			return Status{}, ErrFull
		}
	}
	var token string
	for range tokenTries {
		t := s.o.NewToken()
		if _, taken := s.byToken[t]; !taken && validToken(t) {
			token = t
			break
		}
	}
	if token == "" {
		return Status{}, ErrToken
	}
	offer, err := matextras.NewOffer(s.o.Scheme, s.o.Host, token, img.Data)
	if err != nil {
		return Status{}, ErrOffer
	}
	if cached == nil {
		cached = &cachedImage{sha256: hash, data: append([]byte(nil), img.Data...)}
		s.images[hash] = cached
		s.imageBytes += len(cached.data)
	}
	cached.refs++
	if old != nil {
		s.removeLocked(old)
	}
	st := &stage{
		deviceID: deviceID, build: img.Build, token: token, image: cached,
		offer:    Offer{BLC: offer.BLC, SHA1: offer.SHA1, Build: img.Build, Token: token},
		stagedAt: now,
	}
	s.stages[deviceID] = st
	s.byToken[token] = st
	return statusOf(st), nil
}

// Session is called when a mat logs in (or reports currentfw). It returns an offer when the mat's
// current build differs from the staged target, the bed is empty and fewer than MaxOffers offers
// were made. If currentfw is the target, the stage is cleared as applied. A newer patched build is
// never downgraded. A completed transfer whose currentfw is still not the target is reported as
// RolledBack and is retried while offers remain. The server, not the mat, makes these decisions.
func (s *Service) Session(deviceID int64, currentBuild int) Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stages[deviceID]
	if st == nil {
		return Result{Outcome: OutcomeNone}
	}
	now := s.o.Now()
	if st.expired(now) {
		s.removeLocked(st)
		return Result{Outcome: OutcomeExpired, Build: st.build}
	}
	if currentBuild == st.build {
		s.removeLocked(st)
		return Result{Outcome: OutcomeApplied, Build: st.build}
	}
	if patched(currentBuild) && currentBuild > st.build {
		s.removeLocked(st)
		return Result{Outcome: OutcomeNoDowngrade, Build: st.build}
	}
	rolledBack := st.completed && currentBuild != st.build
	if !s.bedEmpty(deviceID) {
		st.held = true
		return Result{Outcome: OutcomeHeld, Build: st.build, RolledBack: rolledBack}
	}
	st.held = false
	if st.offers >= MaxOffers {
		s.removeLocked(st)
		return Result{Outcome: OutcomeExhausted, Build: st.build, RolledBack: rolledBack}
	}
	st.offers++
	st.lastBuild = currentBuild
	offer := st.offer
	return Result{Offer: &offer, Outcome: OutcomeOffered, Build: st.build, RolledBack: rolledBack}
}

// Nudge decides whether an authenticated request of a mat's session is answered with status 2555
// instead of its normal status: once to make the mat open a session and receive the offer, and
// once per offer to make it close the session and start the download. A held offer spends no nudge
// until the bed is empty; a transfer that has begun is never nudged.
func (s *Service) Nudge(deviceID int64) Nudge {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stages[deviceID]
	if st == nil {
		return NudgeNone
	}
	if st.expired(s.o.Now()) {
		s.removeLocked(st)
		return NudgeNone
	}
	if st.bytesServed == 0 && !s.bedEmpty(deviceID) {
		st.held = true
		return NudgeNone
	}
	if st.held && st.offers == 0 {
		st.reopen = 0 // held before the first offer: arm the reopen nudge again
	}
	st.held = false
	if st.completed || st.bytesServed > 0 || st.lastBuild == st.build {
		return NudgeNone
	}
	if st.offers == 0 {
		if st.reopen < 1 {
			st.reopen = 1
			return NudgeReopen
		}
		return NudgeNone
	}
	if st.close < st.offers {
		st.close = st.offers
		return NudgeClose
	}
	return NudgeNone
}

// Reply is what the /fw route answers. Header holds the exact response headers to send.
type Reply struct {
	Status int
	Header map[string]string
	Body   []byte
}

func baseHeaders() map[string]string {
	return map[string]string{
		"Accept-Ranges":          "bytes",
		"Content-Type":           "application/octet-stream",
		"Connection":             "keep-alive",
		"X-Content-Type-Options": "nosniff",
	}
}

func notFoundReply() Reply {
	return Reply{Status: 404, Header: map[string]string{"Connection": "keep-alive", "Content-Length": "0"}}
}

func busyReply() Reply {
	return Reply{Status: 503, Header: map[string]string{
		"Connection": "keep-alive", "Content-Length": "0", "Retry-After": RetryAfter,
	}}
}

func rangeReply(size int) Reply {
	return Reply{Status: 416, Header: map[string]string{
		"Connection": "keep-alive", "Content-Length": "0", "Content-Range": "bytes */" + strconv.Itoa(size),
	}}
}

func methodReply() Reply {
	return Reply{Status: 405, Header: map[string]string{
		"Allow": "GET, HEAD", "Connection": "keep-alive", "Content-Length": "0",
	}}
}

// Serve answers a HEAD or GET for a request path /fw/<token>. Unknown or expired tokens get 404,
// a method other than HEAD or GET gets 405, and a bed that has someone in it gets 503 with
// Retry-After before any byte was sent (handing back the offer for the next check-in).
func (s *Service) Serve(method, path, rangeHeader string) Reply {
	if method != "GET" && method != "HEAD" {
		return methodReply()
	}
	token, ok := matextras.ParseImagePath(path)
	if !ok {
		return notFoundReply()
	}
	return s.ServeToken(method, token, rangeHeader)
}

// ServeToken is Serve for an already parsed token.
func (s *Service) ServeToken(method, token, rangeHeader string) Reply {
	if method != "GET" && method != "HEAD" {
		return methodReply()
	}
	token = strings.ToLower(token)
	if !validToken(token) {
		return notFoundReply()
	}
	s.mu.Lock()
	st := s.byToken[token]
	if st == nil {
		s.mu.Unlock()
		return notFoundReply()
	}
	now := s.o.Now()
	if st.expired(now) {
		s.removeLocked(st)
		s.mu.Unlock()
		return notFoundReply()
	}
	if st.bytesServed == 0 && !s.bedEmpty(st.deviceID) {
		// A transfer that has begun is always finished; an offer not started is handed back.
		if st.offers > 0 {
			st.offers--
		}
		st.close = min(st.close, st.offers)
		st.held = true
		s.mu.Unlock()
		return busyReply()
	}
	size := len(st.image.data)
	if method == "HEAD" {
		h := baseHeaders()
		h["Content-Length"] = strconv.Itoa(size)
		s.mu.Unlock()
		return Reply{Status: 200, Header: h}
	}
	first, last, partial, err := matextras.ParseRange(rangeHeader, size)
	if err != nil {
		s.mu.Unlock()
		return rangeReply(size)
	}
	if !partial {
		st.bytesServed += int64(size)
		st.lastServed = now
		st.held = false
		st.completed = true
		body := st.image.data
		h := baseHeaders()
		h["Content-Length"] = strconv.Itoa(size)
		s.mu.Unlock()
		return Reply{Status: 200, Header: h, Body: body}
	}
	body := st.image.data[first : last+1]
	st.bytesServed += int64(len(body))
	st.lastServed = now
	st.held = false
	if last+1 >= size {
		st.completed = true
	}
	h := baseHeaders()
	h["Content-Range"] = "bytes " + strconv.Itoa(first) + "-" + strconv.Itoa(last) + "/" + strconv.Itoa(size)
	h["Content-Length"] = strconv.Itoa(len(body))
	s.mu.Unlock()
	return Reply{Status: 206, Header: h, Body: body}
}

// Status returns the snapshot of the mat's staged update, if any and not expired.
func (s *Service) Status(deviceID int64) (Status, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stages[deviceID]
	if st == nil {
		return Status{}, false
	}
	if st.expired(s.o.Now()) {
		s.removeLocked(st)
		return Status{}, false
	}
	return statusOf(st), true
}

// Clear removes the mat's staged update and its token; it reports whether one was staged.
func (s *Service) Clear(deviceID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stages[deviceID]
	if st == nil {
		return false
	}
	s.removeLocked(st)
	return true
}

// ClearAll removes every staged update and its token; it returns how many went.
func (s *Service) ClearAll() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.stages)
	for _, st := range s.stages {
		s.removeLocked(st)
	}
	return n
}

// Expire drops every staged update that outlived its lifetime and grace; it returns how many went.
func (s *Service) Expire() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expireLocked(s.o.Now())
}
