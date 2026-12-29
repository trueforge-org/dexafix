package mainbackend

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/bits"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matgateway "github.com/trueforge-org/dexafix/pkg/withings/wsm02/gateway"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matsim "github.com/trueforge-org/dexafix/pkg/withings/wsm02/sim"
)

func postLiveFrame(t *testing.T, url, secretHeader string, body []byte) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "POST", url+matapi.PathLiveFrame, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if secretHeader != "" {
		req.Header.Set(yowapi.HeaderYow, secretHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestTheLiveFrameRouteTakesOnlyTheGatewaySecretAndPublishesValidatedFrames(t *testing.T) {
	b, _, _, _ := testMat(t)
	ctx := t.Context()
	srv := httptest.NewServer(b.InternalHandler())
	t.Cleanup(srv.Close)
	for _, wrong := range []string{"", "service-secret-0123456789abcdef", "worker-secret-0123456789abcdef"} {
		if code, _ := postLiveFrame(t, srv.URL, wrong, []byte(`{}`)); code != http.StatusUnauthorized {
			t.Errorf("wrong door %q: %d", wrong, code)
		}
	}
	ch, stop := b.SubscribeSleepLive()
	defer stop()
	c, err := matapi.New(srv.URL, nil, matDoor)
	if err != nil {
		t.Fatal(err)
	}
	in := matapi.LiveFrame{Mat: "00:11:22:aa:bb:cc", Frame: matlive.Frame{Version: matlive.Version1, TxSeq: 4, HR2: 58}, Missing: 1, Rebooted: true}
	if err := c.SendLiveFrame(ctx, in); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-ch:
		if got.Mat != matMAC || got.Frame.TxSeq != 4 || got.Frame.HR2 != 58 || got.Missing != 1 || !got.Rebooted || got.At == 0 {
			t.Fatalf("got %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no live frame reached the sink")
	}
	in2 := matapi.LiveFrame{Mat: matMAC, Frame: matlive.Frame{Version: matlive.Version2, TxSeq: 5}, At: 1234}
	if err := c.SendLiveFrame(ctx, in2); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-ch:
		if got.Mat != matMAC || got.Frame.Version != matlive.Version2 || got.At != 1234 {
			t.Fatalf("got %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no second live frame")
	}
	for name, body := range map[string]string{
		"not json":    `{`,
		"no mat":      `{"frame":{"Version":1}}`,
		"bad mat":     `{"mat":"xyz","frame":{"Version":1}}`,
		"bad version": `{"mat":"001122AABBCC","frame":{"Version":3}}`,
		"too large":   `{"unknown":"` + strings.Repeat("A", maxSleepLiveBody) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			code, _ := postLiveFrame(t, srv.URL, matDoor, []byte(body))
			if code != http.StatusBadRequest {
				t.Fatalf("status %d", code)
			}
		})
	}
}

func TestTheLiveFrameRouteNeedsTheMatSiteAndIsOffWithIt(t *testing.T) {
	t.Run("without a mat site", func(t *testing.T) {
		b := &Backend{}
		rec := httptest.NewRecorder()
		b.internalSleepLive(rec, httptest.NewRequest("POST", matapi.PathLiveFrame, strings.NewReader(`{}`)))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status %d", rec.Code)
		}
		if ch, stop := (&Backend{}).SubscribeSleepLive(); ch != nil {
			t.Fatal("a backend without the sink has a channel")
		} else {
			stop()
		}
		b2 := &Backend{yow: &yowFeature{}}
		rec = httptest.NewRecorder()
		b2.internalSleepLive(rec, httptest.NewRequest("POST", matapi.PathLiveFrame, strings.NewReader(`{}`)))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status %d", rec.Code)
		}
	})
	t.Run("disabled", func(t *testing.T) {
		b, _, _, _ := testMat(t)
		ctx := t.Context()
		if err := b.store.PutSetting(ctx, settingWSM02Enabled, valueDisabled); err != nil {
			t.Fatal(err)
		}
		if err := b.reloadSettings(ctx); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(b.InternalHandler())
		t.Cleanup(srv.Close)
		if code, _ := postLiveFrame(t, srv.URL, matDoor, []byte(`{}`)); code != http.StatusNotFound {
			t.Fatalf("status %d", code)
		}
	})
}

func TestTheLiveSinkBoundsSubscribersAndDropsWhenOneFallsBehind(t *testing.T) {
	l := newSleepLive()
	ch, stop := l.subscribe()
	for i := range sleepLiveSubscriberQueue + 10 {
		l.publish(matapi.LiveFrame{Mat: matMAC, At: int64(i)})
	}
	if got := l.dropped.Load(); got != 10 {
		t.Fatalf("dropped %d", got)
	}
	if got := len(ch); got != sleepLiveSubscriberQueue {
		t.Fatalf("queued %d", got)
	}
	stop()
	stop()
	if _, ok := <-ch; ok {
		// buffered frames remain readable after close; the next receive reports closed
		for range ch {
		}
	}
	l.mu.Lock()
	left := len(l.subs)
	l.mu.Unlock()
	if left != 0 {
		t.Fatal("subscriber was not removed")
	}
	var stops []func()
	for range maxSleepLiveSubscribers {
		c, st := l.subscribe()
		if c == nil {
			t.Fatal("ran out of places too soon")
		}
		stops = append(stops, st)
	}
	if c, st := l.subscribe(); c != nil {
		t.Fatal("a subscriber past the cap was accepted")
	} else {
		st()
	}
	for _, st := range stops {
		st()
	}
	l.publish(matapi.LiveFrame{})
}

