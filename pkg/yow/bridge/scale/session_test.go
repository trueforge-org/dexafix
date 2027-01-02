package scale

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

// refused runs the operations that change a scale and wants each to fail with nothing sent.
func refused(t *testing.T, f *fake, message string) {
	t.Helper()
	before := len(f.sent)
	s := f.session
	_, e1 := s.CompleteSetup(ctx)
	_, e2 := s.ConnectWifi(ctx, "Example", "password123")
	_, e3 := s.SetServer(ctx, "scale.example.net", "https")
	_, e4 := s.SetTime(ctx, 1793000000, 3600, 1800000000, 7200)
	_, e5 := f.install(make([]byte, 200))
	for i, err := range []error{e1, e2, e3, e4, e5} {
		want := message
		if i == 2 { // the server is refused by what the firmware can do, before the identity
			want = "Install owner firmware before changing the server"
		}
		if !IsProtocol(err) || !strings.Contains(err.Error(), want) {
			t.Errorf("operation %d: %v", i, err)
		}
	}
	if len(f.sent) != before {
		t.Error("something was sent")
	}
}

func TestWBS06On551OverBLEIsSentToClassicBeforeAnythingIsErased(t *testing.T) {
	var logged []string
	f := newFake(t, "WBS06", identifies("WBS06", 551), func(f *fake, o *Options) {
		f.maxWrite = 132
		o.Logf = func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }
	})
	id := f.mustProbe()
	if !id.Supported || id.Transport != "ble" || id.ConnectionWarning == nil || !strings.Contains(*id.ConnectionWarning, "Scan Classic") {
		t.Fatal(id)
	}
	c := id.Capabilities
	if c.OTA || c.ServerWrite || c.WifiWrite || c.WifiRead != "" || c.CompleteSetup || *c.SetTime || *c.Enrollment || f.session.writeSize() != 20 {
		t.Fatal(c)
	}
	if _, err := f.install(make([]byte, 300)); err == nil || !strings.Contains(err.Error(), "requires Classic Bluetooth") {
		t.Fatal(err)
	}
	if !slices.Equal(f.commands(), []uint16{0x101}) || f.session.OTAStarted() || len(logged) != 1 {
		t.Fatal(f.commands(), logged)
	}
	if w, err := f.session.ReadWifi(ctx); err != nil || w.Supported {
		t.Fatal(w, err)
	}
	if s, err := f.session.ReadServer(ctx); err != nil || s.Supported {
		t.Fatal(s, err)
	}
	if _, err := f.session.SetTime(ctx, 1, 0, 0, 0); err == nil || err.Error() != "Time configuration is not enabled for this firmware" {
		t.Fatal(err)
	}
	if _, err := f.session.CompleteSetup(ctx); err == nil || err.Error() != "Setup completion is not enabled for this firmware" {
		t.Fatal(err)
	}
	if _, err := f.session.ConnectWifi(ctx, "a", "password"); err == nil || err.Error() != "Wi-Fi configuration is not enabled for this firmware" {
		t.Fatal(err)
	}
}

// classicBody is a classic scan (candidate WS-30) that finds a dual-mode model.
func classicBody(t *testing.T, name string, boot, firmware uint32, maxWrite, packet, window int) *fake {
	return newFake(t, "WBS03", func(f *fake, _ *Options) {
		f.probe.name, f.probe.boot, f.probe.firmware = name, boot, firmware
		f.maxWrite, f.packet, f.window = maxWrite, packet, window
	})
}

func pattern(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i)
	}
	return b
}

// installsOverClassic flashes and checks every packet is full and the image arrives whole.
func installsOverClassic(t *testing.T, f *fake, image []byte) {
	t.Helper()
	before := len(f.sent)
	steps, err := f.install(image)
	if err != nil {
		t.Fatal(err)
	}
	var got []byte
	packets := f.sent[before+1:] // after the framed START
	for i, p := range packets {
		if i < len(packets)-1 && len(p) != 516 {
			t.Fatal("packet size", len(p))
		}
		got = append(got, p[4:]...)
	}
	if !slices.Equal(got, image) || steps[len(steps)-1] != (progressStep{StageComplete, len(image), len(image)}) {
		t.Fatal(steps)
	}
}

func TestWBS06On551ProbesAndUpdatesOverClassic(t *testing.T) {
	for _, c := range []struct{ remainder, maxWrite int }{{0, 516}, {7, 1018}} {
		f := classicBody(t, "Body", 4, 551, c.maxWrite, 512, 4)
		for range 2 {
			id := f.mustProbe()
			if id.Model != "WBS06" || id.Transport != "classic" || !id.Capabilities.OTA || id.ConnectionWarning != nil || f.session.writeSize() != 512 {
				t.Fatal(id)
			}
		}
		if !slices.Equal(f.commands(), []uint16{0x101, 0x101}) {
			t.Fatal(f.commands())
		}
		installsOverClassic(t, f, pattern(512*4+c.remainder))
	}
}

func TestWBS06On551RefusesUnreviewedClassicLimits(t *testing.T) {
	for _, c := range []struct {
		packet, window int
		message        string
	}{
		{126, 15, "WBS06 v551 OTA packet/window differs from the reviewed Classic protocol"},
		{252, 4, "WBS06 v551 OTA packet/window differs from the reviewed Classic protocol"},
		{512, 15, "WBS06 v551 OTA packet/window differs from the reviewed Classic protocol"},
		{513, 4, "Invalid OTA packet/window size"},
	} {
		f := classicBody(t, "Body", 4, 551, 1018, c.packet, c.window)
		f.mustProbe()
		if _, err := f.install(make([]byte, 300)); err == nil || err.Error() != c.message {
			t.Error(c, err)
		}
		if f.total != 0 || !f.session.OTAStarted() {
			t.Error("data was sent")
		}
	}
}

