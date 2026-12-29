package matextras

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

// clip builds an upload body from a header and blocks.
func clip(rate, perBlock uint16, blocks ...[]byte) []byte {
	b := []byte{'Y', 'S', 'N', 'C', 1, 1, 8, 0}
	b = binary.LittleEndian.AppendUint16(b, rate)
	b = binary.LittleEndian.AppendUint16(b, perBlock)
	b = binary.LittleEndian.AppendUint32(b, 1_800_000_000)
	for _, x := range blocks {
		b = append(b, x...)
	}
	return b
}

func block(predictor int16, index byte, codes ...byte) []byte {
	b := binary.LittleEndian.AppendUint16(nil, uint16(predictor))
	return append(append(b, index, 0), codes...)
}

func TestClipIsDecoded(t *testing.T) {
	body := clip(4076, 16,
		block(-100, 10, 0x70, 0x7f, 0xf7, 0x39, 0xc4, 0x08, 0xff, 0x77),
		block(32000, 88, 0x77, 0xff, 0xff, 0xff, 0, 0, 0, 0))
	body[7] = 1
	body = append(body, 1, 2, 3) // a block cut short is dropped
	c, err := ParseClip(body)
	if err != nil {
		t.Fatal(err)
	}
	want := []int16{-98, -67, -135, 15, 338, -356, -654, -21, 719, -176, -296, -187, -1679, -4878, 1984, 16692}
	clamped := []int16{32767, 32767, -28669, -32768, -32768, -32768, -32768, -32768}
	if !slices.Equal(c.Samples[:16], want) || !slices.Equal(c.Samples[16:24], clamped) || len(c.Samples) != 32 {
		t.Fatal(c.Samples)
	}
	if c.SampleRate != 4076 || c.Shift != 8 || !c.Aborted || c.StartEpoch != 1_800_000_000 {
		t.Fatalf("%+v", c)
	}
	if c.Duration() != 32*time.Second/4076 || (Clip{}).Duration() != 0 {
		t.Fatal(c.Duration())
	}
}

func TestClipOfTheMatsSizes(t *testing.T) {
	blocks := make([][]byte, 56)
	for i := range blocks {
		blocks[i] = make([]byte, 604)
	}
	body := clip(1019, 1200, blocks...)
	if len(body) != 33840 {
		t.Fatal(len(body))
	}
	c, err := ParseClip(body)
	if err != nil || len(c.Samples) != 56*1200 {
		t.Fatal(len(c.Samples), err)
	}
}

func TestClipBounds(t *testing.T) {
	good := clip(4076, 2, block(0, 0, 0))
	change := func(at int, v byte) []byte {
		b := slices.Clone(good)
		b[at] = v
		return b
	}
	for name, c := range map[string]struct {
		body []byte
		want error
	}{
		"short":          {good[:15], ErrClipSize},
		"huge":           {make([]byte, MaxClipBody+1), ErrClipSize},
		"no block":       {good[:20], ErrClipSize},
		"65 blocks":      {clip(4076, 2, make([]byte, 65*5)), ErrClipSize},
		"magic":          {change(0, 'X'), ErrClipFormat},
		"version":        {change(4, 2), ErrClipFormat},
		"codec":          {change(5, 2), ErrClipFormat},
		"shift":          {change(6, 25), ErrClipValue},
		"slow":           {clip(999, 2, block(0, 0, 0)), ErrClipValue},
		"fast":           {clip(16001, 2, block(0, 0, 0)), ErrClipValue},
		"no samples":     {clip(4076, 0, block(0, 0)), ErrClipValue},
		"odd samples":    {clip(4076, 3, block(0, 0, 0)), ErrClipValue},
		"block too long": {clip(4076, 4098, block(0, 0, 0)), ErrClipValue},
		"step index":     {clip(4076, 2, block(0, 89, 0)), ErrClipValue},
	} {
		if _, err := ParseClip(c.body); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ParseClip(clip(4076, 2, make([]byte, 64*5))); err != nil {
		t.Error(err)
	}
}

func TestClipStartTime(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for start, want := range map[uint32]bool{5: false, 1_800_000_000: true, 1_800_086_400: true, 1_800_086_401: false} {
		if got := (Clip{StartEpoch: start}).PlausibleStart(now); got != want {
			t.Error(start, got)
		}
	}
}

func TestWAV(t *testing.T) {
	c := Clip{SampleRate: 4076, Samples: []int16{0, 1, -1, 32767, -32768}}
	const want = "524946462e00000057415645666d74201000000001000100ec0f0000d81f000002001000646174610a00000000000100ffffff7f0080"
	if got := hex.EncodeToString(c.WAV()); got != want {
		t.Fatal(got)
	}
}

func TestPlaybackWAVRaisesALowRate(t *testing.T) {
	samples := func(b []byte) (uint32, []int16) {
		var out []int16
		for i := 44; i < len(b); i += 2 {
			out = append(out, int16(binary.LittleEndian.Uint16(b[i:])))
		}
		return binary.LittleEndian.Uint32(b[24:]), out
	}
	rate, got := samples(Clip{SampleRate: 4076, Samples: []int16{0, 100}}.PlaybackWAV())
	if rate != 8152 || !slices.Equal(got, []int16{0, 50, 100, 100}) {
		t.Fatal(rate, got)
	}
	rate, got = samples(Clip{SampleRate: 1019, Samples: []int16{32767, -32768}}.PlaybackWAV())
	if rate != 8152 || len(got) != 16 || got[0] != 32767 || got[8] != -32768 || got[4] >= got[3] {
		t.Fatal(rate, got)
	}
	for _, c := range []Clip{{SampleRate: 8000, Samples: []int16{1}}, {}} {
		if !bytes.Equal(c.PlaybackWAV(), c.WAV()) {
			t.Error(c.SampleRate)
		}
	}
}

func TestOffer(t *testing.T) {
	// The SHA-1 of "abc" is the example of FIPS 180.
	o, err := NewOffer("https", "mat.example:443", "0123456789abcdef", []byte("abc"))
	if err != nil || o != (Offer{"https://mat.example:443/fw/0123456789abcdef?v=1", "a9993e364706816aba3e25717850c26c9cd0d89d"}) {
		t.Fatal(o, err)
	}
	if _, err := NewOffer("http", "h:1", "0123456789abcdef", []byte("x")); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][3]string{
		{"ftp", "h", "0123456789abcdef"}, {"https", "", "0123456789abcdef"}, {"https", "h/x", "0123456789abcdef"},
		{"https", "h", "0123456789ABCDEF"}, {"https", "h", "01"},
	} {
		if _, err := NewOffer(c[0], c[1], c[2], []byte("x")); !errors.Is(err, ErrOffer) {
			t.Error(c, err)
		}
	}
	if _, err := NewOffer("https", "h", "0123456789abcdef", nil); !errors.Is(err, ErrOffer) {
		t.Error(err)
	}
}

