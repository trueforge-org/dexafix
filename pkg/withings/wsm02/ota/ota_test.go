package matoa

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newClock() *fakeClock { return &fakeClock{t: time.Unix(1_800_000_000, 0).UTC()} }

func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func imageOf(data []byte, build int) Image {
	return Image{Model: Model, Build: build, Kind: KindPatched, Verified: VerifiedPinned, SHA256: hashOf(data), Data: data}
}

func newService(c *fakeClock, busy *bool) *Service {
	if busy == nil {
		occupied := false
		busy = &occupied
	}
	return New(Options{Scheme: "https", Host: "mat.example:443", BedEmpty: func(int64) bool { return !*busy }, Now: c.Now})
}

func mustStage(t *testing.T, s *Service, id int64, data []byte, build int) Status {
	t.Helper()
	st, err := s.Stage(id, imageOf(data, build))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func withHeaders(extra map[string]string) map[string]string {
	h := map[string]string{
		"Accept-Ranges":          "bytes",
		"Content-Type":           "application/octet-stream",
		"Connection":             "keep-alive",
		"X-Content-Type-Options": "nosniff",
	}
	for k, v := range extra {
		h[k] = v
	}
	return h
}

func TestStageRefusesBadImagesAndAddresses(t *testing.T) {
	c := newClock()
	s := newService(c, nil)
	good := []byte("0123456789")
	for name, c := range map[string]struct {
		id   int64
		img  Image
		want error
	}{
		"no device":     {0, imageOf(good, 104), ErrDevice},
		"wrong model":   {1, Image{Model: "WBS13", Build: 104, Kind: KindPatched, Verified: VerifiedPinned, SHA256: hashOf(good), Data: good}, ErrModel},
		"not pinned":    {1, Image{Model: Model, Build: 104, Kind: KindPatched, Verified: "none", SHA256: hashOf(good), Data: good}, ErrNotPinned},
		"stock image":   {1, Image{Model: Model, Build: 104, Kind: "stock", Verified: VerifiedPinned, SHA256: hashOf(good), Data: good}, ErrKind},
		"vendor build":  {1, imageOf(good, 6201), ErrBuild},
		"too old":       {1, imageOf(good, 99), ErrBuild},
		"empty image":   {1, imageOf(nil, 104), ErrImageSize},
		"too large":     {1, imageOf(make([]byte, MaxImageBytes+1), 104), ErrImageSize},
		"hash mismatch": {1, Image{Model: Model, Build: 104, Kind: KindPatched, Verified: VerifiedPinned, SHA256: hashOf([]byte("other")), Data: good}, ErrImageHash},
	} {
		if _, err := s.Stage(c.id, c.img); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
	mustStage(t, s, 1, good, 104)
	if _, err := s.Stage(2, imageOf(good, 104)); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{Scheme: "ftp", Host: "h:1", BedEmpty: func(int64) bool { return true }}).Stage(1, imageOf(good, 104)); !errors.Is(err, ErrOffer) {
		t.Error("bad scheme", err)
	}
	if _, err := New(Options{Host: "bad host", BedEmpty: func(int64) bool { return true }}).Stage(1, imageOf(good, 104)); !errors.Is(err, ErrOffer) {
		t.Error("bad host", err)
	}
}

func TestStageMakesAnOfferTiedToBuildAndSHA1(t *testing.T) {
	c := newClock()
	s := newService(c, nil)
	data := []byte("abc")
	st := mustStage(t, s, 7, data, 129)
	if st.Build != 129 || st.Size != 3 || st.Offers != 0 || st.MaxOffers != MaxOffers || st.SHA1 != matextras.ImageSHA1(data) || st.SHA256 != hashOf(data) {
		t.Fatalf("%+v", st)
	}
	if len(st.Token) != TokenSize || strings.Trim(st.Token, "0123456789abcdef") != "" {
		t.Fatalf("token %q", st.Token)
	}
	res := s.Session(7, 103)
	if res.Outcome != OutcomeOffered || res.Offer == nil || res.RolledBack {
		t.Fatalf("%+v", res)
	}
	want := Offer{BLC: "https://mat.example:443/fw/" + st.Token + "?v=1", SHA1: "a9993e364706816aba3e25717850c26c9cd0d89d", Build: 129, Token: st.Token}
	if *res.Offer != want {
		t.Fatalf("%+v, want %+v", *res.Offer, want)
	}
}

func TestStageNeedsAnEmptyBedAndBoundsTokens(t *testing.T) {
	c := newClock()
	busy := true
	s := newService(c, &busy)
	if _, err := s.Stage(1, imageOf([]byte("x"), 104)); !errors.Is(err, ErrBedOccupied) {
		t.Fatal(err)
	}
	busy = false
	seq := []string{"bad", "0123456789abcdef", "0123456789abcdef", "fedcba9876543210"}
	i := 0
	s = New(Options{Host: "mat.example", BedEmpty: func(int64) bool { return true }, Now: c.Now,
		NewToken: func() string { t := seq[i]; i++; return t }})
	st := mustStage(t, s, 1, []byte("x"), 104)
	if st.Token != "0123456789abcdef" {
		t.Fatalf("token %q after %d attempts", st.Token, i)
	}
	if _, err := s.Stage(2, imageOf([]byte("x"), 104)); err != nil || i != 4 {
		t.Fatalf("token reuse: %v, %d", err, i)
	}
	bad := New(Options{Host: "mat.example", BedEmpty: func(int64) bool { return true }, NewToken: func() string { return "not-hex" }})
	if _, err := bad.Stage(1, imageOf([]byte("x"), 104)); !errors.Is(err, ErrToken) {
		t.Fatal(err)
	}
	dup := New(Options{Host: "mat.example", BedEmpty: func(int64) bool { return true }, NewToken: func() string { return "0123456789abcdef" }})
	if _, err := dup.Stage(1, imageOf([]byte("x"), 104)); err != nil {
		t.Fatal(err)
	}
	if _, err := dup.Stage(2, imageOf([]byte("x"), 104)); !errors.Is(err, ErrToken) {
		t.Fatal(err)
	}
}

func TestNewDefaultsAreBoundedAndFailClosed(t *testing.T) {
	s := New(Options{Host: "mat.example"})
	if _, err := s.Stage(1, imageOf([]byte("x"), 104)); !errors.Is(err, ErrBedOccupied) {
		t.Fatal(err)
	}
	if s.o.Scheme != "https" || s.o.MaxStages != DefaultMaxStages || s.o.MaxImages != DefaultMaxImages || s.o.MaxImageTotal != DefaultMaxImageTotal || s.o.Now == nil || s.o.NewToken == nil {
		t.Fatalf("%+v", s.o)
	}
	empty := New(Options{Host: "mat.example", BedEmpty: func(int64) bool { return true }})
	st, err := empty.Stage(1, imageOf([]byte("x"), 104))
	if err != nil || st.Token == "" || len(st.Token) != TokenSize {
		t.Fatal(st, err)
	}
	if _, err := empty.Stage(1, imageOf([]byte("x"), 104)); err != nil {
		t.Fatal(err)
	}
}

func TestStageReplacesTheOldTokenAndSharesImageBytes(t *testing.T) {
	c := newClock()
	s := newService(c, nil)
	a, b := []byte("image-a"), []byte("image-b-longer")
	first := mustStage(t, s, 1, a, 104)
	mustStage(t, s, 2, a, 104)
	replaced := mustStage(t, s, 1, b, 105)
	if replaced.Token == first.Token || replaced.Token == "" {
		t.Fatal("token was not replaced")
	}
	if s.Serve("GET", "/fw/"+first.Token, "").Status != 404 {
		t.Error("the old token still works")
	}
	if r := s.Serve("GET", "/fw/"+replaced.Token, ""); r.Status != 200 || string(r.Body) != string(b) {
		t.Fatalf("%d %q", r.Status, r.Body)
	}
	if !s.Clear(2) || s.Clear(2) {
		t.Error("clear")
	}
	if _, ok := s.Status(2); ok {
		t.Error("cleared mat still staged")
	}
	// The bytes are copied at staging: changing the caller's slice changes nothing.
	token3 := mustStageKeepToken(t, s, 3, a, 106)
	a[0] = 'X'
	r := s.Serve("GET", "/fw/"+token3, "")
	if r.Status != 200 || string(r.Body) != "image-a" {
		t.Fatal(r.Status, string(r.Body))
	}
	s.Clear(1)
	s.Clear(3)
	// Re-staging the same mat frees its old image for a new one.
	mustStage(t, s, 4, a, 104)
	if _, err := s.Stage(4, imageOf(b, 105)); err != nil {
		t.Fatal(err)
	}
}

func mustStageKeepToken(t *testing.T, s *Service, id int64, data []byte, build int) string {
	t.Helper()
	st, err := s.Stage(id, imageOf(data, build))
	if err != nil {
		t.Fatal(err)
	}
	return st.Token
}

func TestStagedLimitsAndImageCacheAreBounded(t *testing.T) {
	c := newClock()
	s := New(Options{Host: "h:1", BedEmpty: func(int64) bool { return true }, Now: c.Now, MaxStages: 1})
	mustStage(t, s, 1, []byte("x"), 104)
	if _, err := s.Stage(2, imageOf([]byte("x"), 104)); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	if _, err := s.Stage(1, imageOf([]byte("x"), 105)); err != nil {
		t.Fatal(err)
	}
	s.Clear(1)
	if _, err := s.Stage(2, imageOf([]byte("x"), 104)); err != nil {
		t.Fatal(err)
	}

	imgs := New(Options{Host: "h:1", BedEmpty: func(int64) bool { return true }, Now: c.Now, MaxImages: 1})
	mustStage(t, imgs, 1, []byte("aaaaa"), 104)
	if _, err := imgs.Stage(2, imageOf([]byte("bbbbb"), 104)); !errors.Is(err, ErrFull) {
		t.Fatal("over MaxImages")
	}
	// Replacing the only mat frees its image for the new one.
	if _, err := imgs.Stage(1, imageOf([]byte("bbbbbbbbbb"), 104)); err != nil {
		t.Fatal(err)
	}
	// Two mats sharing the old image keep it while a third image does not fit.
	shared := New(Options{Host: "h:1", BedEmpty: func(int64) bool { return true }, Now: c.Now, MaxImages: 1})
	mustStage(t, shared, 1, []byte("aaaaa"), 104)
	mustStage(t, shared, 2, []byte("aaaaa"), 104)
	if _, err := shared.Stage(1, imageOf([]byte("bbbbb"), 104)); !errors.Is(err, ErrFull) {
		t.Fatal("over MaxImages with a shared old image")
	}
	totals := New(Options{Host: "h:1", BedEmpty: func(int64) bool { return true }, Now: c.Now, MaxImages: 4, MaxImageTotal: 10})
	mustStage(t, totals, 1, []byte("aaaaa"), 104)
	if _, err := totals.Stage(2, imageOf([]byte("bbbbbbbbbb"), 104)); !errors.Is(err, ErrFull) {
		t.Fatal("over MaxImageTotal")
	}
	if _, err := totals.Stage(1, imageOf([]byte("bbbbbbbbbb"), 104)); err != nil {
		t.Fatal("the old image should be freed", err)
	}
	totalShared := New(Options{Host: "h:1", BedEmpty: func(int64) bool { return true }, Now: c.Now, MaxImages: 4, MaxImageTotal: 10})
	mustStage(t, totalShared, 1, []byte("aaaaa"), 104)
	mustStage(t, totalShared, 2, []byte("aaaaa"), 104)
	if _, err := totalShared.Stage(1, imageOf([]byte("bbbbbbbbbb"), 104)); !errors.Is(err, ErrFull) {
		t.Fatal("shared old image should keep its bytes")
	}
}

func TestBedEmptyGatesStagingOffersAndDownloads(t *testing.T) {
	c := newClock()
	busy := false
	s := newService(c, &busy)
	st := mustStage(t, s, 1, []byte("0123456789"), 104)
	busy = true
	if res := s.Session(1, 103); res.Outcome != OutcomeHeld || res.Offer != nil {
		t.Fatalf("%+v", res)
	}
	if got, ok := s.Status(1); !ok || got.Offers != 0 || !got.Held {
		t.Fatalf("%+v %v", got, ok)
	}
	// A held mat does not spend an offer or a nudge.
	if n := s.Nudge(1); n != NudgeNone {
		t.Fatal(n)
	}
	if r := s.Serve("HEAD", "/fw/"+st.Token, ""); r.Status != 503 || !reflect.DeepEqual(r.Header, map[string]string{"Connection": "keep-alive", "Content-Length": "0", "Retry-After": RetryAfter}) {
		t.Fatalf("%d %v", r.Status, r.Header)
	}
	// Nothing was offered yet: a refused download leaves the count at zero.
	if got, _ := s.Status(1); got.Offers != 0 || !got.Held {
		t.Fatalf("%+v", got)
	}
	busy = false
	res := s.Session(1, 103)
	if res.Outcome != OutcomeOffered || res.Offer == nil {
		t.Fatalf("%+v", res)
	}
	busy = true
	r := s.Serve("GET", "/fw/"+st.Token, "bytes=0-3")
	if r.Status != 503 {
		t.Fatalf("%d %v", r.Status, r.Header)
	}
	got, _ := s.Status(1)
	if got.Offers != 0 || !got.Held || got.CloseNudges != 0 {
		t.Fatalf("%+v", got)
	}
	busy = false
	res = s.Session(1, 103)
	if res.Offer == nil {
		t.Fatal(res)
	}
	// Once a byte was served, a busy bed does not stop the transfer.
	r = s.Serve("GET", "/fw/"+st.Token, "bytes=0-3")
	if r.Status != 206 || string(r.Body) != "0123" {
		t.Fatalf("%d %q", r.Status, r.Body)
	}
	busy = true
	r = s.Serve("GET", "/fw/"+st.Token, "bytes=4-")
	if r.Status != 206 || string(r.Body) != "456789" {
		t.Fatalf("%d %q", r.Status, r.Body)
	}
	if got, _ := s.Status(1); got.Offers != 1 || !got.Completed || got.BytesServed != 10 {
		t.Fatalf("%+v", got)
	}
}

func TestMaxOffersClearsTheStage(t *testing.T) {
	c := newClock()
	s := newService(c, nil)
	st := mustStage(t, s, 1, []byte("0123456789"), 104)
	for i := 1; i <= MaxOffers; i++ {
		res := s.Session(1, 103)
		if res.Outcome != OutcomeOffered || res.Offer == nil || res.Offer.Token != st.Token || res.RolledBack {
			t.Fatalf("offer %d: %+v", i, res)
		}
		if got, ok := s.Status(1); !ok || got.Offers != i {
			t.Fatalf("status %d: %+v %v", i, got, ok)
		}
	}
	res := s.Session(1, 103)
	if res.Outcome != OutcomeExhausted || res.Offer != nil {
		t.Fatalf("%+v", res)
	}
	if _, ok := s.Status(1); ok {
		t.Fatal("stage was not cleared")
	}
	if r := s.Serve("GET", "/fw/"+st.Token, ""); r.Status != 404 {
		t.Fatal(r.Status)
	}
}

func TestExpiryWaitsForGraceAfterAServedPart(t *testing.T) {
	c := newClock()
	s := newService(c, nil)
	st := mustStage(t, s, 1, []byte("0123456789"), 104)
	c.advance(OfferLifetime)
	if _, ok := s.Status(1); !ok {
		t.Fatal("expired at the lifetime itself")
	}
	c.advance(time.Second)
	if _, ok := s.Status(1); ok {
		t.Fatal("not expired after the lifetime")
	}
	if r := s.Serve("GET", "/fw/"+st.Token, ""); r.Status != 404 {
		t.Fatal(r.Status)
	}

	grace := mustStage(t, s, 2, []byte("0123456789"), 104)
	c.advance(OfferLifetime - 5*time.Minute)
	if r := s.Serve("GET", "/fw/"+grace.Token, "bytes=0-3"); r.Status != 206 {
		t.Fatalf("%d %v", r.Status, r.Header)
	}
	c.advance(8 * time.Minute) // past the lifetime, within 10 minutes of service
	if _, ok := s.Status(2); !ok {
		t.Fatal("a served stage expired inside the grace")
	}
	if r := s.Serve("GET", "/fw/"+grace.Token, "bytes=4-7"); r.Status != 206 {
		t.Fatalf("%d %v", r.Status, r.Header)
	}
	c.advance(OfferGrace)
	if r := s.Serve("GET", "/fw/"+grace.Token, "bytes=8-"); r.Status != 404 {
		t.Fatalf("%d %v", r.Status, r.Header)
	}

	mustStage(t, s, 3, []byte("x"), 105)
	c.advance(OfferLifetime + time.Second)
	if res := s.Session(3, 103); res.Outcome != OutcomeExpired || res.Offer != nil {
		t.Fatalf("%+v", res)
	}
	stageAgain := mustStage(t, s, 4, []byte("x"), 105)
	c.advance(OfferLifetime + time.Second)
	if n := s.Expire(); n != 1 {
		t.Fatalf("expired %d", n)
	}
	if s.Expire() != 0 {
		t.Fatal("expired twice")
	}
	if r := s.Serve("GET", "/fw/"+stageAgain.Token, ""); r.Status != 404 {
		t.Fatal(r.Status)
	}
}

func TestServeImageSemanticsAndExactHeaders(t *testing.T) {
	c := newClock()
	s := newService(c, nil)
	data := []byte("0123456789")
	st := mustStage(t, s, 1, data, 104)
	path := "/fw/" + st.Token

	head := s.Serve("HEAD", path, "")
	if head.Status != 200 || head.Body != nil || !reflect.DeepEqual(head.Header, withHeaders(map[string]string{"Content-Length": "10"})) {
		t.Fatalf("HEAD: %d %q %v", head.Status, head.Body, head.Header)
	}
	if head := s.Serve("HEAD", path, "bytes=0-1"); head.Status != 200 || head.Header["Content-Length"] != "10" {
		t.Fatalf("HEAD with range: %d %v", head.Status, head.Header)
	}
	if got, _ := s.Status(1); got.BytesServed != 0 || got.Completed || !got.LastServed.IsZero() {
		t.Fatalf("HEAD changed the transfer: %+v", got)
	}
	full := s.Serve("GET", path, "")
	if full.Status != 200 || string(full.Body) != "0123456789" || !reflect.DeepEqual(full.Header, withHeaders(map[string]string{"Content-Length": "10"})) {
		t.Fatalf("GET: %d %q %v", full.Status, full.Body, full.Header)
	}
	if got, _ := s.Status(1); got.BytesServed != 10 || !got.Completed || !got.LastServed.Equal(c.Now()) {
		t.Fatalf("%+v", got)
	}
	// A whitespace-only Range is the whole image too.
	full = s.Serve("GET", path, "   ")
	if full.Status != 200 || string(full.Body) != "0123456789" {
		t.Fatalf("whitespace range: %d %q", full.Status, full.Body)
	}

	huge := "99999999999999999999999"
	for _, tc := range []struct {
		method, rangeHeader string
		status              int
		body, contentRange  string
		length              string
	}{
		{"GET", "bytes=0-3", 206, "0123", "bytes 0-3/10", "4"},
		{"GET", " bytes=4- ", 206, "456789", "bytes 4-9/10", "6"},
		{"GET", "Bytes=8-100", 206, "89", "bytes 8-9/10", "2"},
		{"GET", "bytes=1-1,5-6", 206, "1", "bytes 1-1/10", "1"},
		{"GET", "bytes=8-" + huge, 206, "89", "bytes 8-9/10", "2"},
		{"GET", "bytes=-3", 416, "", "", "0"},
		{"GET", "bytes=10-", 416, "", "", "0"},
		{"GET", "bytes=" + huge + "-", 416, "", "", "0"},
		{"GET", "bytes=3-2", 416, "", "", "0"},
		{"GET", "bytes=a-2", 416, "", "", "0"},
		{"GET", "bytes=1-b", 416, "", "", "0"},
		{"GET", "bytes=1", 416, "", "", "0"},
		{"GET", "items=0-1", 416, "", "", "0"},
		{"GET", "x", 416, "", "", "0"},
	} {
		r := s.Serve(tc.method, path, tc.rangeHeader)
		if r.Status != tc.status || string(r.Body) != tc.body {
			t.Errorf("%s %q: %d %q", tc.method, tc.rangeHeader, r.Status, r.Body)
			continue
		}
		if tc.status == 206 {
			want := withHeaders(map[string]string{"Content-Range": tc.contentRange, "Content-Length": tc.length})
			if !reflect.DeepEqual(r.Header, want) {
				t.Errorf("%s %q headers: %v, want %v", tc.method, tc.rangeHeader, r.Header, want)
			}
		} else {
			want := map[string]string{"Connection": "keep-alive", "Content-Length": "0", "Content-Range": "bytes */10"}
			if !reflect.DeepEqual(r.Header, want) {
				t.Errorf("%s %q headers: %v, want %v", tc.method, tc.rangeHeader, r.Header, want)
			}
		}
	}
	if got, _ := s.Status(1); !got.Completed || got.BytesServed != 35 {
		t.Fatalf("bad ranges changed the transfer: %+v", got)
	}

	for _, r := range []Reply{
		s.Serve("POST", path, ""),
		s.Serve("POST", "/fw/unknown", ""),
	} {
		want := map[string]string{"Allow": "GET, HEAD", "Connection": "keep-alive", "Content-Length": "0"}
		if r.Status != 405 || r.Body != nil || !reflect.DeepEqual(r.Header, want) {
			t.Fatalf("method: %d %q %v", r.Status, r.Body, r.Header)
		}
	}
	notFound := map[string]string{"Connection": "keep-alive", "Content-Length": "0"}
	for _, path := range []string{"/fw/", "/fw/deadbeef", "/x/" + st.Token, "/fw/" + st.Token + "?v=1", "/fw/zzzzzzzzzzzzzzzz"} {
		r := s.Serve("GET", path, "")
		if r.Status != 404 || r.Body != nil || !reflect.DeepEqual(r.Header, notFound) {
			t.Errorf("%q: %d %q %v", path, r.Status, r.Body, r.Header)
		}
	}
	for _, token := range []string{"short", "0123456789abcdeg", "deadbeefdeadbeef"} {
		r := s.ServeToken("GET", token, "")
		if r.Status != 404 || r.Body != nil || !reflect.DeepEqual(r.Header, notFound) {
			t.Errorf("token %q: %d %q %v", token, r.Status, r.Body, r.Header)
		}
	}
	if r := s.ServeToken("POST", st.Token, ""); r.Status != 405 {
		t.Fatal(r.Status)
	}
	if r := s.ServeToken("GET", strings.ToUpper(st.Token), ""); r.Status != 200 {
		t.Fatal(r.Status)
	}
	if !s.Clear(1) || s.Clear(1) {
		t.Fatal("clear")
	}
	if r := s.Serve("GET", path, ""); r.Status != 404 {
		t.Fatal(r.Status)
	}
	if r := s.Serve("GET", path, ""); !reflect.DeepEqual(r.Header, notFound) {
		t.Fatal(r.Header)
	}
}

func TestSessionDecisionsUnchangedTargetRollbackAndNoDowngrade(t *testing.T) {
	c := newClock()
	s := newService(c, nil)
	// Already on the target at login: no offer and the stage clears as applied.
	st := mustStage(t, s, 1, []byte("0123456789"), 104)
	res := s.Session(1, 104)
	if res.Outcome != OutcomeApplied || res.Offer != nil {
		t.Fatalf("%+v", res)
	}
	if _, ok := s.Status(1); ok || s.Serve("GET", "/fw/"+st.Token, "").Status != 404 {
		t.Fatal("applied stage was kept")
	}
	// A newer patched build is not downgraded.
	st = mustStage(t, s, 1, []byte("0123456789"), 105)
	res = s.Session(1, 129)
	if res.Outcome != OutcomeNoDowngrade || res.Offer != nil {
		t.Fatalf("%+v", res)
	}
	if _, ok := s.Status(1); ok {
		t.Fatal("no-downgrade stage was kept")
	}
	// A completed transfer whose next currentfw is unchanged is a rollback; it is retried until
	// the offers run out and never called applied without proof.
	st = mustStage(t, s, 1, []byte("0123456789"), 104)
	res = s.Session(1, 103)
	if res.Outcome != OutcomeOffered || res.RolledBack {
		t.Fatalf("%+v", res)
	}
	if r := s.Serve("GET", "/fw/"+st.Token, ""); r.Status != 200 {
		t.Fatal(r.Status)
	}
	for i := 2; i <= MaxOffers; i++ {
		res = s.Session(1, 103)
		if res.Outcome != OutcomeOffered || res.Offer == nil || !res.RolledBack {
			t.Fatalf("retry %d: %+v", i, res)
		}
	}
	res = s.Session(1, 103)
	if res.Outcome != OutcomeExhausted || !res.RolledBack || res.Offer != nil {
		t.Fatalf("%+v", res)
	}
	// A later target login is applied even after offers were made.
	mustStage(t, s, 1, []byte("x"), 105)
	if res := s.Session(1, 104); res.Outcome != OutcomeOffered {
		t.Fatal(res.Outcome)
	}
	if res := s.Session(1, 105); res.Outcome != OutcomeApplied {
		t.Fatal(res.Outcome)
	}
	if res := s.Session(1, 105); res.Outcome != OutcomeNone {
		t.Fatal(res.Outcome)
	}
}

func TestNudgeAnswers2555OncePerStageAndOffer(t *testing.T) {
	c := newClock()
	s := newService(c, nil)
	if n := s.Nudge(1); n != NudgeNone {
		t.Fatal(n)
	}
	mustStage(t, s, 1, []byte("0123456789"), 104)
	if n := s.Nudge(1); n != NudgeReopen {
		t.Fatal(n)
	}
	if n := s.Nudge(1); n != NudgeNone {
		t.Fatal(n)
	}
	// A held bed arms the reopen nudge again without spending one.
	busy := false
	busySvc := newService(c, &busy)
	mustStage(t, busySvc, 1, []byte("0123456789"), 104)
	if n := busySvc.Nudge(1); n != NudgeReopen {
		t.Fatal(n)
	}
	busy = true
	if n := busySvc.Nudge(1); n != NudgeNone {
		t.Fatal(n)
	}
	busy = false
	if n := busySvc.Nudge(1); n != NudgeReopen {
		t.Fatal(n)
	}
	if n := busySvc.Nudge(1); n != NudgeNone {
		t.Fatal(n)
	}

	if res := s.Session(1, 103); res.Offer == nil {
		t.Fatal(res)
	}
	if n := s.Nudge(1); n != NudgeClose {
		t.Fatal(n)
	}
	if n := s.Nudge(1); n != NudgeNone {
		t.Fatal(n)
	}
	if res := s.Session(1, 103); res.Offer == nil {
		t.Fatal(res)
	}
	if n := s.Nudge(1); n != NudgeClose {
		t.Fatal(n)
	}
	if n := s.Nudge(1); n != NudgeNone {
		t.Fatal(n)
	}
	if r := s.Serve("GET", "/fw/"+statusToken(t, s, 1), "bytes=0-3"); r.Status != 206 {
		t.Fatal(r.Status)
	}
	if n := s.Nudge(1); n != NudgeNone {
		t.Fatal("a started transfer was nudged")
	}
	// Completed or expired stages do not nudge.
	mustStage(t, s, 2, []byte("x"), 104)
	c.advance(OfferLifetime + time.Second)
	if n := s.Nudge(2); n != NudgeNone {
		t.Fatal(n)
	}
	if _, ok := s.Status(2); ok {
		t.Fatal("expired stage stayed")
	}
	mustStage(t, s, 3, []byte("0123456789"), 104)
	if r := s.Serve("GET", "/fw/"+statusToken(t, s, 3), ""); r.Status != 200 {
		t.Fatal(r.Status)
	}
	if n := s.Nudge(3); n != NudgeNone {
		t.Fatal(n)
	}
	if n := (Nudge(9)).String(); n != "unknown" {
		t.Fatal(n)
	}
	for n, want := range map[Nudge]string{NudgeNone: "none", NudgeReopen: "reopen", NudgeClose: "close"} {
		if n.String() != want {
			t.Error(n.String())
		}
	}
	for o, want := range map[Outcome]string{OutcomeNone: "none", OutcomeOffered: "offered", OutcomeHeld: "held",
		OutcomeApplied: "applied", OutcomeExhausted: "exhausted", OutcomeExpired: "expired", OutcomeNoDowngrade: "no_downgrade", Outcome(99): "unknown"} {
		if o.String() != want {
			t.Errorf("%d: %q", o, o.String())
		}
	}
}

func statusToken(t *testing.T, s *Service, id int64) string {
	t.Helper()
	st, ok := s.Status(id)
	if !ok {
		t.Fatal("no stage")
	}
	return st.Token
}

func TestStatusAndClearBeforeAndAfterExpiry(t *testing.T) {
	c := newClock()
	s := newService(c, nil)
	if _, ok := s.Status(9); ok {
		t.Fatal("unknown device has status")
	}
	if s.Clear(9) {
		t.Fatal("cleared unknown device")
	}
	st := mustStage(t, s, 9, []byte("x"), 104)
	if got, ok := s.Status(9); !ok || got.Token != st.Token || got.DeviceID != 9 {
		t.Fatalf("%+v %v", got, ok)
	}
	c.advance(OfferLifetime + time.Second)
	if _, ok := s.Status(9); ok {
		t.Fatal("expired stage has status")
	}
	if s.Clear(9) {
		t.Fatal("Clear after expiry must report nothing")
	}
}

func TestConcurrentSessionsOfferAtMostThreeTimes(t *testing.T) {
	c := newClock()
	s := newService(c, nil)
	mustStage(t, s, 1, []byte("0123456789"), 104)
	const workers = 24
	var wg sync.WaitGroup
	results := make(chan Result, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- s.Session(1, 103)
		}()
	}
	wg.Wait()
	close(results)
	offered, exhausted := 0, 0
	for res := range results {
		switch res.Outcome {
		case OutcomeOffered:
			if res.Offer == nil || res.Offer.SHA1 != matextras.ImageSHA1([]byte("0123456789")) {
				t.Fatalf("%+v", res)
			}
			offered++
		case OutcomeExhausted:
			if res.Offer != nil {
				t.Fatalf("%+v", res)
			}
			exhausted++
		case OutcomeNone:
		default:
			t.Fatalf("%+v", res)
		}
	}
	if offered != MaxOffers || exhausted > 1 {
		t.Fatalf("offered=%d exhausted=%d", offered, exhausted)
	}
}

