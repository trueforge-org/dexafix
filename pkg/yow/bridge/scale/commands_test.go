package scale

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// yowScale is a probed scale of the model with YOW's owner firmware.
func yowScale(t *testing.T, candidate string) *fake {
	f := newFake(t, candidate)
	f.mustProbe()
	return f
}

// owner answers the owner command with these values, one per call.
func (f *fake) owner(values ...[]byte) {
	payloads := make([][]byte, len(values))
	for i, v := range values {
		payloads[i] = EncodeTLV(0x170, v)
	}
	f.answer(0x170, payloads...)
}

// sentOwner lists the values of the owner commands written.
func (f *fake) sentOwner() [][]byte {
	var out [][]byte
	for _, p := range f.sent {
		if f.classic && len(p) > 4 {
			p = p[4:]
		}
		var d Decoder
		frames, err := d.Feed(p)
		if err == nil && len(frames) == 1 && frames[0].Command == 0x170 {
			v, _ := frames[0].Value(0x170)
			out = append(out, v)
		}
	}
	return out
}

func chunk(https, length byte, part string) []byte {
	return append([]byte{1, 5, 0, https, length}, part...)
}

func TestTheServerTargetIsWrittenInChunksAndReadBack(t *testing.T) {
	f := yowScale(t, "WBS06")
	host := "scale.example.net" // 17 bytes: three chunks
	ok := func(op byte) []byte { return []byte{1, op, 0, 1, 0} }
	f.owner(ok(2), ok(3), ok(3), ok(3), ok(4), chunk(1, 17, "scale."), chunk(1, 17, "exampl"), chunk(1, 17, "e.net"))
	got, err := f.session.SetServer(ctx, "Scale.Example.net", "https")
	if err != nil || got != (ServerWrite{host, "https", true, "2026-12-24T10:00:00.123456+00:00"}) {
		t.Fatal(got, err)
	}
	want := [][]byte{
		{1, 2, 7, 1, 17},
		append([]byte{1, 3, 7, 0, 6}, "scale."...),
		append([]byte{1, 3, 7, 6, 6}, "exampl"...),
		append([]byte{1, 3, 7, 12, 5}, "e.net"...),
		{1, 4, 7},
		{1, 5, 0}, {1, 5, 6}, {1, 5, 12},
	}
	if sent := f.sentOwner(); !slices.EqualFunc(sent, want, slices.Equal) {
		t.Fatal(sent)
	}
}

func TestAServerWriteThatGoesWrongFails(t *testing.T) {
	ok := func(op byte) []byte { return []byte{1, op, 0, 0, 0} }
	for name, c := range map[string]struct {
		host, transport, want string
		replies               [][]byte
	}{
		"bad host":        {"bad host", "http", "Use a hostname", nil},
		"bad transport":   {"a.example", "ftp", "does not support the requested transport", nil},
		"refused":         {"a.example", "http", "Owner target write rejected", [][]byte{{1, 2, 1, 0, 0}}},
		"no reply value":  {"a.example", "http", "Invalid owner target chunk", [][]byte{ok(2), ok(3), ok(3), ok(4), {1}}},
		"other host":      {"a.example", "http", "Stored owner target does not match", [][]byte{ok(2), ok(3), ok(3), ok(4), chunk(0, 1, "b")}},
		"other transport": {"a.co", "http", "Stored owner target does not match", [][]byte{ok(2), ok(3), ok(4), chunk(1, 4, "a.co")}},
		"unset":           {"a.co", "http", "Stored owner target does not match", [][]byte{ok(2), ok(3), ok(4), {1, 5, 2, 0, 0}}},
	} {
		f := yowScale(t, "WBS06")
		if c.replies != nil {
			f.owner(c.replies...)
		}
		if _, err := f.session.SetServer(ctx, c.host, c.transport); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Error(name, err)
		}
	}
	for _, candidate := range []string{"WBS06", "WBS03"} {
		f := yowScale(t, candidate)
		f.answer(0x170, nil)
		if _, err := f.session.SetServer(ctx, "a.example", "http"); err == nil || err.Error() != "Expected one WPP value 0x170" {
			t.Error(candidate, err)
		}
		if _, err := f.session.ReadServer(ctx); err == nil || err.Error() != "Expected one WPP value 0x170" {
			t.Error(candidate, err)
		}
	}
}

