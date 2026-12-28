package scale

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/upstream"
)

var probeFrame = []byte{1, 1, 0, 0, 0, 1}

func TestTheProbeFrameIsGoldenAndSurvivesFragmentation(t *testing.T) {
	packet := frame(0x101, EncodeTLV(0x12a, probeFrame))
	if got := hex.EncodeToString(packet); got != "010101000a012a0006010100000001" {
		t.Fatal(got)
	}
	want := []Frame{{0x101, EncodeTLV(0x12a, probeFrame)}}
	for split := range len(packet) + 1 {
		var d Decoder
		a, err1 := d.Feed(packet[:split])
		b, err2 := d.Feed(packet[split:])
		if got := append(a, b...); err1 != nil || err2 != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(split, got, err1, err2)
		}
	}
	resets := 0
	serial := SerialDecoder{OnReset: func() { resets++ }}
	stream := append([]byte{1, 0}, must(SerialPacket(packet[:7]))...)
	stream = append(stream, must(SerialPacket(append(append([]byte{}, packet[7:]...), frame(0x113, nil)...)))...)
	var got []uint16
	for i := range stream {
		frames, err := serial.Feed(stream[i : i+1])
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range frames {
			got = append(got, f.Command)
		}
	}
	if resets != 1 || !reflect.DeepEqual(got, []uint16{0x101, 0x113}) {
		t.Fatal(resets, got)
	}
	// Without a callback a reset is just dropped.
	if frames, err := (&SerialDecoder{}).Feed([]byte{1, 0}); err != nil || frames != nil {
		t.Fatal(frames, err)
	}
}

func TestMalformedFramesAreRefused(t *testing.T) {
	refused := func(err error, message string) {
		t.Helper()
		if !IsProtocol(err) || err.Error() != message {
			t.Errorf("got %v, want %q", err, message)
		}
	}
	for _, bad := range [][]byte{{1, 1, 1, 0xff, 0xff}, {2, 1, 1, 0, 0}} {
		var d Decoder
		_, err := d.Feed(bad)
		refused(err, "Invalid WPP frame header")
		if len(d.buffer) != 0 {
			t.Error("the buffer is kept")
		}
	}
	_, err := Frame{1, []byte{0, 1, 0, 5, 'a'}}.TLVs()
	refused(err, "Truncated WPP TLV value")
	_, err = Frame{1, []byte{0, 1, 0}}.TLVs()
	refused(err, "Truncated WPP TLV header")
	_, err = Frame{1, []byte{0}}.Value(1)
	refused(err, "Truncated WPP TLV header")
	_, err = Frame{1, append(EncodeTLV(1, nil), EncodeTLV(1, nil)...)}.Value(1)
	refused(err, "Expected one WPP value 0x1")
	for in, message := range map[string]string{
		"\x01\x01\xff\xff":                     "Invalid SPP length",
		"\x01\x01\x00\x00":                     "Invalid SPP length",
		"\x02\x01":                             "Invalid SPP frame",
		"\x01\x02":                             "Invalid SPP frame",
		"\x01\x01\x00\x05\x02\x00\x00\x00\x00": "Invalid WPP frame header",
	} {
		_, err := (&SerialDecoder{}).Feed([]byte(in))
		refused(err, message)
	}
	_, err = Encode(1, make([]byte, 8193))
	refused(err, "WPP frame too large")
	for _, n := range []int{0, 8193} {
		_, err = SerialPacket(make([]byte, n))
		refused(err, "Invalid serial packet size")
	}
}

