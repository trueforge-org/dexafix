package sleep_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/sleep"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/matwppsim"
)

const (
	wifiPassword = "password123"
	accountKey   = "0123456789abcdef0123456789ABCDEF"
	matSecret    = "0123456789abcdef"
)

var ctx = context.Background()

// link is a sleep.Transport over the simulator's TCP protocol.
type link struct {
	conn     net.Conn
	maxWrite int
	mu       sync.Mutex
}

func (l *link) Write(_ context.Context, data []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err := l.conn.Write(append(binary.BigEndian.AppendUint32([]byte{'W'}, uint32(len(data))), data...))
	return err
}
func (l *link) Close() error              { return l.conn.Close() }
func (l *link) MaxWrite() int             { return l.maxWrite }
func (l *link) Info() sleep.TransportInfo { return sleep.TransportInfo{} }

func read(r io.Reader) (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	data := make([]byte, binary.BigEndian.Uint32(head[1:]))
	_, err := io.ReadFull(r, data)
	return head[0], data, err
}

// rig is a simulated mat behind a listener, and what the sessions on it log.
type rig struct {
	t    *testing.T
	mat  *matwppsim.Mat
	addr string
	mu   sync.Mutex
	logs bytes.Buffer
}

func newRig(t *testing.T, o matwppsim.Options) *rig {
	t.Helper()
	if o.PostFlashDelay == 0 {
		o.PostFlashDelay = 5 * time.Millisecond
	}
	mat, err := matwppsim.New(o)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- mat.Serve(ln) }()
	t.Cleanup(func() {
		_ = ln.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return &rig{t: t, mat: mat, addr: ln.Addr().String()}
}

func (r *rig) connect() *sleep.Session {
	r.t.Helper()
	conn, err := net.Dial("tcp", r.addr)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = conn.Close() })
	if _, err := conn.Write([]byte{'C', 0, 0, 0, 0}); err != nil {
		r.t.Fatal(err)
	}
	_, data, err := read(conn)
	var hello matwppsim.Hello
	if err != nil || json.Unmarshal(data, &hello) != nil {
		r.t.Fatal(string(data), err)
	}
	timings := sleep.DefaultTimings()
	timings.OTAPause, timings.OTAPacket = 0, 0
	timings.Response, timings.Probe, timings.WifiScan = 5*time.Second, 5*time.Second, 5*time.Second
	timings.WifiJoin, timings.OTADisconnect = 5*time.Second, 5*time.Second
	timings.OTAAck = 500 * time.Millisecond
	timings.RebootDisconnect = 100 * time.Millisecond
	s := sleep.New(sleep.Options{Timings: &timings, Logf: func(format string, args ...any) {
		r.mu.Lock()
		defer r.mu.Unlock()
		fmt.Fprintf(&r.logs, format+"\n", args...)
	}})
	s.Attach(&link{conn: conn, maxWrite: hello.MaxWrite})
	go func() {
		for {
			_, payload, err := read(conn)
			if err != nil {
				s.Disconnected()
				return
			}
			s.Receive(payload)
		}
	}()
	return s
}

func (r *rig) probed() (*sleep.Session, sleep.Identity) {
	r.t.Helper()
	s := r.connect()
	id, err := s.Probe(ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	return s, id
}

// clean checks that no password or key is in the error or in what was logged.
func (r *rig) clean(err error) {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	said := r.logs.String()
	if err != nil {
		said += err.Error()
	}
	for _, secret := range []string{wifiPassword, "wrong-password", accountKey, matSecret} {
		if strings.Contains(said, secret) || strings.Contains(said, hex.EncodeToString([]byte(secret))) {
			r.t.Errorf("a secret was said: %s", said)
		}
	}
}

func request() sleep.ProvisionRequest {
	return sleep.ProvisionRequest{
		ServerHost: "Mat.Example.org:8443", ServerTransport: "https", SSID: "HomeNet",
		Password: wifiPassword, UserID: 1, AccountSecret: accountKey,
	}
}

func image(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % 251)
	}
	return b
}