func TestReadingTheServerInChunks(t *testing.T) {
	f := yowScale(t, "WBS06")
	f.owner([]byte{1, 5, 2, 0, 0})
	if got, err := f.session.ReadServer(ctx); err != nil || !got.Supported || !*got.Unset || got.Host != nil {
		t.Fatal(got, err)
	}
	f.owner(chunk(0, 2, "ab"))
	if got, err := f.session.ReadServer(ctx); err != nil || *got.Host != "ab" || got.Transport != "http" || *got.Unset {
		t.Fatal(got, err)
	}
	for name, c := range map[string]struct {
		want    string
		replies [][]byte
	}{
		"short":          {"Invalid owner target chunk", [][]byte{{1, 5, 0, 0}}},
		"other command":  {"Invalid owner target chunk", [][]byte{{1, 4, 0, 0, 2, 'a'}}},
		"status":         {"Invalid owner target chunk", [][]byte{{1, 5, 1, 0, 2, 'a'}}},
		"unset too late": {"Invalid owner target chunk", [][]byte{chunk(0, 9, "abc"), {1, 5, 2, 0, 9}}},
		"scheme":         {"Invalid owner target chunk", [][]byte{chunk(2, 2, "ab")}},
		"no length":      {"Invalid owner target chunk", [][]byte{chunk(0, 0, "ab")}},
		"long":           {"Invalid owner target chunk", [][]byte{chunk(0, 64, "ab")}},
		"empty part":     {"Invalid owner target chunk", [][]byte{chunk(0, 2, "")}},
		"big part":       {"Invalid owner target chunk", [][]byte{chunk(0, 20, "abcdefg")}},
		"changed":        {"Owner target changed while reading", [][]byte{chunk(0, 9, "abc"), chunk(0, 8, "def")}},
		"overrun":        {"Owner target response exceeds declared length", [][]byte{chunk(0, 2, "abc")}},
		"not ascii":      {"'ascii' codec can't decode byte 0xff in position 0: ordinal not in range(128)", [][]byte{chunk(0, 1, "\xff")}},
	} {
		f.owner(c.replies...)
		if _, err := f.session.ReadServer(ctx); err == nil || err.Error() != c.want {
			t.Error(name, err)
		}
	}
}

func TestTheClassicServerTarget(t *testing.T) {
	f := yowScale(t, "WBS03")
	echo := func(op byte, host string) []byte { return append([]byte{1, op, 0, byte(len(host))}, host...) }
	f.owner(echo(1, "a.example"), echo(0, "a.example"))
	got, err := f.session.SetServer(ctx, "a.example", "http")
	if err != nil || got.Host != "a.example" || got.Transport != "http" {
		t.Fatal(got, err)
	}
	if want := [][]byte{append([]byte{1, 1, 9}, "a.example"...), {1, 0, 0}}; !slices.EqualFunc(f.sentOwner(), want, slices.Equal) {
		t.Fatal(f.sentOwner())
	}
	f.owner(echo(1, "b.example"))
	if _, err := f.session.SetServer(ctx, "a.example", "http"); err == nil || err.Error() != "Owner target write rejected" {
		t.Fatal(err)
	}
	f.owner([]byte{1, 0, 2, 0})
	if got, err := f.session.ReadServer(ctx); err != nil || !*got.Unset {
		t.Fatal(got, err)
	}
	for want, reply := range map[string][]byte{
		"Invalid owner target response": {1, 0, 0, 2, 'a'},
		"Owner target rejected: 3":      {1, 0, 3, 0},
		"'ascii' codec can't decode byte 0x80 in position 0: ordinal not in range(128)": {1, 0, 0, 1, 0x80},
	} {
		f.owner(reply)
		if _, err := f.session.ReadServer(ctx); err == nil || err.Error() != want {
			t.Error(want, err)
		}
	}
}

