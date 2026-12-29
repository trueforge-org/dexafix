package matproto

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

func ip(v int) *int         { return &v }
func bp(v bool) *bool       { return &v }
func fp(v float64) *float64 { return &v }

func TestSimpleReplies(t *testing.T) {
	cases := []struct {
		got  []byte
		want string
	}{
		{ProbeReply(), `{"status":0}`},
		{OKReply(), `{"status":0,"body":{}}`},
		{LoginAgainReply(), `{"status":2555}`},
		{ActivityReply(42), `{"status":0,"body":{"id":42}}`},
		{AssociationReply(), `{"status":0,"body":{"associations":[]}}`},
		{DeviceReply(), `{"status":0,"body":{"devices":[]}}`},
	}
	for _, c := range cases {
		if string(c.got) != c.want {
			t.Errorf("got %s want %s", c.got, c.want)
		}
	}
	if b, err := OnceReply("0123456789abcdef"); err != nil || string(b) != `{"status":0,"body":{"once":"0123456789abcdef"}}` {
		t.Fatalf("%s %v", b, err)
	}
	if b, err := OnceReply(strings.Repeat("a", MaxOnce)); err != nil || !strings.Contains(string(b), strings.Repeat("a", MaxOnce)) {
		t.Fatalf("%s %v", b, err)
	}
	for _, once := range []string{"", strings.Repeat("a", MaxOnce+1)} {
		if b, err := OnceReply(once); !errors.Is(err, ErrReply) || b != nil {
			t.Errorf("%q: %s %v", once, b, err)
		}
	}
}

func TestSessionReplyCarriesOnlyKnownValues(t *testing.T) {
	sid := "0123456789abcdef01234567"
	ctp := &scaleproto.CTP{Goff: 3600, Dst: 0, Ngoff: 3600}
	in := SessionInput{
		SessionID: sid, UTC: 1766000000, CTP: ctp,
		Ind: Ind{
			LG: "en_US", STP: ip(0), TMP: ip(0), MuteMic: bp(false), Presence: bp(false),
			Apnea: bp(true), HighFreqSync: bp(true),
		},
		Person: &Person{ID: 42, FirstName: "Ann", HeightM: fp(1.75), Sex: ip(0), WeightKg: fp(75)},
	}
	got, err := SessionReply(in)
	want := `{"status":0,"body":{"sessionid":"0123456789abcdef01234567","syp":{"utc":1766000000},"ctp":{"goff":3600,"dst":0,"ngoff":3600},"ind":{"lg":"en_US","stp":0,"tmp":0,"mm":false,"ps":false,"apnea":true,"highfreqsync":true},"sp":{"accountids":[42],"users":[{"id":42,"fn":"Ann","ht":1.75,"sx":0,"wt":75}]}}}`
	if err != nil || string(got) != want {
		t.Fatalf("got  %s\nwant %s\n%v", got, want, err)
	}
	// Unknown parts are left out, never filled in.
	got, err = SessionReply(SessionInput{SessionID: sid, UTC: 1})
	if err != nil || string(got) != `{"status":0,"body":{"sessionid":"0123456789abcdef01234567","syp":{"utc":1}}}` {
		t.Fatalf("%s %v", got, err)
	}
	got, err = SessionReply(SessionInput{SessionID: sid})
	if err != nil || string(got) != `{"status":0,"body":{"sessionid":"0123456789abcdef01234567","syp":{"utc":0}}}` {
		t.Fatalf("%s %v", got, err)
	}
	got, err = SessionReply(SessionInput{SessionID: sid, Person: &Person{ID: 7}})
	if err != nil || !strings.Contains(string(got), `"sp":{"accountids":[7],"users":[{"id":7}]}`) {
		t.Fatalf("%s %v", got, err)
	}
	// An offer adds blc and sha1 to syp, and only when both are present and well formed.
	offer := &SessionOffer{BLC: "https://mat.example/fw/0123456789abcdef?v=1", SHA1: strings.Repeat("A1", 20)}
	got, err = SessionReply(SessionInput{SessionID: sid, UTC: 7, Offer: offer})
	if err != nil || string(got) != `{"status":0,"body":{"sessionid":"0123456789abcdef01234567","syp":{"utc":7,"blc":"https://mat.example/fw/0123456789abcdef?v=1","sha1":"`+strings.Repeat("A1", 20)+`"}}}` {
		t.Fatalf("offer %s %v", got, err)
	}
	for _, bad := range []*SessionOffer{
		{BLC: "", SHA1: offer.SHA1},
		{BLC: offer.BLC, SHA1: ""},
		{BLC: offer.BLC, SHA1: "abc"},
		{BLC: offer.BLC, SHA1: strings.Repeat("g", 40)},
		{BLC: "https://mat.example/a b", SHA1: offer.SHA1},
		{BLC: "https://mat.example/\r\n", SHA1: offer.SHA1},
		{BLC: "https://" + strings.Repeat("a", MaxOfferURL), SHA1: offer.SHA1},
	} {
		if b, err := SessionReply(SessionInput{SessionID: sid, Offer: bad}); !errors.Is(err, ErrReply) || b != nil {
			t.Errorf("bad offer %+v: %s %v", bad, b, err)
		}
	}
	// The name is cut to 16 characters, counted as characters; non-ASCII is escaped.
	got, err = SessionReply(SessionInput{SessionID: sid, Person: &Person{ID: 7, FirstName: strings.Repeat("é", 17)}})
	if err != nil || !strings.Contains(string(got), `"fn":"`+strings.Repeat(`\u00e9`, 16)+`"`) {
		t.Fatalf("%s %v", got, err)
	}
	got, err = SessionReply(SessionInput{SessionID: sid, Person: &Person{ID: 7, FirstName: "😀"}})
	if err != nil || !strings.Contains(string(got), `"fn":"\ud83d\ude00"`) {
		t.Fatalf("%s %v", got, err)
	}
	for _, b := range got {
		if b >= 0x80 {
			t.Fatalf("not ASCII: %q", got)
		}
	}
	// An emoji beyond the BMP is escaped too; a long name of 17 emoji keeps 16.
	got, err = SessionReply(SessionInput{SessionID: sid, Person: &Person{ID: 7, FirstName: strings.Repeat("😀", 17)}})
	if err != nil || !strings.Contains(string(got), `"fn":"`+strings.Repeat(`\ud83d\ude00`, 16)+`"`) {
		t.Fatalf("%s %v", got, err)
	}
	// 30 characters fit; 31 do not (the buffer holds 31 with the NUL).
	if _, err := SessionReply(SessionInput{SessionID: strings.Repeat("s", MaxSessionID)}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", strings.Repeat("s", MaxSessionID+1)} {
		if b, err := SessionReply(SessionInput{SessionID: bad}); !errors.Is(err, ErrReply) || b != nil {
			t.Errorf("%d-char sessionid: %s %v", len(bad), b, err)
		}
	}
	// A value JSON cannot write is refused, not sent half done.
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if b, err := SessionReply(SessionInput{SessionID: sid, Person: &Person{ID: 1, HeightM: fp(bad)}}); !errors.Is(err, ErrReply) || b != nil {
			t.Errorf("%v: %s %v", bad, b, err)
		}
	}
}

