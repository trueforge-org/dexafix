package bridgeagent

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/sleep"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/matwppsim"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/wppsim"
)

const (
	accountKey   = "0123456789abcdef0123456789ABCDEF"
	wifiPassword = "password123"
	matSecret    = "0123456789abcdef"
)

// matLink is the scale.Backend of a simulated mat.
type matLink struct {
	address string

	mu            sync.Mutex
	extra         []scale.Candidate // reported before the mat
	profile       *string           // replaces the GATT profile of the link
	connect       error
	close         error
	dropOnRestart bool // model a peer losing the link after replying to restart
	conn          net.Conn
	connects      int
	laterClose    error // Close of every link after the first
}

func readFrame(r io.Reader) (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	data := make([]byte, binary.BigEndian.Uint32(head[1:]))
	_, err := io.ReadFull(r, data)
	return head[0], data, err
}

func (m *matLink) open(kind byte) (net.Conn, matwppsim.Hello, error) {
	var hello matwppsim.Hello
	c, err := net.Dial("tcp", m.address)
	if err != nil {
		return nil, hello, err
	}
	if _, err := c.Write([]byte{kind, 0, 0, 0, 0}); err != nil {
		return nil, hello, err
	}
	_, data, err := readFrame(c)
	if err != nil {
		return nil, hello, err
	}
	return c, hello, json.Unmarshal(data, &hello)
}

func (m *matLink) Scan(_ context.Context, found func(scale.Candidate)) error {
	m.mu.Lock()
	extra := m.extra
	m.mu.Unlock()
	for _, c := range extra {
		found(c)
	}
	c, hello, err := m.open('S')
	if err != nil {
		return err
	}
	_ = c.Close()
	// As the Bluetooth core does, the candidate model is that of a scale.
	found(scale.Candidate{DeviceID: hello.DeviceID, Name: hello.Name, RSSI: &hello.RSSI, ModelCandidate: "WBS06", Presence: "seen"})
	return nil
}

type matTransport struct {
	m     *matLink
	c     net.Conn
	hello matwppsim.Hello
}

func (t *matTransport) Write(_ context.Context, data []byte) error {
	_, err := t.c.Write(append(binary.BigEndian.AppendUint32([]byte{'W'}, uint32(len(data))), data...))
	return err
}

func (t *matTransport) Close() error {
	_ = t.c.Close()
	t.m.mu.Lock()
	defer t.m.mu.Unlock()
	return t.m.close
}

func (t *matTransport) MaxWrite() int { return t.hello.MaxWrite }

func (t *matTransport) Info() scale.TransportInfo {
	t.m.mu.Lock()
	defer t.m.mu.Unlock()
	if t.m.profile != nil {
		return scale.TransportInfo{WPPProfile: *t.m.profile}
	}
	return scale.TransportInfo{WPPProfile: t.hello.WPPProfile}
}

func (m *matLink) Connect(_ context.Context, _ string, receive func([]byte), lost func()) (scale.Transport, error) {
	m.mu.Lock()
	refuse := m.connect
	m.mu.Unlock()
	if refuse != nil {
		return nil, refuse
	}
	c, hello, err := m.open('C')
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.conn = c
	m.connects++
	later := m.connects > 1 && m.laterClose != nil
	dropOnRestart := m.dropOnRestart
	m.mu.Unlock()
	go func() {
		defer lost()
		for {
			_, data, err := readFrame(c)
			if err != nil {
				return
			}
			receive(data)
			if dropOnRestart && len(data) >= 5 && binary.BigEndian.Uint16(data[1:3]) == 0x151 {
				_ = c.Close()
				return
			}
		}
	}()
	t := &matTransport{m: m, c: c, hello: hello}
	if later {
		return failingClose{t, m.laterClose}, nil
	}
	return t, nil
}

type failingClose struct {
	*matTransport
	err error
}

func (f failingClose) Close() error {
	_ = f.matTransport.Close()
	return f.err
}

type matRig struct {
	*rig
	mat   *matwppsim.Mat
	link  *matLink
	image imagesim.Image
}