func TestStoredWifiShowsItsNameOnly(t *testing.T) {
	value := []byte("\x07Test AP\x08password")
	f := yowScale(t, "WBS03")
	f.answer(0x104, EncodeTLV(0x104, value))
	got, err := f.session.ReadWifi(ctx)
	if err != nil || *got.SSID != "Test AP" || got.Unset != nil || !got.Supported || got.ObservedAt == "" {
		t.Fatal(got, err)
	}
	f.answer(0x104, nil)
	got, err = f.session.ReadWifi(ctx)
	if err != nil || *got.SSID != "" || !*got.Unset || !got.Supported {
		t.Fatal(got, err)
	}
	const invalid = "Invalid stored Wi-Fi response"
	long := append([]byte("\x01a"), append([]byte{65}, make([]byte, 65)...)...)
	for name, c := range map[string]struct {
		payload []byte
		want    string
	}{
		"empty value": {EncodeTLV(0x104, nil), invalid},
		"other value": {EncodeTLV(0x105, []byte{0}), "Expected one WPP value 0x104"},
		"no password": {EncodeTLV(0x104, []byte("\x07Test AP")), invalid},
		"truncated":   {EncodeTLV(0x104, value[:len(value)-1]), invalid},
		"long secret": {EncodeTLV(0x104, long), invalid},
		"twice":       {append(EncodeTLV(0x104, value), EncodeTLV(0x104, value)...), "Expected one WPP value 0x104"},
		"not text":    {EncodeTLV(0x104, []byte{1, 0xff, 0}), "'utf-8' codec can't decode byte 0xff in position 0: invalid start byte"},
	} {
		f.answer(0x104, c.payload)
		if _, err := f.session.ReadWifi(ctx); err == nil || err.Error() != c.want {
			t.Error(name, err)
		}
	}
}

func TestJoiningWifi(t *testing.T) {
	stored := func(ssid string) []byte { return EncodeTLV(0x104, append(append([]byte{byte(len(ssid))}, ssid...), 0)) }
	f := yowScale(t, "WBS06")
	for _, c := range []struct {
		result []byte
		name   string
		status string
		match  bool
	}{{[]byte{0, 0}, "Home", "success", true}, {[]byte{0, 1, 9}, "Other", "failed", false}} {
		f.override = func(got Frame) bool {
			switch got.Command {
			case 0x103:
				f.reply(frame(0x103, EncodeTLV(0x106, c.result)))
			case 0x104:
				f.reply(frame(0x104, stored(c.name)))
			}
			return true
		}
		f.session.mtu = 182
		got, err := f.session.ConnectWifi(ctx, "Home", "password123")
		if err != nil || got != (WifiJoin{c.name, c.match, c.status, "2026-12-24T10:00:00.123456+00:00"}) {
			t.Fatal(got, err)
		}
	}
	want := frame(0x103, append(EncodeTLV(0x104, []byte("\x04Home\x0bpassword123")), EncodeTLV(0x113, nil)...))
	if !slices.ContainsFunc(f.sent, func(p []byte) bool { return slices.Equal(p, want) }) {
		t.Fatalf("%x", f.sent)
	}
	for want, reply := range map[string][]byte{
		"Expected one WPP value 0x106":    nil,
		"Missing Wi-Fi connection result": EncodeTLV(0x106, []byte{0}),
	} {
		f.answer(0x103, reply)
		if _, err := f.session.ConnectWifi(ctx, "Home", "password123"); err == nil || err.Error() != want {
			t.Error(want, err)
		}
	}
	f.answer(0x103, EncodeTLV(0x106, []byte{0, 0}))
	join := f.override
	f.override = func(got Frame) bool {
		if got.Command == 0x104 {
			f.reply(frame(0x104, EncodeTLV(0x104, nil)))
			return true
		}
		return join(got)
	}
	if _, err := f.session.ConnectWifi(ctx, "Home", "password123"); err == nil || err.Error() != "Invalid stored Wi-Fi response" {
		t.Fatal(err)
	}
	before := len(f.sent)
	for _, c := range [][2]string{{"", "password"}, {strings.Repeat("a", 33), "password"}, {"é", "password"}, {"a", "passworé"}, {"a", "short"}, {"a", strings.Repeat("p", 64)}} {
		_, err := f.session.ConnectWifi(ctx, c[0], c[1])
		if err == nil || err.Error() != "Use a 1–32 byte ASCII SSID and 8–63 byte ASCII WPA2 password" {
			t.Error(c, err)
		}
	}
	if len(f.sent) != before {
		t.Fatal("sent")
	}
}