func TestDualModeClassicRefusesASmallMTUBeforeSTART(t *testing.T) {
	for _, c := range []struct {
		name     string
		boot     uint32
		firmware uint32
		maxWrite int
	}{{"Body", 4, 551, 512}, {"Body", 4, 551, 515}, {"Body+", 6, 1651, 515}} {
		f := classicBody(t, c.name, c.boot, c.firmware, c.maxWrite, 512, 4)
		f.mustProbe()
		before := len(f.sent)
		steps, err := f.install(make([]byte, 600))
		if err == nil || err.Error() != "Classic OTA packet exceeds the RFCOMM MTU" || len(f.sent) != before || f.session.OTAStarted() || f.ota || steps != nil {
			t.Error(c, err)
		}
	}
}

func TestClassicOTANeverSendsLessThanOffered(t *testing.T) {
	f := newFake(t, "WBS03")
	f.mustProbe()
	f.maxWrite = 64 // offered 64 and four framing bytes
	if _, err := f.install(make([]byte, 200)); err == nil || err.Error() != "Classic OTA packet exceeds the RFCOMM MTU" || f.total != 0 {
		t.Fatal(err)
	}
}

func TestOtherWBS06VersionsOverClassicAreSentToBLE(t *testing.T) {
	for _, version := range []uint32{127, 1181, 552} {
		f := newFake(t, "WBS03", identifies("WBS06", version))
		id := f.mustProbe()
		if !id.Supported || id.Transport != "classic" || id.Capabilities.OTA || !strings.Contains(*id.ConnectionWarning, "Scan BLE") {
			t.Fatal(id)
		}
		if _, err := f.install(make([]byte, 300)); err == nil || !strings.Contains(err.Error(), "Scan BLE") {
			t.Fatal(err)
		}
		if len(f.sent) != 2 { // reset and probe
			t.Fatal(f.sent)
		}
	}
}

func TestWBS06On551StillPassesTheIdentityChecks(t *testing.T) {
	for _, candidate := range []string{"WBS06", "WBS03"} {
		for _, change := range []func(*probeOpts){
			func(p *probeOpts) { p.boot = 3 }, func(p *probeOpts) { p.hardware = 1 }, func(p *probeOpts) { p.name = "Another Scale" },
		} {
			f := newFake(t, candidate, identifies("WBS06", 551), func(f *fake, _ *Options) { change(&f.probe) })
			if id := f.mustProbe(); id.Capabilities.OTA {
				t.Error(candidate, id)
				continue
			}
			before := len(f.sent)
			if _, err := f.install(make([]byte, 300)); !IsProtocol(err) || len(f.sent) != before {
				t.Error(err)
			}
		}
	}
}

func TestAFailedMTUExchangeIsNotTakenForLegacyFirmware(t *testing.T) {
	for _, version := range []uint32{552, 1181, 127} {
		f := newFake(t, "WBS06", identifies("WBS06", version))
		f.override = func(got Frame) bool {
			if got.Command != 0x155 {
				return false
			}
			f.reply(frame(0x100, EncodeTLV(0x110, []byte{1, 0x55, 0xff, 0xff, 0xff, 0xfd})))
			return true
		}
		_, err := f.session.Probe(ctx)
		if err == nil || err.Error() != "Scale rejected command 0x155: -3" {
			t.Fatal(err)
		}
		if _, err := f.session.Identity(); !errors.Is(err, errNotProbed) {
			t.Fatal(err)
		}
	}
}

func TestWBS05StockAndYOWProbeExportAndUpdate(t *testing.T) {
	for _, version := range []uint32{1651, 100} {
		f := newFake(t, "WBS06", profile("WBS05", "Body+", 6, version))
		id := f.mustProbe()
		c := id.Capabilities
		yow := version == 100
		if id.Model != "WBS05" || f.session.Model() != "WBS05" || !id.Supported || !c.OTA || c.ServerWrite != yow ||
			len(c.ServerTransports) != map[bool]int{true: 2}[yow] || c.HostnameMaxBytes != 48 || !*c.Enrollment || *c.VendorFirmwareOfferRead {
			t.Fatal(id)
		}
		record, err := f.session.Export()
		if err != nil || record.Model != "WBS05" || record.FirmwareVersion != int64(version) || record.SessionSecret != "0123456789abcdef" {
			t.Fatal(record, err)
		}
		steps, err := f.install(make([]byte, 1200))
		if err != nil || steps[len(steps)-1] != (progressStep{StageComplete, 1200, 1200}) {
			t.Fatal(steps, err)
		}
	}
}

func TestWBS05UpdatesOverClassic(t *testing.T) {
	for _, version := range []uint32{1651, 100} {
		f := classicBody(t, "Body+", 6, version, 516, 512, 4)
		id := f.mustProbe()
		c := id.Capabilities
		if id.Model != "WBS05" || id.Transport != "classic" || !id.Supported || id.ConnectionWarning != nil || !c.OTA ||
			c.ServerWrite != (version == 100) || !c.WifiWrite || !*c.Enrollment || f.session.writeSize() != 512 || !slices.Equal(f.commands(), []uint16{0x101}) {
			t.Fatal(id)
		}
		installsOverClassic(t, f, pattern(512*4+7))
	}
}

