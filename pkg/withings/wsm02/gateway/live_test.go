package matgateway

import (
	"context"
	"encoding/json"
	"math/bits"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/gateway"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	matproto "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
)

const testSecret = "0123456789abcdef0123456789abcdef"

var (
	testKeyA = matlive.Key{1}
	testKeyB = matlive.Key{2}
	testAddr = netip.MustParseAddrPort("192.0.2.10:8446")
)

func testTag(key matlive.Key, data []byte) uint64 {
	k0, k1 := uint64(0), uint64(0)
	for i := range 8 {
		k0 |= uint64(key[i]) << (8 * i)
		k1 |= uint64(key[i+8]) << (8 * i)
	}
	v0, v1, v2, v3 := k0^0x736f6d6570736575, k1^0x646f72616e646f6d, k0^0x6c7967656e657261, k1^0x7465646279746573
	round := func() {
		v0 += v1
		v1 = bits.RotateLeft64(v1, 13) ^ v0
		v0 = bits.RotateLeft64(v0, 32)
		v2 += v3
		v3 = bits.RotateLeft64(v3, 16) ^ v2
		v0 += v3
		v3 = bits.RotateLeft64(v3, 21) ^ v0
		v2 += v1
		v1 = bits.RotateLeft64(v1, 17) ^ v2
		v2 = bits.RotateLeft64(v2, 32)
	}
	block := func(m uint64) { v3 ^= m; round(); round(); v0 ^= m }
	n := len(data)
	for ; len(data) >= 8; data = data[8:] {
		block(uint64(data[0]) | uint64(data[1])<<8 | uint64(data[2])<<16 | uint64(data[3])<<24 |
			uint64(data[4])<<32 | uint64(data[5])<<40 | uint64(data[6])<<48 | uint64(data[7])<<56)
	}
	var last [8]byte
	copy(last[:], data)
	last[7] = byte(n)
	block(uint64(last[0]) | uint64(last[1])<<8 | uint64(last[2])<<16 | uint64(last[3])<<24 |
		uint64(last[4])<<32 | uint64(last[5])<<40 | uint64(last[6])<<48 | uint64(last[7])<<56)
	v2 ^= 0xff
	for range 4 {
		round()
	}
	return v0 ^ v1 ^ v2 ^ v3
}

func testFrame(key matlive.Key, seq, uptime uint32) []byte {
	p := make([]byte, matlive.FrameSize)
	copy(p, matlive.TelemetryMagic)
	p[4] = matlive.Version1
	for i, v := range [4]byte{byte(seq), byte(seq >> 8), byte(seq >> 16), byte(seq >> 24)} {
		p[8+i] = v
	}
	for i, v := range [4]byte{byte(uptime), byte(uptime >> 8), byte(uptime >> 16), byte(uptime >> 24)} {
		p[12+i] = v
	}
	tag := testTag(key, p[:56])
	for i := range 8 {
		p[56+i] = byte(tag >> (8 * i))
	}
	return p
}

type liveAPI struct {
	mu     sync.Mutex
	frames []matapi.LiveFrame
	fail   atomic.Bool
	body   []byte
	hdrs   []matproto.Header
	status int
}