func newMatRig(t *testing.T, o matwppsim.Options, change ...func(*Config)) *matRig {
	t.Helper()
	if o.PostFlashDelay == 0 {
		o.PostFlashDelay = 10 * time.Millisecond
	}
	sim, err := matwppsim.New(o)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = sim.Serve(ln)
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-served
	})
	r := &matRig{rig: &rig{t: t, dir: t.TempDir()}, mat: sim, link: &matLink{address: ln.Addr().String()}, image: imagesim.NewSleep(129)}
	timings := sleep.DefaultTimings()
	timings.OTAPause, timings.OTAPacket = 0, 0
	timings.Probe, timings.Response = 2*time.Second, 2*time.Second
	timings.RebootDisconnect = 100 * time.Millisecond
	cfg := Config{
		StateDir: r.dir, MatTimings: &timings, CloseWait: 2 * time.Second,
		MatRestartWait: 10 * time.Second, MatRestartPause: 10 * time.Millisecond,
		// The real inspection, against the recipe of the generated image.
		Inspect: func(data []byte, model string) (patch.Report, error) {
			if model != bridgeproto.SleepModel {
				return inspect(data, model)
			}
			return patch.NewChecker(r.image.Recipe).Inspect(data)
		},
		Backend: func(string) scale.Backend { return r.link },
		Logf: func(format string, args ...any) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.logs = append(r.logs, fmt.Sprintf(format, args...))
		},
	}
	for _, c := range change {
		c(&cfg)
	}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r.a = a
	t.Cleanup(a.Close)
	return r
}

func (r *matRig) sleepScan() string {
	r.t.Helper()
	c := r.command("sleep.scan.start", message{"durationSeconds": 60})
	r.accept(c)
	found := r.until("candidate")["candidate"].(message)
	if found["modelCandidate"] != "WSM02" {
		r.t.Fatalf("candidate %v", found)
	}
	return found["deviceId"].(string)
}

func (r *matRig) connectMat() {
	r.t.Helper()
	id := r.sleepScan()
	r.result("sleep.connect", nil, message{"deviceId": id})
}

func (r *matRig) probedMat() message {
	r.t.Helper()
	r.connectMat()
	return r.result("sleep.probe", nil)
}

func (r *matRig) uploadMat(data []byte) message {
	r.t.Helper()
	begin := r.result("sleep.artifact.begin", message{"size": len(data), "sha256": digest(data), "filename": "wsm02.bin"})
	for at := 0; at < len(data); at += chunkSize {
		part := data[at:min(at+chunkSize, len(data))]
		r.result("artifact.chunk", message{"transferId": begin["transferId"], "offset": at, "dataBase64": base64.StdEncoding.EncodeToString(part)})
	}
	return r.result("artifact.finish", message{"transferId": begin["transferId"]})
}

func installOf(a message) message {
	return message{"artifactId": a["artifactId"], "sha256": a["sha256"]}
}

var (
	serverParams  = message{"host": "dexafix.example:8443", "transport": "https"}
	wifiParams    = message{"ssid": "HomeNet", "password": wifiPassword}
	accountParams = message{"userId": 7, "secret": accountKey}
)