func TestOnlyTheExactIdentityAndServicePairAllowAnUpdate(t *testing.T) {
	type c struct {
		candidate, wpp, name string
		boot, firmware       uint32
		hardware             uint32
	}
	var cases []c
	add := func(candidate, wpp, name string, boot, firmware uint32) {
		cases = append(cases, c{candidate, wpp, name, boot, firmware, 0xffffff})
	}
	add("WBS05", "WBS05", "Body", 6, 1651)
	add("WBS05", "WBS05", "Body+", 4, 1651)
	add("WBS05", "WBS04", "Body+", 6, 1651)
	add("WBS05", "WBS05", "Body+", 6, 1511)
	add("WBS05", "WBS05", "Body+", 6, 1652)
	cases = append(cases, c{"WBS05", "WBS05", "Body+", 6, 1651, 1})
	add("WBS06", "WBS05S", "Body", 8, 171)
	add("WBS06", "WBS05S", "Body+", 6, 171)
	add("WBS06", "WBS05S", "Body+", 4, 171)
	cases = append(cases, c{"WBS06", "WBS05S", "Body+", 8, 171, 1})
	add("WBS06", "WBS05", "Body+", 8, 171)
	add("WBS06", "WBS04", "Body+", 8, 171)
	add("WBS06", "WBS05S", "Body+", 6, 171)
	add("WBS06", "WBS05S", "Body+", 8, 170)
	add("WBS06", "WBS05S", "Body+", 8, 172)
	add("WBS06", "WBS05S", "Body+", 8, 1651)
	add("WBS04", "WBS05", "Body Cardio", 12, 100)
	add("WBS06", "WBS04", "Body", 4, 1181)
	for _, x := range cases {
		f := newFake(t, x.candidate, profile(x.wpp, x.name, x.boot, x.firmware), func(f *fake, _ *Options) { f.probe.hardware = x.hardware })
		id := f.mustProbe()
		if id.Capabilities.OTA || id.Capabilities.ServerWrite {
			t.Errorf("%+v: %+v", x, id)
			continue
		}
		before := len(f.sent)
		_, e1 := f.install(make([]byte, 1200))
		_, e2 := f.session.SetServer(ctx, "scale.example.net", "https")
		if !IsProtocol(e1) || !IsProtocol(e2) || len(f.sent) != before {
			t.Errorf("%+v: %v %v", x, e1, e2)
		}
	}
}

func TestWBS05SStockIsFlashableAndYOWFirmwareAddsTheServer(t *testing.T) {
	f := newFake(t, "WBS06", profile("WBS05S", "Body+", 8, 171))
	id := f.mustProbe()
	c := id.Capabilities
	if id.Model != "WBS05S" || !id.Supported || !c.OTA || !c.WifiWrite || !c.CompleteSetup || c.ServerRead || c.ServerWrite || len(c.ServerTransports) != 0 {
		t.Fatal(id)
	}
	if !slices.Equal(f.commands(), []uint16{0x101, 0x155}) {
		t.Fatal(f.commands())
	}
	if _, err := f.session.SetServer(ctx, "scale.example.net", "https"); err == nil || err.Error() != "Install owner firmware before changing the server" {
		t.Fatal(err)
	}
	f = newFake(t, "WBS06", profile("WBS05S", "Body+", 8, 100))
	c = f.mustProbe().Capabilities
	if !c.OTA || !c.ServerRead || !c.ServerWrite || !c.WifiWrite || !c.CompleteSetup || c.HostnameMaxBytes != 48 || !slices.Equal(c.ServerTransports, []string{"http", "https"}) {
		t.Fatal(c)
	}
}

func TestWBS05SUpdateSendsTheSharedOTAFrames(t *testing.T) {
	f := newFake(t, "WBS06", profile("WBS05S", "Body+", 8, 171))
	f.mustProbe()
	image := pattern(1832)
	before := len(f.sent)
	var steps []progressStep
	result, err := f.session.Install(ctx, image, func(s string, d, n int) { steps = append(steps, progressStep{s, d, n}) })
	if err != nil || !result.Transferred || result.RunningFirmwareConfirmed || result.NextAction != "Reconnect and Probe & Complete Connection" || !f.session.OTAStarted() {
		t.Fatal(result, err)
	}
	if steps[0] != (progressStep{StageStarting, 0, len(image)}) || steps[len(steps)-1] != (progressStep{StageComplete, len(image), len(image)}) {
		t.Fatal(steps)
	}
	// START carries destination 0 (the updater picks the slot) and the length, never an address.
	if start := frame(0x401, EncodeTLV(0x401, []byte{0, 0, 0, 7, 0x28})); !slices.Equal(f.sent[before], start) {
		t.Fatalf("%x", f.sent[before])
	}
	var got []byte
	chunks := f.sent[before+1:]
	for i, chunk := range chunks {
		if len(chunk) != 64 && i != len(chunks)-1 {
			t.Fatal(len(chunk))
		}
		got = append(got, chunk...)
	}
	if !slices.Equal(got, image) || len(chunks[len(chunks)-1]) != len(image)%64 {
		t.Fatal(len(got))
	}
	f.session.ForgetIdentity()
	if _, err := f.session.Capabilities(); !errors.Is(err, errNotProbed) {
		t.Fatal(err)
	}
	if !f.session.OTAStarted() {
		t.Fatal("only a new probe clears this")
	}
}