func TestSleepLiveTargetReadsAndNormalizesOnlyAValidSetting(t *testing.T) {
	e := newYowEnv(t)
	ctx := t.Context()
	if got := e.b.sleepLiveTarget(ctx); got != "" {
		t.Fatalf("default %q", got)
	}
	for _, bad := range []string{"mat.example", "0.0.0.0:8446", "192.0.2.1:0", "2001:db8::1"} {
		if err := e.st.PutSetting(ctx, settingWSM02LiveTarget, bad); err != nil {
			t.Fatal(err)
		}
		if got := e.b.sleepLiveTarget(ctx); got != "" {
			t.Errorf("%q gave %q", bad, got)
		}
	}
	for in, want := range map[string]string{"203.0.113.9:8446": "203.0.113.9:8446", " 203.0.113.9 ": "203.0.113.9:8446"} {
		if err := e.st.PutSetting(ctx, settingWSM02LiveTarget, in); err != nil {
			t.Fatal(err)
		}
		if got := e.b.sleepLiveTarget(ctx); got != want {
			t.Errorf("%q gave %q, want %q", in, got, want)
		}
	}
	e.f.failOn("GetSetting:" + settingWSM02LiveTarget)
	if got := e.b.sleepLiveTarget(ctx); got != "" {
		t.Fatalf("a failing store gave %q", got)
	}
	e.f.heal()
}

func TestLoginOffersTheLiveHeadersOnlyOnTlsAndOnlyWhenTheSettingIsPresent(t *testing.T) {
	b, c, _, _ := testMat(t)
	ctx := t.Context()
	if err := b.store.PutSetting(ctx, settingWSM02LiveTarget, "203.0.113.9:8446"); err != nil {
		t.Fatal(err)
	}
	login := func(tlsOn bool) matapi.Response {
		t.Helper()
		req := matapi.Request{Route: p.PathOnce, Kind: p.KindOnce, ClientAddr: "192.0.2.1", Host: matsim.DefaultHost}
		out, err := c.Call(ctx, "once", req)
		if err != nil || out.Status != 200 {
			t.Fatalf("once: %d %v", out.Status, err)
		}
		var once struct {
			Status int
			Body   struct{ Once string }
		}
		if json.Unmarshal(out.Body, &once) != nil || once.Status != 0 {
			t.Fatalf("once reply %s", out.Body)
		}
		in := matapi.Request{Route: p.PathSession, Kind: p.KindSessionNew, ClientAddr: "192.0.2.1", Host: matsim.DefaultHost, TLS: tlsOn,
			Login: &matapi.Login{Auth: matMAC, MAC: matMAC, Hash: p.LoginHash(matMAC, matSecret, once.Body.Once)}}
		out, err = c.Call(ctx, "session", in)
		if err != nil || out.Status != 200 {
			t.Fatalf("session: %d %v", out.Status, err)
		}
		return out
	}
	key, err := matlive.LiveKey(matMAC, matSecret)
	if err != nil {
		t.Fatal(err)
	}
	plain := login(false)
	if len(plain.Headers) != 0 {
		t.Fatalf("plain HTTP login got headers %+v", plain.Headers)
	}
	secure := login(true)
	want := map[string]string{
		matlive.HeaderCommand:    string(matlive.CommandLive),
		matlive.HeaderLiveKey:    key.Hex(),
		matlive.HeaderLiveTarget: "203.0.113.9:8446",
	}
	if len(secure.Headers) != len(want) {
		t.Fatalf("headers %+v", secure.Headers)
	}
	for _, h := range secure.Headers {
		if want[h.Name] != h.Value {
			t.Errorf("%s=%q, want %q", h.Name, h.Value, want[h.Name])
		}
	}
	if err := b.store.PutSetting(ctx, settingWSM02LiveTarget, ""); err != nil {
		t.Fatal(err)
	}
	if off := login(true); len(off.Headers) != 0 {
		t.Fatalf("without a live target: %+v", off.Headers)
	}
}

