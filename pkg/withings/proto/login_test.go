package scaleproto

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	"github.com/trueforge-org/dexafix/pkg/yow/upstream"
)

func model(t *testing.T, name string) devicemodel.Model {
	t.Helper()
	m, ok := devicemodel.Lookup(name)
	if !ok {
		t.Fatalf("no model %s", name)
	}
	return m
}

func TestMD5HexMatchesRFC1321(t *testing.T) {
	for in, want := range map[string]string{
		"":               "d41d8cd98f00b204e9800998ecf8427e",
		"a":              "0cc175b9c0f1b6a831c399e269772661",
		"abc":            "900150983cd24fb0d6963f7d28e17f72",
		"message digest": "f96b697d7cb7938d525a2f31aaf161d0",
		"12345678901234567890123456789012345678901234567890123456789012345678901234567890": "57edf4a22be3c955ac49da2e2107b67a",
	} {
		if got := MD5Hex(in); got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
}

func TestLoginHashUsesTheModelsFunctionOnTheAuthAsSent(t *testing.T) {
	const auth, secret, once = "00:24:E4:AA:BB:CC", "s3cret", "0123456789abcdef01234567"
	sum := sha256.Sum256([]byte(auth + ":" + secret + ":" + once))
	if got := LoginHash(model(t, "WBS13"), auth, secret, once); got != hex.EncodeToString(sum[:]) {
		t.Errorf("sha256: %s", got)
	}
	if got := LoginHash(model(t, "WS30"), auth, secret, once); got != MD5Hex(auth+":"+secret+":"+once) || len(got) != 32 {
		t.Errorf("md5: %s", got)
	}
	// the auth is used as sent: another spelling of the same MAC gives another hash
	if LoginHash(model(t, "WBS13"), "0024e4aabbcc", secret, once) == LoginHash(model(t, "WBS13"), auth, secret, once) {
		t.Error("the hash must use the auth as sent")
	}
}

func loginForm(t *testing.T, m devicemodel.Model, auth, secret, once string, extra string) Form {
	t.Helper()
	body := "auth=" + auth + "&hash=" + LoginHash(m, auth, secret, once) + extra
	f, _ := ParseForm("", []byte(body))
	return f
}

func TestLoginShape(t *testing.T) {
	sha, md := model(t, "WBS05"), model(t, "WS50")
	good := strings.Repeat("ab", 32)
	for _, c := range []struct {
		m    devicemodel.Model
		form string
		want bool
	}{
		{sha, "hash=" + good + "&hashmethod=sha256", true},
		{sha, "hash=" + strings.ToUpper(good) + "&hashmethod=sha256", true},
		{sha, "hash=" + good, false},
		{sha, "hash=" + good + "&hashmethod=md5", false},
		{sha, "hash=" + good[:63] + "&hashmethod=sha256", false},
		{sha, "hash=" + good + "0&hashmethod=sha256", false},
		{sha, "hash=" + good[:63] + "g&hashmethod=sha256", false},
		{sha, "hashmethod=sha256", false},
		{md, "hash=" + good[:32], true},
		{md, "hash=" + good[:32] + "&hashmethod=sha256", false},
		{md, "hash=" + good[:32] + "&hashmethod=", false},
		{md, "hash=" + good, false},
	} {
		f, _ := ParseForm(c.form, nil)
		if LoginShapeOK(c.m, f) != c.want {
			t.Errorf("%s %s: want %v", c.m.Name, c.form, c.want)
		}
	}
}

func TestVerifyLoginFindsTheMatchingCodeNewestFirst(t *testing.T) {
	const auth, secret = "00:24:E4:AA:BB:CC", "s3cret"
	codes := []string{"aaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbb", "cccccccccccccccccccccccc"}
	for _, name := range []string{"WBS13", "WBS06", "WS30", "WS50"} {
		m := model(t, name)
		extra := "&hashmethod=sha256"
		if !m.SendsHashMethod {
			extra = ""
		}
		f := loginForm(t, m, auth, secret, codes[1], extra)
		if got, ok := VerifyLogin(m, f, secret, codes); !ok || got != codes[1] {
			t.Errorf("%s: %q %v", name, got, ok)
		}
		if _, ok := VerifyLogin(m, f, "wrong", codes); ok {
			t.Errorf("%s: wrong secret accepted", name)
		}
		if _, ok := VerifyLogin(m, f, secret, []string{codes[0], codes[2]}); ok {
			t.Errorf("%s: a code that was not issued matched", name)
		}
		if _, ok := VerifyLogin(m, f, secret, nil); ok {
			t.Errorf("%s: no live codes", name)
		}
		upper := loginForm(t, m, auth, secret, codes[2], extra)
		upper, _ = ParseForm("", []byte(strings.Replace(upperBody(upper), "hash="+upper.Get("hash"), "hash="+strings.ToUpper(upper.Get("hash")), 1)))
		if got, ok := VerifyLogin(m, upper, secret, codes); !ok || got != codes[2] {
			t.Errorf("%s: upper-case hash: %q %v", name, got, ok)
		}
	}
	// the model is the stored one: a SHA-256 form is not a valid MD5 login and the reverse
	f := loginForm(t, model(t, "WBS13"), auth, secret, codes[0], "&hashmethod=sha256")
	if _, ok := VerifyLogin(model(t, "WS30"), f, secret, codes); ok {
		t.Error("a SHA-256 login passed as MD5")
	}
	if _, ok := VerifyLogin(model(t, "WBS13"), Form{}, secret, codes); ok {
		t.Error("an empty form passed")
	}
}

func upperBody(f Form) string {
	var parts []string
	for _, k := range f.Keys() {
		parts = append(parts, k+"="+f.Get(k))
	}
	return strings.Join(parts, "&")
}

func TestNewCodeIs24HexFromTheReader(t *testing.T) {
	got, err := NewCode(bytes.NewReader(bytes.Repeat([]byte{0xab}, 40)))
	if err != nil || got != strings.Repeat("ab", 12) {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := NewCode(bytes.NewReader([]byte{1, 2, 3})); err == nil {
		t.Error("a short read gave a code")
	}
	if _, err := NewCode(iotest.ErrReader(errors.New("boom"))); err == nil {
		t.Error("a failing reader gave a code")
	}
}

func TestZoneTripletMatchesEveryYOWVector(t *testing.T) {
	var vectors []struct {
		Zone       string `json:"zone"`
		UTCSeconds int64  `json:"utcSeconds"`
		Goff       int    `json:"goff"`
		Dst        int64  `json:"dst"`
		Ngoff      int    `json:"ngoff"`
		WPPHex     string `json:"wppHex"`
	}
	if err := json.Unmarshal(upstream.TimeVectors(), &vectors); err != nil {
		t.Fatal(err)
	}
	for _, v := range vectors {
		got, err := ZoneTriplet(v.Zone, v.UTCSeconds)
		if err != nil || got != (CTP{v.Goff, v.Dst, v.Ngoff}) {
			t.Errorf("%s at %d: %+v %v, want %d %d %d", v.Zone, v.UTCSeconds, got, err, v.Goff, v.Dst, v.Ngoff)
		}
		// the Python bridge encodes utc, goff, dst and ngoff as big-endian uint32, int32, uint32, int32
		wpp := make([]byte, 16)
		binary.BigEndian.PutUint32(wpp[0:], uint32(v.UTCSeconds))
		binary.BigEndian.PutUint32(wpp[4:], uint32(int32(got.Goff)))
		binary.BigEndian.PutUint32(wpp[8:], uint32(got.Dst))
		binary.BigEndian.PutUint32(wpp[12:], uint32(int32(got.Ngoff)))
		if hex.EncodeToString(wpp) != v.WPPHex {
			t.Errorf("%s: wpp %x, want %s", v.Zone, wpp, v.WPPHex)
		}
	}
	if len(vectors) < 8 {
		t.Fatalf("%d vectors", len(vectors))
	}
}

func TestZoneTripletRefusesAnUnknownZone(t *testing.T) {
	for _, z := range []string{"", "Local", "Mars/Olympus", "../etc/passwd"} {
		if _, err := ZoneTriplet(z, 1767225600); err != ErrZone {
			t.Errorf("%q: %v", z, err)
		}
	}
}

func TestZoneTripletWithoutATransitionInThreeYears(t *testing.T) {
	got, err := ZoneTriplet("Asia/Tokyo", 1767225600)
	if err != nil || got != (CTP{32400, 0, 32400}) {
		t.Fatalf("%+v %v", got, err)
	}
}