func TestWBS13StockWithoutSecretAllowsOnlyTheUpdate(t *testing.T) {
	f := newFake(t, "WBS06", profile("WBS13", "Body Smart", 2, 1311), func(f *fake, _ *Options) { f.probe.secret = ""; f.window = 15 })
	id := f.mustProbe()
	c := id.Capabilities
	if id.Model != "WBS13" || !id.Supported || id.SecretAvailable || !c.OTA || c.ServerWrite || c.WifiWrite || c.CompleteSetup || *c.SetTime || *c.Enrollment || c.HostnameMaxBytes != 0 {
		t.Fatal(id)
	}
	if len(f.sent) != 2 {
		t.Fatal(f.commands())
	}
	s := f.session
	_, e1 := s.CompleteSetup(ctx)
	_, e2 := s.ConnectWifi(ctx, "Example", "password123")
	_, e3 := s.SetServer(ctx, "example.net", "https")
	_, e4 := s.SetTime(ctx, 1793000000, 3600, 1800000000, 7200)
	_, e5 := s.Export()
	_, e6 := s.Secret()
	for _, err := range []error{e1, e2, e3, e4, e5, e6} {
		if !IsProtocol(err) {
			t.Error(err)
		}
	}
	if e5.Error() != "WBS13 import requires supported YOW firmware and a device secret" || e6.Error() != "This scale did not provide a secret in its identity response" {
		t.Error(e5, e6)
	}
	if len(f.sent) != 2 {
		t.Fatal("something was sent")
	}
	if _, err := f.install(make([]byte, 1200)); err != nil {
		t.Fatal(err)
	}
}

func TestWBS13ReviewedAndUnreviewedVersions(t *testing.T) {
	for version, reviewed := range map[uint32]bool{100: true, 101: true, 102: true, 103: true, 104: false, 1312: false} {
		f := newFake(t, "WBS06", profile("WBS13", "Body Smart", 2, version))
		c := f.mustProbe().Capabilities
		if c.OTA != reviewed || c.ServerWrite != reviewed || *c.Enrollment != reviewed || *c.VendorFirmwareOfferRead {
			t.Error(version, c)
		}
		record, err := f.session.Export()
		if reviewed != (err == nil) {
			t.Error(version, err)
		}
		if reviewed && (record.Format != "YOW-BLE-device-v1" || record.Model != "WBS13" || record.FirmwareVersion != int64(version) || record.SessionSecret != "0123456789abcdef") {
			t.Error(record)
		}
		if !reviewed && (c.WifiWrite || c.WifiRead != "" || c.CompleteSetup || c.ServerRead) {
			t.Error(version, c)
		}
	}
	// On the candidate firmware an import still needs the secret.
	f := newFake(t, "WBS06", profile("WBS13", "Body Smart", 2, 100), func(f *fake, _ *Options) { f.probe.secret = ""; f.info.IdentityOnly = false })
	if id := f.mustProbe(); *id.Capabilities.Enrollment {
		t.Fatal(id)
	}
	if _, err := f.session.Export(); err == nil || !strings.Contains(err.Error(), "device secret") {
		t.Fatal(err)
	}
}

func TestWBS13NeedsBothMTUFieldsInRange(t *testing.T) {
	two := func(a, b []byte) []byte { return append(EncodeTLV(0x990, a), EncodeTLV(0x992, b)...) }
	for want, payload := range map[string][]byte{
		"Expected one WPP value 0x990": EncodeTLV(0x992, u16(182)),
		"Expected one WPP value 0x992": EncodeTLV(0x990, u16(512)),
		"Invalid WBS13 MTU response":   two(u16(512), []byte{1}),
		"Invalid WBS13 MTU limits":     two(u16(512), u16(19)),
	} {
		f := newFake(t, "WBS06", profile("WBS13", "Body Smart", 2, 1311))
		f.mustProbe()
		f.answer(0x155, payload)
		if _, err := f.session.Probe(ctx); err == nil || err.Error() != want {
			t.Error(want, err)
		}
		if _, err := f.session.Identity(); err == nil || f.ota {
			t.Error("the earlier identity is kept")
		}
	}
	f := newFake(t, "WBS06", profile("WBS13", "Body Smart", 2, 1311), func(f *fake, _ *Options) { f.maxWrite = 100 })
	if f.mustProbe(); f.session.writeSize() != 100 {
		t.Error(f.session.writeSize())
	}
}

func TestTheMTUOfOtherModelsIsTheSmallestSaneHint(t *testing.T) {
	for want, payload := range map[int][]byte{
		182: EncodeTLV(0x990, u16(182)),
		100: append(EncodeTLV(1, append(u16(600), append(u16(100), 9)...)), EncodeTLV(2, u16(200))...),
		20:  EncodeTLV(0x990, u16(19)),
	} {
		f := newFake(t, "WBS06")
		f.answer(0x155, payload)
		if f.mustProbe(); f.session.writeSize() != want {
			t.Error(want, f.session.writeSize())
		}
	}
	f := newFake(t, "WBS06")
	f.answer(0x155, []byte{1})
	if _, err := f.session.Probe(ctx); err == nil || err.Error() != "Truncated WPP TLV header" {
		t.Fatal(err)
	}
}

func TestWBS04StockAndYOWVersions(t *testing.T) {
	for version, transports := range map[uint32][]string{2231: {}, 100: {"http"}, 101: {"http", "https"}, 102: {"http", "https"}} {
		f := newFake(t, "WBS06", profile("WBS04", "Body Cardio", 12, version))
		id := f.mustProbe()
		c := id.Capabilities
		if id.Model != "WBS04" || !id.Supported || !c.OTA || !c.WifiWrite || !c.CompleteSetup || c.ServerWrite != (version != 2231) ||
			c.HostnameMaxBytes != 48 || !slices.Equal(c.ServerTransports, transports) || c.SetTime != nil {
			t.Error(version, id)
		}
	}
}

