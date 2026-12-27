package radio

import (
	"context"
	"encoding/binary"
	"errors"
	"slices"
	"testing"
	"time"
	"unicode/utf16"

	bridgeclassic "github.com/trueforge-org/dexafix/pkg/yow/bridge/classic"
)

func rawDevice(address uint64, name string, remembered bool, seen time.Time) []byte {
	raw := make([]byte, deviceInfoSize)
	binary.LittleEndian.PutUint64(raw[atAddress:], address)
	if remembered {
		binary.LittleEndian.PutUint32(raw[atRemembered:], 1)
	}
	if !seen.IsZero() {
		for i, v := range []int{seen.Year(), int(seen.Month()), 0, seen.Day(), seen.Hour(), seen.Minute(), seen.Second(), 0} {
			binary.LittleEndian.PutUint16(raw[atLastSeen+2*i:], uint16(v))
		}
	}
	for i, u := range utf16.Encode([]rune(name)) {
		binary.LittleEndian.PutUint16(raw[atName+2*i:], u)
	}
	return raw
}

func TestParseDeviceInfo(t *testing.T) {
	seen := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	d, ok := parseDeviceInfo(rawDevice(0x0024E4010203, "WS-30", true, seen))
	if !ok || formatAddress(d.address) != "00:24:E4:01:02:03" || d.name != "WS-30" || !d.remembered ||
		d.connected || d.authenticated || !d.lastSeen.Equal(seen) {
		t.Fatalf("%+v", d)
	}
	if _, ok := parseDeviceInfo(make([]byte, deviceInfoSize-1)); ok {
		t.Fatal("a short structure was read")
	}
	// A name that fills the field has no terminator.
	full := rawDevice(1, "", false, time.Time{})
	for at := atName; at < deviceInfoSize; at += 2 {
		full[at] = 'a'
	}
	if d, _ := parseDeviceInfo(full); len(d.name) != 248 || !d.lastSeen.IsZero() {
		t.Fatalf("%d %v", len(d.name), d.lastSeen)
	}
}

func TestParseAddress(t *testing.T) {
	a, err := parseAddress("00:24:E4:01:02:03")
	if err != nil || a != 0x0024E4010203 {
		t.Fatal(a, err)
	}
	for _, bad := range []string{"", "00:24", "00:24:E4:01:02:ZZ", "00:24:E4:01:02:3"} {
		if _, err := parseAddress(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// scanFor runs a scan with that much time left, of which every search takes 5 s.
func scanFor(t *testing.T, left time.Duration) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	deadline, _ := ctx.Deadline()
	var inquiries []byte
	search := func(inquiry byte, _ func([]byte)) error {
		inquiries = append(inquiries, inquiry)
		left -= 5 * time.Second
		return nil
	}
	clock := func() time.Time { return deadline.Add(-left) }
	if err := scanDevices(ctx, search, clock, func(bridgeclassic.Device) {}); err != nil {
		t.Fatal(err)
	}
	return inquiries
}

func TestScanDevicesFitsTheInquiriesInTheTime(t *testing.T) {
	for left, want := range map[time.Duration][]byte{
		30 * time.Second: {0, 4, 4, 4, 4, 2},
		12 * time.Second: {0, 3},
		5 * time.Second:  {0, 1},
	} {
		if got := scanFor(t, left); !slices.Equal(got, want) {
			t.Errorf("%v: %v, want %v", left, got, want)
		}
	}
}

func TestScanDevicesReportsUntilItIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	defer close(release)
	search := func(inquiry byte, each func([]byte)) error {
		each(nil)
		each(rawDevice(0x0024E4000001, "WS-50", true, time.Time{}))
		if inquiry != 0 {
			<-release // an inquiry cannot be interrupted
		}
		return nil
	}
	var found []bridgeclassic.Device
	err := scanDevices(ctx, search, time.Now, func(d bridgeclassic.Device) {
		if found = append(found, d); len(found) == 2 {
			cancel()
		}
	})
	want := bridgeclassic.Device{Address: "00:24:E4:00:00:01", Name: "WS-50", Paired: true}
	if err != nil || len(found) != 2 || found[0] != want {
		t.Fatal(err, found)
	}
}

func TestScanDevicesPassesAFailureOn(t *testing.T) {
	failure := errors.New("no radio")
	err := scanDevices(context.Background(), func(byte, func([]byte)) error { return failure }, time.Now, nil)
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

func TestReportedPresence(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		device  winDevice
		inquiry bool
		seen    bool
	}{
		"unknown, from an inquiry": {winDevice{}, true, true},
		"listed without one":       {winDevice{}, false, false},
		"remembered and heard":     {winDevice{remembered: true, lastSeen: now}, true, true},
		"remembered, seen before":  {winDevice{remembered: true, lastSeen: now.Add(-time.Hour)}, true, false},
		"paired, clock ahead":      {winDevice{authenticated: true, lastSeen: now.Add(time.Hour)}, true, false},
		"connected, never seen":    {winDevice{connected: true}, true, false},
	} {
		if got := reported(c.device, c.inquiry, now, now).Seen; got != c.seen {
			t.Errorf("%s: seen %v", name, got)
		}
	}
}