func TestHostnameLimits(t *testing.T) {
	for in, want := range map[string]string{"SCALES.example.com": "scales.example.com", "192.168.1.12": "192.168.1.12", "0.0.0.0": "0.0.0.0"} {
		if got, err := Hostname(in, 48); err != nil || got != want {
			t.Error(in, got, err)
		}
	}
	const form = "Use a hostname or IPv4 address without a scheme, port, or path"
	for in, message := range map[string]string{
		"":                      "Hostname must be 1–48 ASCII bytes",
		strings.Repeat("a", 49): "Hostname must be 1–48 ASCII bytes",
		"https://example.com":   form,
		"example.com:80":        form,
		"a..com":                form,
		"-bad.com":              form,
		"withings.net":          "Use your own server hostname",
		"scalews.withings.net":  "Use your own server hostname",
		"WITHINGS.com":          "Use your own server hostname",
		"999.1.1.1":             "Octet 999 (> 255) not permitted in '999.1.1.1'",
		"01.2.3.4":              "Leading zeros are not permitted in '01' in '01.2.3.4'",
		"1.2.3.1234":            "At most 3 characters permitted in '1234' in '1.2.3.1234'",
		"bé":                    `'ascii' codec can't encode character '\xe9' in position 1: ordinal not in range(128)`,
		"ć":                     `'ascii' codec can't encode character '\u0107' in position 0: ordinal not in range(128)`,
		"😀":                     `'ascii' codec can't encode character '\U0001f600' in position 0: ordinal not in range(128)`,
		"aéé":                   `'ascii' codec can't encode characters in position 1-2: ordinal not in range(128)`,
	} {
		_, err := Hostname(in, 48)
		var e *Error
		if !errors.As(err, &e) || e.Kind != ValueError || e.Message != message {
			t.Errorf("%q: %v, want %q", in, err, message)
		}
	}
}