func TestWBS08BodyScanIsProbedAndHasNoServerCommand(t *testing.T) {
	f := newFake(t, "WBS06", profile("WBS08", "Body Scan", 12, 3201))
	id := f.mustProbe()
	if id.Model != "WBS08" || id.Name != "Body Scan" || !id.Supported || !id.SecretAvailable || !slices.Equal(f.commands(), []uint16{0x101, 0x155}) {
		t.Fatal(id, f.commands())
	}
	c := id.Capabilities
	if !c.OTA || c.ServerRead || c.ServerWrite || len(c.ServerTransports) != 0 || c.HostnameMaxBytes != 0 ||
		!c.WifiWrite || c.WifiRead != ssidOnly || c.WifiConnectionResult != deviceReported || !c.CompleteSetup ||
		c.SetTime == nil || !*c.SetTime || c.Enrollment == nil || !*c.Enrollment || c.VendorFirmwareOfferRead == nil || *c.VendorFirmwareOfferRead {
		t.Fatal(c)
	}
	if _, err := f.session.SetServer(ctx, "wbs08.example.com", "https"); err == nil || err.Error() != "Install owner firmware before changing the server" {
		t.Fatal(err)
	}
	if rec, err := f.session.Export(); err != nil || rec.Model != "WBS08" || rec.FirmwareVersion != 3201 || rec.BootloaderVersion != 12 || rec.SessionSecret != "0123456789abcdef" {
		t.Fatal(rec, err)
	}
	// The TLS-only recipe reports 101: it is enrolable, but has no owner-host command.
	f = newFake(t, "WBS06", profile("WBS08", "Body Scan", 12, 101))
	id = f.mustProbe()
	c = id.Capabilities
	if !id.Supported || !c.OTA || c.ServerRead || c.ServerWrite || len(c.ServerTransports) != 0 || c.HostnameMaxBytes != 0 || c.Enrollment == nil || !*c.Enrollment {
		t.Fatal(id)
	}
	// Another stock version is supported, but not flashable or enrolable until a recipe is added.
	f = newFake(t, "WBS06", profile("WBS08", "Body Scan", 12, 9999))
	id = f.mustProbe()
	if !id.Supported || id.Capabilities.OTA || id.Capabilities.Enrollment == nil || *id.Capabilities.Enrollment {
		t.Fatal(id)
	}
}

func TestWBS08OwnerFirmwareHasTheServerCommand(t *testing.T) {
	f := newFake(t, "WBS06", profile("WBS08", "Body Scan", 12, 102))
	id := f.mustProbe()
	c := id.Capabilities
	if id.Model != "WBS08" || !id.Supported || !c.OTA || !c.ServerRead || !c.ServerWrite ||
		!slices.Equal(c.ServerTransports, []string{"http", "https"}) || c.HostnameMaxBytes != 48 ||
		!c.WifiWrite || c.WifiRead != ssidOnly || c.WifiConnectionResult != deviceReported || !c.CompleteSetup ||
		c.SetTime == nil || !*c.SetTime || c.Enrollment == nil || !*c.Enrollment || c.VendorFirmwareOfferRead == nil || *c.VendorFirmwareOfferRead {
		t.Fatal(id)
	}
	if _, err := f.session.SetServer(ctx, strings.Repeat("a", 49), "https"); err == nil || err.Error() != "Hostname must be 1–48 ASCII bytes" {
		t.Fatal(err)
	}
	f.owner([]byte{1, 5, 2, 0, 0})
	if got, err := f.session.ReadServer(ctx); err != nil || !got.Supported || got.Unset == nil || !*got.Unset || got.Host != nil {
		t.Fatal(got, err)
	}

	f = newFake(t, "WBS06", profile("WBS08", "Body Scan", 12, 102))
	f.mustProbe()
	host := "wbs08.example.com" // 17 bytes: three chunks
	ok := func(op byte) []byte { return []byte{1, op, 0, 1, 0} }
	f.owner(ok(2), ok(3), ok(3), ok(3), ok(4), chunk(1, 17, "wbs08."), chunk(1, 17, "exampl"), chunk(1, 17, "e.com"))
	got, err := f.session.SetServer(ctx, "WBS08.Example.com", "https")
	if err != nil || got.Host != host || got.Transport != "https" || !got.ReadbackMatches {
		t.Fatal(got, err)
	}
	want := [][]byte{
		{1, 2, 7, 1, 17},
		append([]byte{1, 3, 7, 0, 6}, "wbs08."...),
		append([]byte{1, 3, 7, 6, 6}, "exampl"...),
		append([]byte{1, 3, 7, 12, 5}, "e.com"...),
		{1, 4, 7},
		{1, 5, 0}, {1, 5, 6}, {1, 5, 12},
	}
	if sent := f.sentOwner(); !slices.EqualFunc(sent, want, slices.Equal) {
		t.Fatal(sent)
	}
}

func TestWBS12IsDetectedButUnsupportedUntilFirmwareExists(t *testing.T) {
	f := newFake(t, "WBS06", profile(SharedWPPProfile, "Body Comp", 2, 1311), func(f *fake, _ *Options) { f.probe.secret = "" })
	id := f.mustProbe()
	if id.Name != "Body Comp" || id.Model != "WBS12" || id.BootloaderVersion != 2 || id.FirmwareVersion != 1311 ||
		id.Supported || id.SecretAvailable || id.Secret != "" || !reflect.DeepEqual(id.Capabilities, Capabilities{ServerTransports: []string{}}) {
		t.Fatal(id)
	}
	if f.session.Model() != "WBS12" || !slices.Equal(f.commands(), []uint16{0x101}) {
		t.Fatal(f.session.Model(), f.commands())
	}
	if secret, err := f.session.Secret(); !IsProtocol(err) || secret != "" {
		t.Fatal(secret, err)
	}
	refused(t, f, "unrecognised")
}