func TestSettingTheClock(t *testing.T) {
	f := yowScale(t, "WBS03")
	if got, err := f.session.SetTime(ctx, 1793000000, -3600, 1800000000, 7200); err != nil || !got.Acknowledged {
		t.Fatal(got, err)
	}
	before := len(f.sent)
	for _, c := range [][4]int64{{-1, 0, 0, 0}, {1 << 32, 0, 0, 0}, {0, 86401, 0, 0}, {0, -86401, 0, 0}, {0, 0, -1, 0}, {0, 0, 1 << 32, 0}, {0, 0, 0, 86401}, {0, 0, 0, -86401}} {
		if _, err := f.session.SetTime(ctx, c[0], c[1], c[2], c[3]); err == nil || err.Error() != "Invalid clock fields" {
			t.Error(c, err)
		}
	}
	if len(f.sent) != before {
		t.Fatal("sent")
	}
}

// otaScale is a probed scale ready to be flashed: WS-30 has no window rules of its own.
func otaScale(t *testing.T, packet, window int) *fake {
	f := newFake(t, "WBS06", func(f *fake, _ *Options) { f.packet, f.window = packet, window })
	f.mustProbe()
	return f
}

func startReply(offered, window int) []byte {
	return append(append([]byte{0}, u16(offered)...), byte(window))
}

func TestEveryLimitOfTheSTARTReplyHolds(t *testing.T) {
	const invalid = "Invalid OTA packet/window size"
	for name, c := range map[string]struct {
		reply []byte
		want  string
	}{
		"short":     {[]byte{0, 0, 64}, "OTA START rejected or malformed"},
		"rejected":  {[]byte{1, 0, 64, 3}, "OTA START rejected or malformed"},
		"no packet": {startReply(0, 3), invalid},
		"over 512":  {startReply(513, 3), invalid},
		"no window": {startReply(64, 0), invalid},
		"window 33": {startReply(64, 33), invalid},
		"tiny":      {startReply(19, 3), "BLE negotiated write size is too small"},
	} {
		f := otaScale(t, 64, 3)
		f.answer(0x401, c.reply)
		if _, err := f.install(make([]byte, 100)); err == nil || err.Error() != c.want || !f.session.OTAStarted() || f.total != 0 {
			t.Error(name, err)
		}
		if n := len(f.commands()); f.commands()[n-1] != 0x401 {
			t.Error(name, "START was repeated or data sent")
		}
	}
	f := newFake(t, "WBS06", profile("WBS13", "Body Smart", 2, 1311))
	f.mustProbe()
	if _, err := f.install(make([]byte, 100)); err == nil || err.Error() != "WBS13 OTA window differs from the reviewed BLE protocol" {
		t.Fatal(err)
	}
}

func TestATransferThatGoesWrongStopsAndSendsNothingAgain(t *testing.T) {
	ack := func(f *fake, reply []byte) func(int) error {
		return func(n int) error {
			if n == f.window && reply != nil {
				f.reply(reply)
			}
			return nil
		}
	}
	for name, c := range map[string]struct {
		want   string
		chunks int
		data   func(f *fake) func(int) error
	}{
		"write fails": {"write failed", 2, func(*fake) func(int) error {
			return func(n int) error { return map[bool]error{true: errSwallowed}[n == 2] }
		}},
		"no acknowledgment": {"scale response timed out", 3, func(f *fake) func(int) error { return ack(f, nil) }},
		"loaded ack":        {"Invalid OTA progress acknowledgment", 3, func(f *fake) func(int) error { return ack(f, frame(0x402, []byte{1})) }},
		"complete too soon": {"Unexpected OTA response order", 3, func(f *fake) func(int) error { return ack(f, frame(0x403, nil)) }},
		"error frame":       {"Scale rejected command 0x401: 1", 3, func(f *fake) func(int) error { return ack(f, frame(0x100, EncodeTLV(0x110, []byte{4, 1, 0, 0, 0, 1}))) }},
		"disconnect":        {"Scale disconnected", 1, func(f *fake) func(int) error { return func(int) error { f.session.Disconnected(); return nil } }},
	} {
		f := otaScale(t, 64, 3)
		f.session.timings.OTAAck = 20 * time.Millisecond
		f.data = c.data(f)
		if name == "disconnect" {
			f.window = 1
		}
		_, err := f.install(make([]byte, 640))
		if err == nil || err.Error() != c.want || f.count != c.chunks {
			t.Error(name, err, f.count)
		}
	}
}