func TestASleepMatIsSetUpFromScanToEnrolment(t *testing.T) {
	for _, layout := range []struct{ sim, record string }{
		{matwppsim.LayoutShared, bridgeproto.LayoutShared}, {matwppsim.LayoutModel63, bridgeproto.LayoutModel63},
	} {
		t.Run(layout.sim, func(t *testing.T) {
			released := false
			r := newMatRig(t, matwppsim.Options{Layout: layout.sim}, func(c *Config) {
				c.KeepAwake = func() (func(), error) { return func() { released = true }, nil }
			})
			if s := r.a.Snapshot(); s.Sleep.Version != 1 || s.Mat != nil {
				t.Fatalf("%+v", s)
			}
			identity := r.probedMat()
			if identity["firmwareVersion"] != float64(6201) || identity["secret"] != nil || r.a.Snapshot().Mat == nil {
				t.Fatalf("%v", identity)
			}
			artifact := r.uploadMat(r.image.Release)
			if artifact["compatible"] != true || artifact["model"] != "WSM02" || artifact["classification"] != "known_release" {
				t.Fatalf("%v", artifact)
			}
			installed := r.result("sleep.install", installOf(artifact))
			if installed["transferred"] != true || installed["deviceDisconnected"] != true || !released {
				t.Fatalf("%v %v", installed, released)
			}
			if st := r.mat.State(); st.ImageSHA256 != digest(r.image.Release) || st.Firmware != 129 {
				t.Fatalf("%+v", st)
			}
			if j := journal(t, r.dir); j["state"] != "complete" || j["name"] != "sleep.install" {
				t.Fatalf("%v", j)
			}
			r.fails("STALE_CONNECTION", "sleep.wifi.scan", nil)

			r.probedMat()
			if networks := r.result("sleep.wifi.scan", nil)["networks"].([]any); len(networks) != 1 {
				t.Fatalf("%v", networks)
			}
			r.fails("Set the server address", "sleep.wifi.join", wifiParams)
			if got := r.result("sleep.set_server", serverParams); got["readbackMatches"] != true {
				t.Fatalf("%v", got)
			}
			r.fails("Join Wi-Fi", "sleep.set_account", accountParams)
			bad := r.fails("not accepted", "sleep.wifi.join", message{"ssid": "HomeNet", "password": "wrong-password"})
			if bad["code"] != "WIFI_BAD_KEY" || bad["retryable"] != true {
				t.Fatalf("%v", bad)
			}
			r.fails("Set the account secret", "sleep.complete", nil)
			if join := r.result("sleep.wifi.join", wifiParams); join["saved"] != true {
				t.Fatalf("%v", join)
			}
			r.result("sleep.set_account", accountParams)
			c := r.command("sleep.enroll", message{"approved": true, "timeZone": "Europe/Amsterdam"})
			r.accept(c)
			event := r.end(c)
			r.settle()
			raw, _ := json.Marshal(event)
			parsed, err := bridgeproto.ParseEvent(raw)
			if err != nil {
				t.Fatal(err)
			}
			enrolled, ok, err := parsed.SleepEnrolment(time.Now())
			if !ok || err != nil || enrolled.TimeZone != "Europe/Amsterdam" || enrolled.Record.SessionSecret != matSecret ||
				enrolled.Record.GATTLayout != layout.record || enrolled.Record.FirmwareVersion != 129 ||
				enrolled.Record.BootloaderVersion != 6 || enrolled.Record.MAC != "24E42F5A0001" {
				t.Fatalf("%+v %v %v", enrolled, ok, err)
			}
			browser, _ := parsed.Browser()
			if strings.Contains(string(browser.Result), matSecret) || !strings.Contains(string(browser.Result), "gatt_layout") {
				t.Fatalf("%s", browser.Result)
			}
			// The kept state of the operation has no secret.
			snapshot, _ := json.Marshal(r.a.Snapshot())
			if strings.Contains(string(snapshot), matSecret) {
				t.Fatalf("%s", snapshot)
			}
			done := r.result("sleep.complete", nil)
			if done["setupComplete"] != true || done["disconnected"] != true || done["requestSent"] != true || done["acknowledged"] != true {
				t.Fatalf("%v", done)
			}
			if r.a.Snapshot().State != "disconnected" || !r.logged("Sleep mat setup link closed by the bridge") {
				t.Fatal("the bridge did not close the setup link")
			}
			st := r.mat.State()
			if !st.SetupComplete || st.ServerHost != "dexafix.example:8443" || st.SSID != "HomeNet" ||
				st.UserID != 7 || st.AccountSecret != accountKey || st.Reboots != 0 {
				t.Fatalf("%+v", st)
			}
			for _, private := range []string{matSecret, accountKey, wifiPassword} {
				if r.logged(private) {
					t.Fatalf("%s was logged: %v", private, r.logs)
				}
			}
		})
	}
}

func TestScaleAndSleepCommandsRefuseTheOtherDevice(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{})
	rssi := -40
	r.link.extra = []scale.Candidate{{DeviceID: "scale", Name: "Body+", RSSI: &rssi, ModelCandidate: "WBS06"}}
	// A scale scan lists a mat too, but connecting to it is with the scale's commands only.
	_, id := r.scan("WBS06")
	r.result("device.scan.stop", nil)
	r.settle()
	r.fails("scale scan", "sleep.connect", nil, message{"deviceId": id})

	mat := r.sleepScan() // the scale is not listed
	r.fails0("DEVICE_BUSY", "device.connect", nil)
	r.result("sleep.scan.stop", nil)
	r.settle()
	r.fails("Sleep mat scan", "device.connect", nil, message{"deviceId": mat})
	r.fails("Disconnect first", "sleep.connect", nil, message{"deviceId": "scale"})
	if s := r.a.Snapshot(); len(s.Candidates) != 1 {
		t.Fatalf("%v", s.Candidates)
	}
	r.result("sleep.connect", nil, message{"deviceId": mat})
	for _, name := range []string{"device.probe", "device.disconnect", "device.enroll"} {
		params := message{}
		if name == "device.enroll" {
			params["approved"] = true
		}
		r.fails("This is a Sleep mat", name, params)
	}
	r.fails("This is a Sleep mat", "firmware.install", message{"artifactId": "a", "sha256": digest(nil), "confirmation": "FLASH"})
	artifact := r.uploadMat(r.image.Release)
	r.fails("This is a Sleep mat", "firmware.inspect", message{"artifactId": artifact["artifactId"]})
	r.result("artifact.read", message{"artifactId": artifact["artifactId"], "offset": 0})
	r.fails("Disconnect the current", "sleep.scan.start", nil)
	r.fails("Disconnect first", "sleep.connect", nil, message{"deviceId": mat})

	// The scale agent, connected to a scale, refuses the sleep commands.
	s := newRig(t, wppsim.Options{})
	s.connect()
	s.fails("not a Sleep mat", "sleep.probe", nil)
	s.fails("not a Sleep mat", "sleep.disconnect", nil)
	begin := s.result("sleep.artifact.begin", message{"size": 200, "sha256": digest(image('r', 200)), "filename": "m.bin"})
	s.result("artifact.chunk", message{"transferId": begin["transferId"], "offset": 0, "dataBase64": base64.StdEncoding.EncodeToString(image('r', 200))})
}