func TestIdentityAloneForAnUnrecognisedScale(t *testing.T) {
	f := newFake(t, "WBS06", identifies("WBS03", 101))
	id := f.mustProbe()
	if id.Supported || id.Capabilities.OTA || id.Capabilities.WifiWrite || !id.SecretAvailable {
		t.Fatal(id)
	}
	refused(t, f, "unrecognised")
	if _, err := f.session.ReadWifi(ctx); !IsProtocol(err) {
		t.Fatal(err)
	}
	if secret, err := f.session.Secret(); err != nil || secret != "0123456789abcdef" {
		t.Fatal(secret, err)
	}
	// An identity-only service pair never enables the commands of another model.
	f = newFake(t, "WBS06", func(f *fake, _ *Options) { f.info.IdentityOnly = true })
	if id := f.mustProbe(); id.Supported || id.Capabilities.OTA || len(f.sent) != 1 {
		t.Fatal(id)
	}
}

func TestAFactoryNewBodySmartIsShownWithoutASecret(t *testing.T) {
	f := newFake(t, "WBS06", func(f *fake, _ *Options) {
		f.info.IdentityOnly = true
		f.probe.name, f.probe.secret, f.probe.boot, f.probe.firmware = "Body Smart", "", 2, 1311
		f.answer(0x101, append(f.probe.payload(), EncodeTLV(0x12c, []byte{1})...))
	})
	id := f.mustProbe()
	if id.Name != "Body Smart" || id.FirmwareVersion != 1311 || id.BootloaderVersion != 2 || id.SecretAvailable || id.Supported {
		t.Fatal(id)
	}
	if want := frame(0x101, EncodeTLV(0x12a, probeFrame)); len(f.sent) != 1 || !slices.Equal(f.sent[0], want) {
		t.Fatal(f.sent)
	}
	refused(t, f, "unrecognised")
}

func TestBadIdentitiesAreRefused(t *testing.T) {
	for _, change := range []func(*probeOpts){
		func(p *probeOpts) { p.secret = "" },
		func(p *probeOpts) { p.secret = "bad-key" },
		func(p *probeOpts) { p.name, p.secret = "Body Smart", "bad-key" },
		func(p *probeOpts) { p.mac = "nope" },
	} {
		f := newFake(t, "WBS06", func(f *fake, _ *Options) { change(&f.probe) })
		if _, err := f.session.Probe(ctx); err == nil || err.Error() != "Probe contains an invalid device identity" {
			t.Fatal(err)
		}
		if _, err := f.session.Identity(); err == nil || len(f.sent) != 1 {
			t.Fatal(f.sent)
		}
	}
	f := newFake(t, "WBS06")
	f.answer(0x101, []byte{1})
	if _, err := f.session.Probe(ctx); !IsProtocol(err) {
		t.Fatal(err)
	}
}

func TestEverythingNeedsAProbe(t *testing.T) {
	f := newFake(t, "WBS06")
	s := f.session
	_, e1 := s.CompleteSetup(ctx)
	_, e2 := s.ReadServer(ctx)
	_, e3 := s.SetServer(ctx, "a.example", "http")
	_, e4 := s.ReadWifi(ctx)
	_, e5 := s.ConnectWifi(ctx, "a", "password")
	_, e6 := s.SetTime(ctx, 1, 0, 0, 0)
	_, e7 := f.install(nil)
	_, e8 := s.Export()
	_, e9 := s.Secret()
	_, e10 := s.Identity()
	_, e11 := s.Capabilities()
	for i, err := range []error{e1, e2, e3, e4, e5, e6, e7, e8, e9, e10, e11} {
		if err == nil || err.Error() != "Probe & Complete Connection first" {
			t.Error(i, err)
		}
	}
	if len(f.sent) != 0 || s.Model() != "WBS06" {
		t.Fatal(f.sent)
	}
}

func TestTheIdentityJSONHasYOWsMembersAndTheSecret(t *testing.T) {
	f := newFake(t, "WBS06")
	raw, err := json.Marshal(f.mustProbe())
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"name": "Body", "mac": "020000000006", "hardwareVersion": 16777215.0, "identifier": "test", "bootloaderVersion": 4.0,
		"firmwareVersion": 126.0, "rescueVersion": 16777215.0, "model": "WBS06", "observedAt": "2026-12-24T10:00:00.123456+00:00",
		"supported": true, "transport": "ble", "connectionWarning": nil, "secretAvailable": true, "secret": "0123456789abcdef",
		"capabilities": map[string]any{
			"ota": true, "serverRead": true, "serverWrite": true, "serverTransports": []any{"http", "https"}, "hostnameMaxBytes": 48.0,
			"wifiWrite": true, "wifiRead": "ssid-only", "wifiConnectionResult": "device-reported", "completeSetup": true,
			"enrollment": true, "firmwareRead": false, "otaDestinationRead": false,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s", raw)
	}
	if raw, _ := json.Marshal(Capabilities{}); !strings.Contains(string(raw), `"wifiRead":false`) {
		t.Fatalf("%s", raw)
	}
}