func TestAStockMatIsFlashedConfiguredAndSetUpOnBothLayouts(t *testing.T) {
	for _, layout := range matwppsim.GATTLayouts() {
		t.Run(layout.Name, func(t *testing.T) {
			r := newRig(t, matwppsim.Options{Layout: layout.Name, TrialStamp: 0x8000007b})
			s, id := r.probed()
			if id.FirmwareVersion != 6201 || id.MAC != "24E42F5A0001" || id.Model != "WSM02" || id.FactoryState == nil ||
				*id.FactoryState != 1 || id.Capabilities.ServerTarget || !id.SecretAvailable {
				t.Fatalf("%+v", id)
			}
			if _, err := s.ReadServer(ctx); !errors.Is(err, sleep.ErrServerUnsupported) {
				t.Fatal(err)
			}
			if _, err := s.Provision(ctx, request(), nil); !errors.Is(err, sleep.ErrServerUnsupported) {
				t.Fatal(err)
			}
			img := image(20000)
			var stages []string
			done, err := s.Install(ctx, img, func(stage string, _, _ int) { stages = append(stages, stage) })
			if err != nil || !done.Transferred || !done.DeviceDisconnected || done.RunningFirmwareConfirmed {
				t.Fatal(done, err)
			}
			if stages[0] != sleep.StageStarting || stages[len(stages)-1] != sleep.StageComplete {
				t.Fatal(stages)
			}
			sum := sha256.Sum256(img)
			if st := r.mat.State(); st.Firmware != 129 || st.ImageSHA256 != hex.EncodeToString(sum[:]) {
				t.Fatalf("%+v", st)
			}

			s, id = r.probed()
			if !id.Capabilities.ServerTarget || !id.Capabilities.WifiJoinTestsOwner {
				t.Fatalf("%+v", id)
			}
			if target, err := s.ReadServer(ctx); err != nil || target.Unset == nil || !*target.Unset {
				t.Fatal(target, err)
			}
			scan, err := s.WifiScan(ctx)
			if err != nil || scan.CurrentSSID != "" || len(scan.Networks) != 1 || scan.Networks[0].Security != "WPA2" {
				t.Fatal(scan, err)
			}
			var steps []string
			result, err := s.Provision(ctx, request(), func(step string, err error) {
				if err == nil {
					steps = append(steps, step)
				}
			})
			r.clean(err)
			want := []string{sleep.StepServer, sleep.StepWifi, sleep.StepAccountSecret, sleep.StepCompleteSetup, sleep.StepReboot}
			if err != nil || !slices.Equal(steps, want) {
				t.Fatal(steps, err)
			}
			w := result.Wifi
			if !result.WifiSaved || !result.SetupComplete || !result.AccountSecretSet || !result.Reboot.Disconnected ||
				!result.Reboot.RequestSent || !result.Reboot.Acknowledged ||
				w.LookupTarget != sleep.LookupOwner || w.TargetIP != "192.0.2.10" || w.BSSID != "11:22:33:44:55:66" ||
				w.TrialStamp == nil || *w.TrialStamp != 0x8000007b || result.Server.Host != "mat.example.org:8443" {
				t.Fatalf("%+v", result)
			}
			st := r.mat.State()
			if st.ServerHost != "mat.example.org:8443" || st.ServerScheme != "https" || st.SSID != "HomeNet" ||
				st.AccountSecret != accountKey || !st.SetupComplete || st.Reboots != 0 {
				t.Fatalf("%+v", st)
			}
			// The mat now asks who is calling.
			if _, err := r.connect().Probe(ctx); !errors.Is(err, sleep.ErrLinkedToWithings) {
				t.Fatal(err)
			}
		})
	}
}