func TestASimulatedMatStreamsLiveFramesOverTlsAndUdpIntoTheBackendSink(t *testing.T) {
	b, _, _, _ := testMat(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cert, keyPEM := yowCert(t, "p256", matsim.DefaultHost)
	for name, value := range map[string]string{
		settingYowCert: cert, settingYowKey: keyPEM,
	} {
		if err := b.store.PutSetting(ctx, name, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.reloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	matConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { matConn.Close() })
	matPort := uint16(matConn.LocalAddr().(*net.UDPAddr).Port)
	matClient := matapi.InProcess(b.InternalHandler(), matDoor)
	live := matgateway.NewLive(matClient, matgateway.LiveOptions{Listen: "127.0.0.1:0", MatPort: matPort})
	if err := live.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(live.Close)
	target, err := matlive.LiveTarget(netip.MustParseAddr("127.0.0.1"), uint16(live.Addr().(*net.UDPAddr).Port))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.store.PutSetting(ctx, settingWSM02LiveTarget, target); err != nil {
		t.Fatal(err)
	}
	oc := scalegateway.ConfigEvery
	scalegateway.ConfigEvery = 10 * time.Millisecond
	t.Cleanup(func() { scalegateway.ConfigEvery = oc })
	gw, err := scalegateway.Start(ctx, scaleapi.InProcess(b.InternalHandler(), matDoor), scalegateway.StartOptions{
		TLSListen: "127.0.0.1:0", Version: "test", OnClose: live.Close,
		Sites: []scalegateway.Site{matgateway.MountWithLive(matClient, live)}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gw.Close)
	deadline := time.Now().Add(5 * time.Second)
	for gw.G.Ready(ctx) != nil {
		if time.Now().After(deadline) {
			t.Fatal("gateway not ready")
		}
		time.Sleep(5 * time.Millisecond)
	}
	ch, stop := b.SubscribeSleepLive()
	defer stop()
	mat, err := matsim.New("00:11:22:aa:bb:cc", matSecret)
	if err != nil {
		t.Fatal(err)
	}
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		raw, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		tc := tls.Client(raw, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12})
		if err := tc.HandshakeContext(ctx); err != nil {
			raw.Close()
			return nil, err
		}
		return tc, nil
	}
	mc, err := mat.NewClient(gw.Addrs()[0].String(), matsim.ClientOptions{Host: matsim.DefaultHost, Dial: dial})
	if err != nil {
		t.Fatal(err)
	}
	defer mc.Close()
	if res, err := mat.Run(ctx, mc, matsim.Scenario{Steps: []matsim.Step{{Kind: matsim.StepLogin}}}); err != nil || res.Err() != nil {
		t.Fatalf("login: %v %v", err, res.Err())
	}
	for live.Stats().Bindings != 1 {
		if time.Now().After(deadline) {
			t.Fatal("the gateway did not arm the live binding")
		}
		time.Sleep(2 * time.Millisecond)
	}
	key, err := matlive.LiveKey(matMAC, matSecret)
	if err != nil {
		t.Fatal(err)
	}
	frame := makeLiveFrame(key, 1, 1000)
	if _, err := matConn.WriteToUDP(frame, live.Addr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	_ = matConn.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 64)
	n, _, err := matConn.ReadFromUDP(buf)
	if err != nil {
		t.Fatal(err)
	}
	ctrl, err := matlive.DecodeControl(buf[:n], key)
	if err != nil || ctrl.Op != matlive.OpStart {
		t.Fatalf("control answer %+v, %v", ctrl, err)
	}
	select {
	case got := <-ch:
		if got.Mat != matMAC || got.Frame.TxSeq != 1 || got.Frame.HR2 != 60 || got.Frame.Version != matlive.Version1 {
			t.Fatalf("frame %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the live frame did not reach the backend sink")
	}
	for live.Stats().Forwarded != 1 {
		if time.Now().After(deadline) {
			t.Fatal("the gateway did not count the forward")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// makeLiveFrame builds an OTT1 frame with the SipHash-2-4 tag, apart from the package under test.
func makeLiveFrame(key matlive.Key, seq, uptime uint32) []byte {
	p := make([]byte, matlive.FrameSize)
	copy(p, matlive.TelemetryMagic)
	p[4] = matlive.Version1
	binary.LittleEndian.PutUint32(p[8:], seq)
	binary.LittleEndian.PutUint32(p[12:], uptime)
	binary.LittleEndian.PutUint32(p[36:], 60) // hr2
	binary.LittleEndian.PutUint64(p[56:], liveSipTag(key, p[:56]))
	return p
}

func liveSipTag(key matlive.Key, data []byte) uint64 {
	k0, k1 := binary.LittleEndian.Uint64(key[:8]), binary.LittleEndian.Uint64(key[8:])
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
	block := func(m uint64) {
		v3 ^= m
		round()
		round()
		v0 ^= m
	}
	n := len(data)
	for ; len(data) >= 8; data = data[8:] {
		block(binary.LittleEndian.Uint64(data))
	}
	var last [8]byte
	copy(last[:], data)
	last[7] = byte(n)
	block(binary.LittleEndian.Uint64(last[:]))
	v2 ^= 0xff
	for range 4 {
		round()
	}
	return v0 ^ v1 ^ v2 ^ v3
}