func TestOldAndNewVersionsStaySupportedAndTheExportKeepsTheProbeTime(t *testing.T) {
	for candidate, versions := range map[string][]int64{"WBS06": {1181, 123, 124, 125, 126, 127}, "WBS03": {921, 100, 101, 102}} {
		f := newFake(t, candidate)
		f.mustProbe()
		for _, version := range versions {
			f.session.identity.firmwareVersion = version
			c, err := f.session.Capabilities()
			record, err2 := f.session.Export()
			if err != nil || err2 != nil || !c.OTA || c.ServerWrite != (version != 1181 && version != 921) ||
				record.FirmwareVersion != version || record.CapturedAt != testTime.Unix() || record.HardwareVersion != 0xffffff {
				t.Error(candidate, version, c, record, err, err2)
			}
		}
	}
	// The host limit of firmware that cannot write the server yet.
	for candidate, want := range map[string]int{"WBS06": 48, "WBS03": 59} {
		f := newFake(t, candidate)
		f.probe.firmware = map[string]uint32{"WBS06": 1181, "WBS03": 921}[candidate]
		if c := f.mustProbe().Capabilities; c.HostnameMaxBytes != want || c.ServerWrite {
			t.Error(candidate, c)
		}
	}
	if got := timestamp(testTime.Truncate(time.Second)); got != "2026-12-24T10:00:00+00:00" {
		t.Error(got)
	}
}

func TestClassicRetriesOnlyTheReadOnlyProbe(t *testing.T) {
	var logged []string
	f := newFake(t, "WBS03", func(f *fake, o *Options) {
		o.Timings.ClassicProbeFirst = 10 * time.Millisecond
		o.Logf = func(s string, _ ...any) { logged = append(logged, s) }
	})
	probes := 0
	f.override = func(got Frame) bool {
		probes++
		return probes == 1
	}
	if id := f.mustProbe(); id.Model != "WBS03" || probes != 2 || len(logged) != 1 {
		t.Fatal(id, probes, logged)
	}
	if len(f.sent) != 3 || string(f.sent[0]) != "\x01\x00" || f.session.OTAStarted() {
		t.Fatal(f.sent)
	}
}

func TestClassicWorksWithoutAResetEcho(t *testing.T) {
	f := newFake(t, "WBS03")
	f.writeErr = func(p []byte) error {
		if string(p) == "\x01\x00" {
			return errSwallowed
		}
		return nil
	}
	if _, err := f.session.Probe(ctx); !errors.Is(err, errSwallowed) {
		t.Fatal(err)
	}
	f.writeErr = nil
	f.classic = true
	f.session.reset <- struct{}{} // a stale echo is dropped before the reset is sent
	silent := &silentReset{f}
	f.session.Attach(silent)
	if _, err := f.session.Probe(ctx); err != nil {
		t.Fatal(err)
	}
}

var errSwallowed = errors.New("write failed")

type silentReset struct{ *fake }

func (s *silentReset) Write(ctx context.Context, p []byte) error {
	if string(p) == "\x01\x00" {
		return nil
	}
	return s.fake.Write(ctx, p)
}

func TestAClassicProbeCanBeCancelledWhileItWaits(t *testing.T) {
	for _, wait := range []func(*Timings){
		func(tm *Timings) { tm.ClassicResetWait = time.Minute },
		func(tm *Timings) { tm.ClassicResetWait, tm.ClassicSettle = 0, time.Minute },
	} {
		f := newFake(t, "WBS03", func(_ *fake, o *Options) { wait(o.Timings) })
		f.session.Attach(&silentReset{f})
		c, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
		defer cancel()
		if _, err := f.session.Probe(c); !errors.Is(err, context.DeadlineExceeded) || len(f.sent) != 0 {
			t.Fatal(err)
		}
	}
}

func TestControlFramesRespectTheNegotiatedMTU(t *testing.T) {
	f := newFake(t, "WBS06")
	f.mustProbe()
	f.session.mtu = 20
	before := len(f.sent)
	if _, err := f.session.request(ctx, 0x103, make([]byte, 30), time.Second); err == nil || err.Error() != "Control frame exceeds the scale's negotiated MTU" {
		t.Fatal(err)
	}
	if _, err := f.session.request(ctx, 0x103, make([]byte, 9000), time.Second); err == nil || err.Error() != "WPP frame too large" {
		t.Fatal(err)
	}
	f.maxWrite = 4
	if _, err := f.session.request(ctx, 0x113, nil, time.Second); err == nil || err.Error() != "Command exceeds the Bluetooth write limit" {
		t.Fatal(err)
	}
	if len(f.sent) != before {
		t.Fatal("sent")
	}
	// Over classic the stream envelope has its own limit.
	f = newFake(t, "WBS03")
	f.mustProbe()
	if err := f.session.send(ctx, nil); err == nil || err.Error() != "Invalid serial packet size" {
		t.Fatal(err)
	}
}