func TestAFailedWifiJoinLeavesTheMatInFactoryModeAndCanBeRetried(t *testing.T) {
	ssid := func(name string) func(*sleep.ProvisionRequest) {
		return func(q *sleep.ProvisionRequest) { q.SSID = name }
	}
	for name, c := range map[string]struct {
		options matwppsim.Options
		change  func(*sleep.ProvisionRequest)
		want    error
	}{
		"wrong password":         {change: func(q *sleep.ProvisionRequest) { q.Password = "wrong-password" }, want: sleep.ErrWifiBadKey},
		"no network":             {change: ssid("Elsewhere"), want: sleep.ErrWifiNetworkNotFound},
		"no address":             {options: matwppsim.Options{DHCPFails: true}, want: sleep.ErrWifiNoAddress},
		"our name not found":     {options: matwppsim.Options{DNSFails: true}, want: sleep.ErrWifiServerLookup},
		"factory name not found": {options: matwppsim.Options{DNSFails: true, Firmware: 105}, want: sleep.ErrWifiFactoryLookup},
		"server unreachable":     {options: matwppsim.Options{ServerUnreachable: true}, want: sleep.ErrWifiServerUnreachable},
		"server unreachable 105": {options: matwppsim.Options{ServerUnreachable: true, Firmware: 105}, want: sleep.ErrWifiServerUnreachable},
		"server refuses":         {options: matwppsim.Options{ServerRefuses: true}, want: sleep.ErrWifiServerUnreachable},
		"not verified":           {options: matwppsim.Options{WifiSaveCode: 3}, want: sleep.ErrWifiSaveNotVerified},
		"not associated":         {options: matwppsim.Options{WifiSaveCode: 1}, want: sleep.ErrWifiAssociationFailed},
	} {
		t.Run(name, func(t *testing.T) {
			if c.options.Firmware == 0 {
				c.options.Firmware = 129
			}
			r := newRig(t, c.options)
			s, _ := r.probed()
			q := request()
			if c.change != nil {
				c.change(&q)
			}
			var steps []string
			result, err := s.Provision(ctx, q, func(step string, _ error) { steps = append(steps, step) })
			r.clean(err)
			if !errors.Is(err, c.want) || result.WifiSaved || !slices.Equal(steps, []string{sleep.StepServer, sleep.StepWifi}) {
				t.Fatal(result, steps, err)
			}
			if st := r.mat.State(); st.SetupComplete || st.Linked || st.Reboots != 0 || st.SSID != "" || st.AccountSecret != "" {
				t.Fatalf("%+v", st)
			}
			// The same link still answers: a retry or a flash of the fallback build stays possible.
			if _, err := s.ReadServer(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Install(ctx, image(1000), nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAnEarlyCloseCancelsTheUpdateSoTheSessionKeepsTheLinkOpen(t *testing.T) {
	r := newRig(t, matwppsim.Options{PostFlashDelay: 80 * time.Millisecond})
	s, _ := r.probed()
	start := time.Now()
	if _, err := s.Install(ctx, image(5000), nil); err != nil || time.Since(start) < 80*time.Millisecond {
		t.Fatal(err)
	}
	if r.mat.State().Firmware != 129 {
		t.Fatal("Install returned before the mat had applied the image")
	}
}

func TestALostLinkOrAckAfterStartLeavesTheOutcomeUnknown(t *testing.T) {
	for name, faults := range map[string]matwppsim.Faults{
		"link lost":   {DisconnectAfter: 3000},
		"missing ack": {DropAck: 1},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, matwppsim.Options{Window: 4, Faults: faults})
			s, _ := r.probed()
			_, err := s.Install(ctx, image(20000), nil)
			if !errors.Is(err, sleep.ErrOutcomeUnknown) || faults.DropAck != 0 && !errors.Is(err, sleep.ErrTimeout) {
				t.Fatal(err)
			}
			if r.mat.State().Firmware != 6201 {
				t.Fatal("a broken transfer changed the firmware")
			}
		})
	}
}

func TestTheOwnerTargetIsReadBackAndTheMatDisconnectsCleanly(t *testing.T) {
	r := newRig(t, matwppsim.Options{Firmware: 129, Faults: matwppsim.Faults{Fragment: 3}})
	s, _ := r.probed()
	written, err := s.SetServer(ctx, "192.0.2.7", "http")
	if err != nil || !written.ReadbackMatches {
		t.Fatal(written, err)
	}
	target, err := s.ReadServer(ctx)
	if err != nil || *target.Host != "192.0.2.7" || target.Transport != "http" || *target.Unset {
		t.Fatal(target, err)
	}
	if err := s.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}