func TestTheCompletionIsCheckedToo(t *testing.T) {
	last := func(f *fake, replies ...[]byte) {
		f.data = func(n int) error {
			if n == 2 {
				for _, r := range replies {
					f.reply(r)
				}
			}
			return nil
		}
	}
	const invalid = "Invalid OTA completion response"
	for name, c := range map[string]struct {
		want    string
		replies [][]byte
	}{
		"silence":      {"scale response timed out", nil},
		"loaded 403":   {invalid, [][]byte{frame(0x403, []byte{1})}},
		"loaded 402":   {invalid, [][]byte{frame(0x402, []byte{1})}},
		"error frame":  {invalid, [][]byte{frame(0x100, nil)}},
		"bad framing":  {"Invalid WPP frame header", [][]byte{{9, 9, 9, 9, 9}}},
		"late ack, ok": {"", [][]byte{frame(0x402, nil), frame(0x403, nil)}},
	} {
		f := otaScale(t, 64, 3)
		f.session.timings.OTAComplete = 20 * time.Millisecond
		last(f, c.replies...)
		_, err := f.install(make([]byte, 100))
		if got := errText(err); got != c.want {
			t.Error(name, err)
		}
	}
	f := otaScale(t, 64, 3)
	f.session.timings.OTAComplete = time.Nanosecond
	last(f, frame(0x402, nil), frame(0x402, nil))
	if _, err := f.install(make([]byte, 100)); !errors.Is(err, ErrTimeout) {
		t.Fatal(err)
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestATransferIsCancelledBeforeSTARTOnly(t *testing.T) {
	f := otaScale(t, 64, 1)
	done, cancel := context.WithCancel(ctx)
	cancel()
	before := len(f.sent)
	if _, err := f.session.Install(done, make([]byte, 100), nil); !errors.Is(err, context.Canceled) || len(f.sent) != before || f.session.OTAStarted() {
		t.Fatal(err)
	}
	running, stop := context.WithCancel(ctx)
	defer stop()
	f.session.timings.OTAPause = time.Millisecond
	stages := []string{}
	_, err := f.session.Install(running, make([]byte, 200), func(stage string, _, _ int) {
		stages = append(stages, stage)
		stop()
	})
	if err != nil || f.total != 200 || stages[len(stages)-1] != StageComplete {
		t.Fatal(err, stages)
	}
}

func TestAFailedRequestEndsEveryCommand(t *testing.T) {
	f := yowScale(t, "WBS06")
	f.writeErr = func([]byte) error { return errSwallowed }
	s := f.session
	_, e1 := s.CompleteSetup(ctx)
	_, e2 := s.ReadServer(ctx)
	_, e3 := s.SetServer(ctx, "a.example", "http")
	_, e4 := s.ReadWifi(ctx)
	_, e5 := s.ConnectWifi(ctx, "a", "password")
	_, e6 := s.SetTime(ctx, 1, 0, 0, 0)
	_, e7 := f.install(make([]byte, 100))
	for i, err := range []error{e1, e2, e3, e4, e5, e6, e7} {
		if !errors.Is(err, errSwallowed) {
			t.Error(i, err)
		}
	}
	if !s.OTAStarted() {
		t.Error("a START whose write failed may have arrived")
	}
	// The classic server write fails the same way.
	f = yowScale(t, "WBS03")
	f.writeErr = func([]byte) error { return errSwallowed }
	if _, err := f.session.SetServer(ctx, "a.example", "http"); !errors.Is(err, errSwallowed) {
		t.Error(err)
	}
}