func TestSleepCommandsAreCheckedAndNeedTheirConnection(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{})
	r.fails("invalid parameters", "sleep.wifi.join", message{"ssid": "x"})
	r.fails("invalid parameters", "sleep.set_account", message{"userId": 0, "secret": accountKey})
	r.fails("invalid parameters", "sleep.set_account", message{"userId": 1, "secret": "short"})
	r.fails("STALE_CONNECTION", "sleep.probe", nil)
	// artifact.begin of the scales does not take a mat image.
	r.fails("Invalid firmware upload", "artifact.begin", message{"model": "WSM02", "size": 200, "sha256": digest(nil), "filename": "f"})
	r.connectMat()
	for _, c := range []struct {
		name   string
		params message
	}{{"sleep.install", message{"artifactId": "x", "sha256": digest(nil)}}, {"sleep.set_server", serverParams}} {
		if c.name == "sleep.install" {
			r.fails("not a Sleep mat image", c.name, c.params)
			continue
		}
		r.fails("Probe the Sleep mat first", c.name, c.params)
	}
	r.fails("Probe the Sleep mat first", "sleep.enroll", message{"approved": true})
	artifact := r.uploadMat(r.image.Release)
	r.fails("Probe the Sleep mat first", "sleep.install", installOf(artifact))
	// A goodbye to a mat that was never probed still closes the link.
	if got := r.result("sleep.disconnect", nil); got["state"] != "disconnected" {
		t.Fatalf("%v", got)
	}
}

func TestOnlyAPinnedImageIsInstalled(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{})
	r.probedMat()
	stock := r.uploadMat(r.image.Stock)
	r.fails("Only a pinned patched", "sleep.install", installOf(stock))
	release := r.uploadMat(r.image.Release)
	r.fails("does not match", "sleep.install", message{"artifactId": release["artifactId"], "sha256": stock["sha256"]})
	r.a.mu.Lock()
	for i := range r.a.artifacts {
		if r.a.artifacts[i].meta.ArtifactID == release["artifactId"] {
			r.a.artifacts[i].data = []byte("broken")
		}
	}
	r.a.mu.Unlock()
	r.fails("size outside", "sleep.install", installOf(release))
	// A scale image is not a mat image.
	begin := r.result("artifact.begin", message{"model": "WBS06", "size": 200, "sha256": digest(image('r', 200)), "filename": "f"})
	r.result("artifact.chunk", message{"transferId": begin["transferId"], "offset": 0, "dataBase64": base64.StdEncoding.EncodeToString(image('r', 200))})
	scaleImage := r.result("artifact.finish", message{"transferId": begin["transferId"]})
	r.fails("not a Sleep mat image", "sleep.install", installOf(scaleImage))
	if st := r.mat.State(); st.ImageSize != 0 {
		t.Fatalf("%+v", st)
	}
}

func TestAMatUpdateThatBreaksAfterStartHasAnUnknownOutcome(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{Faults: matwppsim.Faults{DisconnectAfter: 300}})
	r.probedMat()
	artifact := r.uploadMat(r.image.Release)
	err := r.fails("OTA outcome is unknown", "sleep.install", installOf(artifact))
	if err["code"] != "OTA_OUTCOME_UNKNOWN" || !r.logged("sleep.install failed") {
		t.Fatalf("%v", err)
	}
	if j := journal(t, r.dir); j["state"] != "failed" {
		t.Fatalf("%v", j)
	}
}