func TestTextThatDoesNotDecodeIsWordedLikePython(t *testing.T) {
	for in, want := range map[string]string{
		"a\xffb":     "'utf-8' codec can't decode byte 0xff in position 1: invalid start byte",
		"é\xc3(":     "'utf-8' codec can't decode byte 0xc3 in position 2: invalid continuation byte",
		"ab\xe2\x82": "'utf-8' codec can't decode byte 0xe2 in position 2: unexpected end of data",
	} {
		if got := decodeError("utf-8", []byte(in)).Error(); got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
	if got := decodeError("ascii", []byte("a\x80")).Error(); got != "'ascii' codec can't decode byte 0x80 in position 1: ordinal not in range(128)" {
		t.Error(got)
	}
}

func TestProbeRepliesAreCheckedToTheByte(t *testing.T) {
	good := probeFor("WBS06").payload()
	value := good[4:]
	with := func(v []byte) Frame { return Frame{0x101, EncodeTLV(0x101, v)} }
	cases := map[string]struct {
		f    Frame
		want string
	}{
		"no value":         {Frame{0x101, nil}, "Expected one WPP value 0x101"},
		"no name":          {with(value[:4]), "Truncated probe string"},
		"short name":       {with(value[:6]), "Truncated probe string"},
		"no number":        {with(value[:len(value)-1]), "Truncated probe number"},
		"trailing":         {with(append(bytes.Clone(value), 0)), "Unexpected probe trailing data"},
		"name is not text": {with([]byte{0, 0, 0, 0, 1, 0xff}), "'utf-8' codec can't decode byte 0xff in position 0: invalid start byte"},
	}
	for name, c := range cases {
		if _, err := decodeProbe(c.f); err == nil || err.Error() != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestErrorsBecomeTheContractsErrors(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range []struct {
		err  error
		want ErrorInfo
	}{
		{cancelled.Err(), ErrorInfo{"CANCELLED", "Operation cancelled before OTA START", true}},
		{ErrTimeout, ErrorInfo{"TIMEOUT", "Scale response timed out; reconnect and probe before retrying", true}},
		{context.DeadlineExceeded, ErrorInfo{"TIMEOUT", "Scale response timed out; reconnect and probe before retrying", true}},
		{errDisconnected, ErrorInfo{"OPERATION_FAILED", "Scale disconnected", false}},
		{errors.New(""), ErrorInfo{"OPERATION_FAILED", "Error", false}},
		{errors.New(strings.Repeat("é", 300)), ErrorInfo{"OPERATION_FAILED", strings.Repeat("é", 240), false}},
	} {
		if got := Describe(c.err); got != c.want {
			t.Errorf("%v: %+v", c.err, got)
		}
	}
	var timeout interface{ Timeout() bool }
	if !errors.As(ErrTimeout, &timeout) || !timeout.Timeout() {
		t.Error("ErrTimeout is not a timeout")
	}
	if ErrTimeout.Error() == "" || !errors.Is(ErrTimeout, context.DeadlineExceeded) || IsProtocol(errDisconnected) || IsProtocol(ErrTimeout) {
		t.Error("error kinds")
	}
	if OutcomeUnknown.Code != "OTA_OUTCOME_UNKNOWN" || OutcomeUnknown.Retryable {
		t.Error(OutcomeUnknown)
	}
}

func TestTheDiscoveryFilterDropsUnnamedNeighbours(t *testing.T) {
	services := WPPServices()
	if len(services) != 8 {
		t.Fatal(services)
	}
	if !slices.ContainsFunc(services, func(s WPPService) bool {
		return s.Service == "00000000-0000-5749-5448-494e47530000" && s.Characteristic == "00000004-0000-5749-5448-494e47530000" && s.Profile == SharedWPPProfile
	}) {
		t.Fatal("WBS12 pair missing")
	}
	if !ScaleCandidate("", []string{"00000000-0000-5749-5448-494e47530000"}) {
		t.Error("WBS12 service not a candidate")
	}
	if ScaleCandidate("", nil) || ScaleCandidate("Headphones", []string{"180a"}) {
		t.Error("a neighbour is taken for a scale")
	}
	for _, s := range services {
		if !ScaleCandidate("", []string{strings.ToUpper(s.Service)}) {
			t.Error(s)
		}
		if info := s.Info(); info.WPPProfile != s.Profile || info.IdentityOnly != (s.Profile != "WBS06") {
			t.Error(info)
		}
	}
	if !ScaleCandidate("Body BC", nil) {
		t.Error("name")
	}
	for mtu, want := range map[int]int{0: 20, 23: 20, 185: 182, 600: 512} {
		if got := MaxWriteForMTU(mtu); got != want {
			t.Error(mtu, got)
		}
	}
}

// The server works out the clock fields; the bridge only encodes them.
func TestTheServersTimeVectorsAreEncodedAsGiven(t *testing.T) {
	var vectors []struct {
		UTCSeconds, Goff, Dst, Ngoff int64
		WPPHex                       string
	}
	if err := json.Unmarshal(upstream.TimeVectors(), &vectors); err != nil || len(vectors) == 0 {
		t.Fatal(err)
	}
	for _, v := range vectors {
		f := newFake(t, "WBS06")
		f.mustProbe()
		if _, err := f.session.SetTime(context.Background(), v.UTCSeconds, v.Goff, v.Dst, v.Ngoff); err != nil {
			t.Fatal(err)
		}
		var d Decoder
		frames, err := d.Feed(f.sent[len(f.sent)-1])
		if err != nil {
			t.Fatal(err)
		}
		if value, err := frames[0].Value(0x501); err != nil || hex.EncodeToString(value) != v.WPPHex {
			t.Error(hex.EncodeToString(value), v.WPPHex)
		}
	}
}

func TestASleepMatIsACandidateButOtherSleepNamesAreNot(t *testing.T) {
	const own, shared = "00000020-5749-5448-003F-000000000000", "00000000-0000-5749-5448-494e47530000"
	for _, name := range []string{"Sleep", "sleep analyzer", "Withings Sleep", "WSM02", "WSM02_1234", " Sleep-ab"} {
		if !SleepCandidate(name, nil) || !ScaleCandidate(name, nil) {
			t.Error(name)
		}
	}
	for _, name := range []string{"", "SleepIQ", "Sleepy", "Body Comp", "Withings"} {
		if SleepCandidate(name, nil) {
			t.Error(name)
		}
	}
	if !SleepCandidate("", []string{own}) || SleepCandidate("", []string{shared}) {
		t.Error("the shared service must not decide, the mat's own must")
	}
}