func TestConcurrentServingAndStatusAreSafe(t *testing.T) {
	c := newClock()
	s := newService(c, nil)
	data := []byte(strings.Repeat("01234567", 32))
	st := mustStage(t, s, 1, data, 104)
	path := "/fw/" + st.Token
	const workers = 16
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := range 8 {
				switch (i + j) % 5 {
				case 0:
					if r := s.Serve("HEAD", path, ""); r.Status != 200 || len(r.Body) != 0 {
						t.Errorf("HEAD: %d", r.Status)
					}
				case 1:
					start := (i * 8) % len(data)
					end := min(start+7, len(data)-1)
					rangeHeader := "bytes=" + itoa(start) + "-" + itoa(end)
					r := s.Serve("GET", path, rangeHeader)
					if r.Status != 206 || string(r.Body) != string(data[start:end+1]) {
						t.Errorf("range %s: %d %d", rangeHeader, r.Status, len(r.Body))
					}
				case 2:
					if _, ok := s.Status(1); !ok {
						t.Error("status lost")
					}
				case 3:
					s.Nudge(1)
				case 4:
					s.Expire()
				}
			}
		}(i)
	}
	wg.Wait()
	got, ok := s.Status(1)
	if !ok || got.BytesServed <= 0 || got.BytesServed > int64(len(data)*workers*8) {
		t.Fatalf("%+v %v", got, ok)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func TestSetOriginAppliesToNewStagesAndClearAllDropsEveryStage(t *testing.T) {
	c := newClock()
	s := newService(c, nil)
	mustStage(t, s, 1, []byte("x"), 104)
	s.SetOrigin("", "other.example:8443")
	if got := s.Serve("GET", "/fw/"+statusToken(t, s, 1), ""); got.Status != 200 {
		t.Fatal(got.Status)
	}
	if res := s.Session(2, 103); res.Outcome != OutcomeNone {
		t.Fatal(res)
	}
	st2 := mustStage(t, s, 2, []byte("y"), 105)
	res := s.Session(2, 104)
	if res.Offer == nil || res.Offer.BLC != "https://other.example:8443/fw/"+st2.Token+"?v=1" {
		t.Fatalf("%+v", res)
	}
	if n := s.ClearAll(); n != 2 {
		t.Fatalf("cleared %d", n)
	}
	if s.ClearAll() != 0 || s.Serve("GET", "/fw/"+st2.Token, "").Status != 404 {
		t.Fatal("stages left")
	}
	s.SetOrigin("ftp", "bad host")
	if _, err := s.Stage(3, imageOf([]byte("z"), 106)); !errors.Is(err, ErrOffer) {
		t.Fatalf("bad origin: %v", err)
	}
}