func TestImagePath(t *testing.T) {
	if token, ok := ParseImagePath("/fw/0123456789ABCDEF"); !ok || token != "0123456789abcdef" {
		t.Fatal(token, ok)
	}
	for _, bad := range []string{"/fw/", "/fw/deadbeef", "/x/0123456789abcdef", "/fw/0123456789abcdeg"} {
		if _, ok := ParseImagePath(bad); ok {
			t.Error(bad)
		}
	}
}

func TestServeImage(t *testing.T) {
	image := []byte("0123456789")
	huge := "99999999999999999999999"
	for _, c := range []struct {
		method, header string
		status         int
		body, content  string
	}{
		{"HEAD", "", 200, "", ""},
		{"HEAD", "bytes=-1", 200, "", ""},
		{"GET", "", 200, "0123456789", ""},
		{"GET", " bytes=0-3 ", 206, "0123", "bytes 0-3/10"},
		{"GET", "Bytes=4-", 206, "456789", "bytes 4-9/10"},
		{"GET", "bytes=8-100", 206, "89", "bytes 8-9/10"},
		{"GET", "bytes=8-" + huge, 206, "89", "bytes 8-9/10"},
		{"GET", "bytes=1-1,5-6", 206, "1", "bytes 1-1/10"},
		{"GET", "bytes=-3", 416, "", "bytes */10"},
		{"GET", "bytes=10-", 416, "", "bytes */10"},
		{"GET", "bytes=" + huge + "-", 416, "", "bytes */10"},
		{"GET", "bytes=3-2", 416, "", "bytes */10"},
		{"GET", "bytes=a-2", 416, "", "bytes */10"},
		{"GET", "bytes=1-b", 416, "", "bytes */10"},
		{"GET", "bytes=1", 416, "", "bytes */10"},
		{"GET", "items=0-1", 416, "", "bytes */10"},
		{"GET", "x", 416, "", "bytes */10"},
		{"POST", "", 405, "", ""},
	} {
		r := ServeImage(c.method, c.header, image)
		if r.Status != c.status || string(r.Body) != c.body || r.Header["Content-Range"] != c.content {
			t.Errorf("%s %q: %d %q %v", c.method, c.header, r.Status, r.Body, r.Header)
		}
	}
	if n := ServeImage("HEAD", "", image).Header["Content-Length"]; n != "10" {
		t.Error(n)
	}
	if n := ServeImage("GET", "bytes=0-3", image).Header["Content-Length"]; n != "4" {
		t.Error(n)
	}
	if _, _, _, err := ParseRange("bytes=0-", 0); !errors.Is(err, ErrRange) {
		t.Error("empty image", err)
	}
	if UnknownImageReply().Status != 404 || BedOccupiedReply().Status != 503 || BedOccupiedReply().Header["Retry-After"] == "" {
		t.Error("refusals")
	}
}

func TestEvidence(t *testing.T) {
	e := ParseEvidence(`{"a":1024,"w":"512.9","hf":0,"hm":2,"mp":3,"fi":4,"mi":5,"sc":6,"zz":7}`)
	for i, c := range []struct {
		got  *int32
		want int32
	}{{e.StillAwake, 1024}, {e.WokeUp, 512}, {e.HeapFree, 0}, {e.HeapMinFree, 2}, {e.MicPeak, 3}, {e.HeapIdleFree, 4}, {e.HeapIdleMin, 5}, {e.SyncCost, 6}} {
		if c.got == nil || *c.got != c.want {
			t.Error(i)
		}
	}
	if Percent(512) != 50 {
		t.Error(Percent(512))
	}
	for _, empty := range []string{
		"", "1", "[1]", "{", `{"fi":0,"mi":0,"sc":0}`,
		`{"a":-1,"w":true,"hf":"x","hm":"NaN","mp":1e300,"fi":null}`,
		`{"a":1}` + strings.Repeat(" ", maxEvidence),
	} {
		if got := ParseEvidence(empty); got != (Evidence{}) {
			t.Errorf("%q: %+v", empty, got)
		}
	}
	if v, ok := whole(float64(math.MaxInt32)); !ok || v != math.MaxInt32 {
		t.Error("largest")
	}
}