func TestTheReplyIsAwaited(t *testing.T) {
	probed := func(t *testing.T) *fake {
		f := newFake(t, "WBS06")
		f.mustProbe()
		return f
	}
	silent := func(payload ...[]byte) func(*fake) {
		return func(f *fake) {
			f.override = func(Frame) bool {
				for _, p := range payload {
					f.session.Receive(p)
				}
				return true
			}
		}
	}
	for want, scale := range map[string]func(*fake){
		"scale response timed out":        silent(),
		"Unexpected OTA response order":   silent(frame(0x402, nil)),
		"Invalid WPP frame header":        silent([]byte{9, 0, 0, 0, 0}),
		"Expected one WPP value 0x110":    silent(frame(0x100, nil)),
		"Invalid WPP error":               silent(frame(0x100, EncodeTLV(0x110, []byte{1}))),
		"Scale rejected command 0x113: 7": silent(frame(0x100, EncodeTLV(0x110, []byte{1, 0x13, 0, 0, 0, 7}))),
		"Scale disconnected":              func(f *fake) { f.override = func(Frame) bool { _ = f.session.Close(); return true } },
	} {
		f := probed(t)
		f.session.timings.Response = 20 * time.Millisecond
		scale(f)
		if _, err := f.session.CompleteSetup(ctx); err == nil || err.Error() != want {
			t.Error(want, err)
		}
	}
	// Frames that nobody asked for are passed over, until the time is up.
	f := probed(t)
	silent(frame(0x999, nil), frame(0x113, nil))(f)
	if done, err := f.session.CompleteSetup(ctx); err != nil || !done.Acknowledged || !done.ExpectedDisconnect {
		t.Fatal(done, err)
	}
	f.session.timings.Response = time.Nanosecond
	silent(frame(0x999, nil), frame(0x999, nil))(f)
	if _, err := f.session.CompleteSetup(ctx); !errors.Is(err, ErrTimeout) {
		t.Fatal(err)
	}
	// A cancelled wait is not a timeout.
	f = probed(t)
	c, cancel := context.WithCancel(ctx)
	f.override = func(Frame) bool { cancel(); return true }
	if _, err := f.session.CompleteSetup(c); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	// A scale that floods cannot grow the queue without bound.
	for range maxInbox + 10 {
		f.session.Receive(frame(0x999, nil))
	}
	if len(f.session.inbox) != maxInbox {
		t.Fatal(len(f.session.inbox))
	}
}

type stuck struct{ *fake }

func (stuck) Write(c context.Context, _ []byte) error { <-c.Done(); return errSwallowed }

func TestWritesAreBoundedAndNeedATransport(t *testing.T) {
	f := newFake(t, "WBS06")
	f.session.timings.Write = time.Millisecond
	f.session.Attach(stuck{f})
	if _, err := f.session.Probe(ctx); !errors.Is(err, ErrTimeout) {
		t.Fatal(err)
	}
	s, err := New("WBS06", Options{})
	if err != nil || s.Close() != nil {
		t.Fatal(err)
	}
	if _, err := s.Probe(ctx); !errors.Is(err, errDisconnected) {
		t.Fatal(err)
	}
	// The defaults.
	s.logf("nothing")
	if s.timings != DefaultTimings() || s.now().IsZero() || s.targetID() == 0 {
		t.Fatal(s.timings)
	}
	if _, err := New("WS30", Options{}); err == nil || err.Error() != "Unsupported model" {
		t.Fatal(err)
	}
	if !slices.Equal(Models(), []string{"WBS05", "WBS05S", "WBS06", "WBS13", "WBS03", "WBS04", "WBS02", "WBS08", "WBS12"}) {
		t.Fatal(Models())
	}
	if err := f.session.Close(); err != nil || !f.closed {
		t.Fatal(err)
	}
}

// A Backend user: the candidate of a classic scan is normalised to the model the scale says it is.
type fakeBackend struct{ f *fake }

func (b fakeBackend) Scan(_ context.Context, found func(Candidate)) error {
	found(Candidate{DeviceID: "classic-body", Name: "Body BC", ModelCandidate: "WBS03", Presence: "seen"})
	return nil
}

func (b fakeBackend) Connect(context.Context, string, func([]byte), func()) (Transport, error) {
	return b.f, nil
}

func TestAClassicScanCandidateBecomesTheModelTheScaleIs(t *testing.T) {
	var backend Backend = fakeBackend{newFake(t, "WBS03", identifies("WBS06", 551), func(f *fake, _ *Options) { f.maxWrite = 1018 })}
	var found []Candidate
	if err := backend.Scan(ctx, func(c Candidate) { found = append(found, c) }); err != nil {
		t.Fatal(err)
	}
	f := backend.(fakeBackend).f
	s, err := New(found[0].ModelCandidate, Options{Timings: fast()})
	if err != nil {
		t.Fatal(err)
	}
	f.session = s
	link, err := backend.Connect(ctx, found[0].DeviceID, s.Receive, s.Disconnected)
	if err != nil {
		t.Fatal(err)
	}
	s.Attach(link)
	id, err := s.Probe(ctx)
	if err != nil || id.Model != "WBS06" || id.Transport != "classic" || !id.Capabilities.OTA {
		t.Fatal(id, err)
	}
}

func TestASleepMatIsRefusedAfterItsIdentityAlone(t *testing.T) {
	for _, tc := range []struct{ profile, name string }{{"WSM02", "Sleep"}, {"WSM02", "anything"}, {SharedWPPProfile, "Sleep Analyzer"}} {
		f := newFake(t, "WBS06", profile(tc.profile, tc.name, 6, 6201))
		if _, err := f.session.Probe(t.Context()); err == nil || !strings.Contains(err.Error(), "Sleep mat") {
			t.Fatal(tc, err)
		}
		if !slices.Equal(f.commands(), []uint16{0x101}) {
			t.Fatal(tc, f.commands())
		}
		if _, err := f.session.Identity(); err == nil {
			t.Fatal("a refused mat has an identity")
		}
	}
}

func TestSharedServiceAloneCannotPromoteADeviceToBodyComp(t *testing.T) {
	for _, challenge := range []bool{false, true} {
		f := newFake(t, "WBS06", profile(SharedWPPProfile, "Unknown", 6, 6201))
		want := "Unrecognized identity"
		if challenge {
			want = "requires authentication"
			f.override = func(Frame) bool { f.reply(frame(0x128, nil)); return true }
		}
		if _, err := f.session.Probe(t.Context()); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatal(err)
		}
		if _, err := f.session.Identity(); err == nil || !slices.Equal(f.commands(), []uint16{0x101}) {
			t.Fatal(err, f.commands())
		}
	}
}