func TestFrameWritesTheExactHTTPReply(t *testing.T) {
	now := time.Date(2026, 12, 28, 21, 24, 5, 0, time.UTC)
	body := []byte(`{"status":0}`)
	got, err := Frame(now, 200, body, Header{"X-Yow-Cmd", "reboot"})
	want := "HTTP/1.1 200 OK\r\n" +
		"Date: Mon, 28 Dec 2026 21:24:05 GMT\r\n" +
		"Content-Type: application/json\r\n" +
		"Content-Length: 12\r\n" +
		"Cache-Control: no-store\r\n" +
		"Connection: keep-alive\r\n" +
		"X-Yow-Cmd: reboot\r\n\r\n" +
		`{"status":0}`
	if err != nil || string(got) != want {
		t.Fatalf("got  %q\nwant %q\n%v", got, want, err)
	}
	// no extra headers, empty body, and two extra headers keep their order
	got, err = Frame(now, 200, nil, Header{"X-Yow-A", "1"}, Header{"X-Yow-B", ""})
	if err != nil || !strings.Contains(string(got), "Content-Length: 0\r\n") ||
		!strings.HasSuffix(string(got), "Connection: keep-alive\r\nX-Yow-A: 1\r\nX-Yow-B: \r\n\r\n") {
		t.Fatalf("%q %v", got, err)
	}
	for status, reason := range map[int]string{200: "OK", 400: "Bad Request", 403: "Forbidden", 404: "Not Found",
		413: "Payload Too Large", 429: "Too Many Requests", 500: "Internal Server Error", 503: "Service Unavailable"} {
		b, err := Frame(now, status, []byte("x"))
		if err != nil || !strings.HasPrefix(string(b), "HTTP/1.1 "+itoa(status)+" "+reason+"\r\n") {
			t.Errorf("%d: %q %v", status, b, err)
		}
	}
	if b, err := Frame(now, 418, body); !errors.Is(err, ErrReply) || b != nil {
		t.Fatalf("%q %v", b, err)
	}
	// Header names and values that could break the framing are refused.
	bad := []Header{
		{"", "x"}, {"X Y", "x"}, {"X_Y", "x"}, {"X:Y", "x"}, {"X\r\n", "x"},
		{"Date", "x"}, {"content-type", "x"}, {"CONTENT-LENGTH", "x"}, {"Cache-Control", "x"},
		{"connection", "x"}, {"Transfer-Encoding", "x"},
		{"X-Yow-Cmd", "a\r\nX: y"}, {"X-Yow-Cmd", "a\n"}, {"X-Yow-Cmd", "\r"}, {"X-Yow-Cmd", "\x00"},
	}
	for _, h := range bad {
		if b, err := Frame(now, 200, body, h); !errors.Is(err, ErrReply) || b != nil {
			t.Errorf("%+v accepted: %q %v", h, b, err)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