func TestAMatUpdateCannotBeCancelledOrClosed(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{PostFlashDelay: 500 * time.Millisecond})
	r.probedMat()
	artifact := r.uploadMat(r.image.Release)
	c := r.command("sleep.install", installOf(artifact))
	r.accept(c)
	for r.until("progress")["progress"].(message)["stage"] != "transfer_complete" {
	}
	if !r.a.Flashing() {
		t.Fatal("not flashing")
	}
	r.fails0("CANNOT_CANCEL", "operation.cancel", message{"operationId": c.text("operationId")})
	r.a.WaitFlash()
	if st := r.mat.State(); st.Firmware != 129 {
		t.Fatalf("%+v", st)
	}
}

func TestSleepFailuresAreReportedWithTheirCodes(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{Faults: matwppsim.Faults{DropCommand: 0x170}, Firmware: 129})
	r.probedMat()
	if err := r.fails("timed out", "sleep.set_server", serverParams); err["code"] != "TIMEOUT" {
		t.Fatalf("%v", err)
	}
	r.link.mu.Lock()
	empty := ""
	r.link.profile = &empty
	r.link.close = fmt.Errorf("the radio would not let go")
	r.link.mu.Unlock()
	r.fails("would not let go", "sleep.disconnect", nil)
	r.link.mu.Lock()
	r.link.close = nil
	r.link.mu.Unlock()
	_ = r.link.conn.Close()
	for r.until("snapshot")["snapshot"].(message)["state"] != "disconnected" {
	}
	// A link whose layout is not one of a mat cannot be enrolled.
	r.probedMat()
	r.fails("layout", "sleep.enroll", message{"approved": true})
	r.result("sleep.disconnect", nil)
	r.link.mu.Lock()
	r.link.connect = fmt.Errorf("out of range")
	r.link.mu.Unlock()
	id := r.sleepScan()
	r.fails("out of range", "sleep.connect", nil, message{"deviceId": id})

}

func TestSleepCompletionReportsRefusalsAndAcceptsADeviceDisconnect(t *testing.T) {
	for _, tc := range []struct {
		name    string
		faults  matwppsim.Faults
		drop    bool
		message string
		code    string
	}{
		{name: "setup refused", faults: matwppsim.Faults{ErrorCommand: 0x113}, message: "rejected command 0x113", code: "PROTOCOL"},
		{name: "setup not acknowledged", faults: matwppsim.Faults{DropCommand: 0x113}, message: "timed out", code: "TIMEOUT"},
		{name: "restart refused", faults: matwppsim.Faults{ErrorCommand: 0x151}, message: "rejected command 0x151", code: "PROTOCOL"},
		{name: "device drops after restart ack", drop: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newMatRig(t, matwppsim.Options{Faults: tc.faults, Firmware: 129})
			r.link.dropOnRestart = tc.drop
			r.probedMat()
			r.result("sleep.set_server", serverParams)
			r.result("sleep.wifi.join", wifiParams)
			r.result("sleep.set_account", accountParams)
			if tc.code != "" {
				if err := r.fails(tc.message, "sleep.complete", nil); err["code"] != tc.code {
					t.Fatalf("%v", err)
				}
				if r.a.Snapshot().State == "disconnected" || r.mat.State().SetupComplete {
					t.Fatal("an unconfirmed setup was finished")
				}
				return
			}
			done := r.result("sleep.complete", nil)
			if done["disconnected"] != true || done["setupComplete"] != true || done["requestSent"] != true || done["acknowledged"] != true {
				t.Fatalf("%v", done)
			}
			if r.a.Snapshot().State != "disconnected" || !r.logged("link closed before the bridge requested a disconnect") {
				t.Fatal("the bridge did not observe the peer disconnect")
			}
		})
	}
}

func TestARefusedAccountSecretStopsTheSetUp(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{Faults: matwppsim.Faults{ErrorCommand: 0x134}, Firmware: 129})
	r.probedMat()
	r.result("sleep.set_server", serverParams)
	r.result("sleep.wifi.join", wifiParams)
	r.fails("rejected command", "sleep.set_account", accountParams)
	r.fails("Set the account secret", "sleep.complete", nil)
}

func TestAMatUpdateNeedsAJournal(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{})
	r.probedMat()
	artifact := r.uploadMat(r.image.Release)
	blockJournal(t, r.rig)
	r.fails("last-ota.json", "sleep.install", installOf(artifact))
	if st := r.mat.State(); st.ImageSize != 0 {
		t.Fatalf("%+v", st)
	}
}

func TestTheMatErrorDescription(t *testing.T) {
	if got := describeMatError(context.Canceled); got.Code != "CANCELLED" {
		t.Fatalf("%+v", got)
	}
}

// blockJournal makes the firmware-operation journal unwritable.
func blockJournal(t *testing.T, r *rig) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(r.dir, "last-ota.json", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
}