func (a *liveAPI) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case matapi.PathLiveFrame:
			if a.fail.Load() {
				w.WriteHeader(500)
				return
			}
			var f matapi.LiveFrame
			if err := json.NewDecoder(r.Body).Decode(&f); err != nil {
				w.WriteHeader(400)
				return
			}
			a.mu.Lock()
			a.frames = append(a.frames, f)
			a.mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true}`))
		case matapi.PathRequest:
			a.mu.Lock()
			st, body, hdrs := a.status, a.body, a.hdrs
			a.mu.Unlock()
			if st == 0 {
				st = 200
			}
			if body == nil {
				body = []byte(`{"status":0}`)
			}
			w.WriteHeader(st)
			_ = json.NewEncoder(w).Encode(matapi.Response{Status: 200, Body: body, Headers: hdrs})
		}
	})
}

func (a *liveAPI) got() []matapi.LiveFrame {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]matapi.LiveFrame(nil), a.frames...)
}

func newTestLive(t *testing.T, opts LiveOptions) (*Live, *liveAPI) {
	t.Helper()
	a := &liveAPI{}
	c := matapi.InProcess(a.handler(t), testSecret)
	return NewLive(c, opts), a
}

func sessionRequest(t *testing.T, mac string) (*gateway.Request, *matproto.Request) {
	t.Helper()
	body := []byte("action=new&auth=" + mac + "&hash=" + strings.Repeat("a", 64))
	req := httptest.NewRequest("POST", "/session", strings.NewReader(string(body)))
	p, err := matproto.Parse("POST", "/session", "", "", body)
	if err != nil {
		t.Fatal(err)
	}
	return &gateway.Request{Request: req, Body: body, ClientAddr: "192.0.2.10", Secure: true, ID: "id"}, p
}

func liveReply(key matlive.Key, target, cmd string) matapi.Response {
	return matapi.Response{Status: 200, Body: []byte(`{"status":0}`), Headers: []matproto.Header{
		{Name: matlive.HeaderLiveKey, Value: key.Hex()},
		{Name: matlive.HeaderLiveTarget, Value: target},
		{Name: matlive.HeaderCommand, Value: cmd},
	}}
}

func TestTheLiveEndpointArmsOnlyFromAValidTlsReply(t *testing.T) {
	now := time.Unix(1800000000, 0)
	l, _ := newTestLive(t, LiveOptions{TTL: time.Minute, Now: func() time.Time { return now }})
	r, p := sessionRequest(t, "00:11:22:aa:bb:cc")
	target := "192.0.2.1:8446"
	good := liveReply(testKeyA, target, string(matlive.CommandLive))
	for name, tc := range map[string]struct {
		r    *gateway.Request
		p    *matproto.Request
		resp matapi.Response
	}{
		"plain HTTP":     {&gateway.Request{Secure: false}, p, good},
		"other status":   {r, p, matapi.Response{Status: 503, Body: good.Body, Headers: good.Headers}},
		"bad body":       {r, p, matapi.Response{Status: 200, Body: []byte("{"), Headers: good.Headers}},
		"no status":      {r, p, matapi.Response{Status: 200, Body: []byte("{}"), Headers: good.Headers}},
		"refused status": {r, p, matapi.Response{Status: 200, Body: []byte(`{"status":2555}`), Headers: good.Headers}},
		"missing key":    {r, p, matapi.Response{Status: 200, Body: good.Body, Headers: good.Headers[1:]}},
		"missing target": {r, p, matapi.Response{Status: 200, Body: good.Body, Headers: []matproto.Header{good.Headers[0], good.Headers[2]}}},
		"short key":      {r, p, liveReply(matlive.Key{}, target, "live")},
		"bad key hex": {r, p, matapi.Response{Status: 200, Body: good.Body, Headers: []matproto.Header{
			{Name: matlive.HeaderLiveKey, Value: strings.Repeat("z", 32)}, {Name: matlive.HeaderLiveTarget, Value: target}, {Name: matlive.HeaderCommand, Value: "live"}}}},
		"zero key":                  {r, p, liveReply(matlive.Key{}, target, "live")},
		"bad target":                {r, p, liveReply(testKeyA, "mat.example", "live")},
		"wrong kind":                {r, &matproto.Request{Kind: matproto.KindDetail}, liveReply(testKeyA, target, "reboot")},
		"unknown key without login": {r, &matproto.Request{Kind: matproto.KindDetail}, liveReply(testKeyA, target, "live")},
	} {
		t.Run(name, func(t *testing.T) {
			l.observe(tc.r, tc.p, tc.resp)
		})
	}
	if got := l.Stats().Bindings; got != 0 {
		t.Fatalf("%d bindings after invalid replies", got)
	}
	// A new-session reply with lower-case header names arms the mat.
	lr := liveReply(testKeyA, target, "live")
	for i := range lr.Headers {
		lr.Headers[i].Name = strings.ToLower(lr.Headers[i].Name)
	}
	l.observe(r, p, lr)
	if got := l.Stats(); got.Bindings != 1 || got.Armed != 1 {
		t.Fatalf("stats %+v", got)
	}
	// A later TLS reply with the live command and the same key keeps the binding; a known keyhint
	// on a reply without a login names the mat by key.
	l.observe(r, &matproto.Request{Kind: matproto.KindDetail}, liveReply(testKeyA, target, "LIVE"))
	if got := l.Stats().Bindings; got != 1 {
		t.Fatalf("bindings %d", got)
	}
	// A new key for the same mat replaces the old one in the key index.
	l.observe(r, p, liveReply(testKeyB, target, "live"))
	if got := l.Stats().Bindings; got != 1 || l.byKey[testKeyA.Hex()] != "" || l.byKey[testKeyB.Hex()] != "001122AABBCC" {
		t.Fatalf("bindings %d keys %v", got, l.byKey)
	}
}

func TestTheLiveEndpointRejectsBadKeysAndBoundsItsMemory(t *testing.T) {
	l, _ := newTestLive(t, LiveOptions{TTL: time.Minute, MaxMats: 2})
	_, p := sessionRequest(t, "00:11:22:aa:bb:cc")
	target := "192.0.2.1:8446"
	for _, text := range []string{"", "abcd", strings.Repeat("z", 32), (matlive.Key{}).Hex()} {
		if _, ok := parseLiveKey(text); ok {
			t.Errorf("parseLiveKey(%q) accepted", text)
		}
	}
	l.arm("001122AABBCC", testKeyA, time.Now().Add(time.Minute))
	l.arm("001122AABBCC", testKeyA, time.Now().Add(time.Minute)) // same key again
	r2, p2 := sessionRequest(t, "00:11:22:aa:bb:cd")
	l.observe(r2, p2, liveReply(testKeyB, target, "live"))
	r3, p3 := sessionRequest(t, "00:11:22:aa:bb:ce")
	l.observe(r3, p3, liveReply(matlive.Key{3}, target, "live"))
	if got := l.Stats().Bindings; got != 2 {
		t.Fatalf("bindings %d", got)
	}
	// The hub refuses a third mat when it is already full, even if the binding cap is higher.
	l.o.MaxMats = 3
	l.hub.Arm("extra", matlive.Key{4}, time.Now().Add(time.Hour))
	r4, p4 := sessionRequest(t, "00:11:22:aa:bb:cf")
	l.observe(r4, p4, liveReply(matlive.Key{5}, target, "live"))
	if got := l.Stats().Bindings; got != 2 {
		t.Fatalf("bindings %d after hub refusal", got)
	}
	// An expiry already in the past is refused.
	l.arm("001122AABBCC", testKeyA, time.Now().Add(-time.Second))
	if matReplyOK([]byte(`{"status":0}`)) != true || matReplyOK([]byte(`{"status":1}`)) != false || matReplyOK([]byte("{")) != false || matReplyOK([]byte(`{}`)) != false {
		t.Fatal("matReplyOK")
	}
	_ = p
}

func TestTheLiveEndpointExpiresBindingsAndFeedsTheForwardQueue(t *testing.T) {
	now := time.Unix(1800000000, 0)
	clock := func() time.Time { return now }
	l, _ := newTestLive(t, LiveOptions{TTL: time.Minute, Queue: 1, Now: clock})
	r, p := sessionRequest(t, "00:11:22:aa:bb:cc")
	l.observe(r, p, liveReply(testKeyA, "192.0.2.1:8446", "live"))
	l.handleDatagram(gateway.Datagram{From: testAddr, Data: testFrame(testKeyA, 1, 1000)})
	if len(l.queue) != 1 {
		t.Fatalf("queue %d", len(l.queue))
	}
	l.handleDatagram(gateway.Datagram{From: testAddr, Data: testFrame(testKeyA, 2, 2000)})
	if got := l.Stats().Dropped; got != 1 {
		t.Fatalf("dropped %d", got)
	}
	now = now.Add(2 * time.Minute)
	l.tick()
	if got := l.Stats(); got.Bindings != 0 || got.Armed != 0 {
		t.Fatalf("stats after expiry %+v", got)
	}
	l.queue = make(chan matapi.LiveFrame, 1)
	l.handleDatagram(gateway.Datagram{From: testAddr, Data: testFrame(testKeyA, 3, 3000)})
	if len(l.queue) != 0 {
		t.Fatal("a frame of an expired binding was accepted")
	}
}

func TestTheLiveEndpointStartsServesAndShutsDown(t *testing.T) {
	a := &liveAPI{}
	c := matapi.InProcess(a.handler(t), testSecret)
	empty := NewLive(c, LiveOptions{})
	if empty.Addr() != nil {
		t.Fatal("an unstarted endpoint has an address")
	}
	if err := empty.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	empty.Close()
	empty.Close()
	bad := NewLive(c, LiveOptions{Listen: "not an address"})
	if err := bad.Start(context.Background()); err == nil {
		t.Fatal("a bad address was accepted")
	}
	bad.Close()

	matConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { matConn.Close() })
	matPort := uint16(matConn.LocalAddr().(*net.UDPAddr).Port)
	now := time.Unix(1800000000, 0)
	l := NewLive(c, LiveOptions{Listen: "127.0.0.1:0", MatPort: matPort, TTL: time.Minute, Queue: 2, Now: func() time.Time { return now }})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := l.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := l.Start(ctx); err == nil {
		t.Fatal("a second Start was accepted")
	}
	if l.Addr() == nil {
		t.Fatal("no address after Start")
	}
	// A second endpoint cannot bind the same UDP address.
	occupied := NewLive(c, LiveOptions{Listen: l.Addr().String()})
	if err := occupied.Start(ctx); err == nil {
		t.Fatal("the occupied UDP address was accepted")
	}

	r, p := sessionRequest(t, "00:11:22:aa:bb:cc")
	l.observe(r, p, liveReply(testKeyA, "192.0.2.1:8446", "live"))
	if _, err := matConn.WriteToUDP(testFrame(testKeyA, 1, 1000), l.Addr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	_ = matConn.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 64)
	n, _, err := matConn.ReadFromUDP(buf)
	if err != nil {
		t.Fatal(err)
	}
	ctrl, err := matlive.DecodeControl(buf[:n], testKeyA)
	if err != nil || ctrl.Op != matlive.OpStart {
		t.Fatalf("control %+v %v", ctrl, err)
	}
	waitFor(t, func() bool { return l.Stats().Forwarded == 1 })
	got := a.got()
	if len(got) != 1 || got[0].Mat != "001122AABBCC" || got[0].Frame.TxSeq != 1 || got[0].At != now.UnixMilli() {
		t.Fatalf("forwarded %+v", got)
	}
	a.fail.Store(true)
	if _, err := matConn.WriteToUDP(testFrame(testKeyA, 2, 2000), l.Addr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return l.Stats().Failed == 1 })
	a.fail.Store(false)
	l.Close()
	l.Close()

	// An unexpected read error of the socket is reported.
	ur := NewLive(c, LiveOptions{Listen: "127.0.0.1:0"})
	if err := ur.Start(ctx); err != nil {
		t.Fatal(err)
	}
	ur.mu.Lock()
	raw := ur.conn
	ur.mu.Unlock()
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ur.Err():
		if err == nil {
			t.Fatalf("err %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no error from the live listener")
	}
	ur.Close()
}

func TestTheGatewayHandlerObservesTlsReplyHeaders(t *testing.T) {
	a := &liveAPI{hdrs: []matproto.Header{
		{Name: matlive.HeaderLiveKey, Value: testKeyA.Hex()},
		{Name: matlive.HeaderLiveTarget, Value: "192.0.2.1:8446"},
		{Name: matlive.HeaderCommand, Value: string(matlive.CommandLive)},
	}}
	c := matapi.InProcess(a.handler(t), testSecret)
	l := NewLive(c, LiveOptions{TTL: time.Minute})
	body := []byte("action=new&auth=00:11:22:aa:bb:cc&hash=" + strings.Repeat("a", 64))
	req := httptest.NewRequest("POST", "/session", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rep := handler{client: c, live: l}.handle(&gateway.Request{Request: req, Body: body, ClientAddr: "192.0.2.10", Secure: true, ID: "id"})
	if len(rep.Raw) == 0 || l.Stats().Bindings != 1 {
		t.Fatalf("reply %q, stats %+v", rep.Raw, l.Stats())
	}
	l2 := NewLive(c, LiveOptions{TTL: time.Minute})
	handler{client: c, live: l2}.handle(&gateway.Request{Request: req, Body: body, ClientAddr: "192.0.2.10", Secure: false, ID: "id"})
	if l2.Stats().Bindings != 0 {
		t.Fatal("plain HTTP armed the live stream")
	}
}

func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("condition not reached")
}
