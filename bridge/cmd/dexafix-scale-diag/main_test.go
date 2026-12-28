package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	bridgeble "github.com/trueforge-org/dexafix/pkg/yow/bridge/ble"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

type fakeRadio func(context.Context, func(scale.Candidate)) error

func (f fakeRadio) Scan(ctx context.Context, found func(scale.Candidate)) error {
	return f(ctx, found)
}

func TestScanReportsOnlyAllowListedHintsAndRedactsAdvertisements(t *testing.T) {
	var out, stderr bytes.Buffer
	const private = "private-device-data\x1b[2J"
	scan := fakeRadio(func(ctx context.Context, found func(scale.Candidate)) error {
		deadline, ok := ctx.Deadline()
		if left := time.Until(deadline); !ok || left <= 0 || left > 2*time.Second {
			t.Fatalf("expected bounded scan deadline, got %v (set: %v)", left, ok)
		}
		rssi := -51
		found(scale.Candidate{DeviceID: private, Name: "Body Smart", RSSI: &rssi, ModelCandidate: "WBS06"})
		rssi = -72
		found(scale.Candidate{DeviceID: "unique-2", Name: "Body Scan", RSSI: &rssi, ModelCandidate: "WBS06"})
		rssi = -128
		found(scale.Candidate{DeviceID: "unique-3", Name: "Body Scan " + private, RSSI: &rssi, ModelCandidate: "WBS08"})
		found(scale.Candidate{DeviceID: "unique-4", Name: strings.Repeat("B", 1024)})
		return nil
	})
	if code := run(context.Background(), []string{"scan", "--duration=2s", "--json"}, &out, &stderr, scan); code != 0 {
		t.Fatalf("exit = %d: %s", code, &stderr)
	}
	if strings.Contains(out.String(), "private") || strings.Contains(out.String(), "unique-") || strings.Contains(out.String(), "WBS06") || stderr.Len() != 0 {
		t.Fatalf("unexpected output: %s / %s", &out, &stderr)
	}
	var got struct {
		Version   int
		Identity  string
		Firmware  string
		Truncated bool
		Devices   []struct {
			ModelHint string
			RSSI      *int
		}
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != 1 || got.Identity != "unsupported" || got.Firmware != "unsupported" || got.Truncated || len(got.Devices) != 4 {
		t.Fatalf("report = %+v", got)
	}
	for i, hint := range []string{"WBS13", "WBS08", "unknown", "unknown"} {
		if got.Devices[i].ModelHint != hint {
			t.Errorf("device %d: model hint = %q, want %q", i+1, got.Devices[i].ModelHint, hint)
		}
	}
	if a, b := got.Devices[0].RSSI, got.Devices[1].RSSI; a == nil || b == nil || *a != -51 || *b != -72 || got.Devices[2].RSSI != nil || got.Devices[3].RSSI != nil {
		t.Fatalf("RSSI not copied and validated: %+v", got.Devices)
	}
}

func TestScanDeduplicatesAndCapsVisibleResults(t *testing.T) {
	var out, stderr bytes.Buffer
	scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
		found(scale.Candidate{Name: "Body Smart"})
		found(scale.Candidate{DeviceID: strings.Repeat("x", 256), Name: "Body Smart"})
		found(scale.Candidate{DeviceID: "0", Name: "Unnamed Body Scale"})
		found(scale.Candidate{DeviceID: "0", Name: "Body Scan"})
		for i := 1; i < 64; i++ {
			found(scale.Candidate{DeviceID: fmt.Sprint(i), Name: "Body Smart"})
		}
		return nil
	})
	if code := run(context.Background(), []string{"scan"}, &out, &stderr, scan); code != 0 {
		t.Fatalf("exit = %d: %s", code, &stderr)
	}
	if strings.Count(out.String(), "model hint ") != 32 || !strings.Contains(out.String(), "1. model hint WBS08") || !strings.Contains(out.String(), "limited to 32") || !strings.Contains(out.String(), "No connection") {
		t.Fatalf("report = %s", &out)
	}
}

func TestBLEDiscoveryDoesNotFilterOutBodyScan(t *testing.T) {
	var wbs08Service string
	for _, pair := range scale.WPPServices() {
		if pair.Profile == "WBS08" {
			wbs08Service = pair.Service
		}
	}
	if wbs08Service == "" {
		t.Fatal("WBS08 service is missing")
	}
	rssi := -45
	radio := &bridgeble.Central{Radio: fakeAdvertisements{
		{ID: "named", Name: "Body Scan", RSSI: &rssi},
		{ID: "unnamed", Services: []string{wbs08Service}},
		{ID: "unrelated", Name: "Unrelated"},
	}}
	var out, stderr bytes.Buffer
	if code := run(context.Background(), []string{"scan"}, &out, &stderr, radio); code != 0 {
		t.Fatalf("exit = %d: %s", code, &stderr)
	}
	if !strings.Contains(out.String(), "1. model hint WBS08 (RSSI -45 dBm)\n2. model hint unknown\n") || strings.Count(out.String(), "model hint ") != 2 {
		t.Fatalf("report = %s", &out)
	}
}

type fakeAdvertisements []bridgeble.Advertisement

func (f fakeAdvertisements) Scan(_ context.Context, found func(bridgeble.Advertisement)) error {
	for _, a := range f {
		found(a)
	}
	return nil
}

func (fakeAdvertisements) Connect(context.Context, string, func()) (bridgeble.Peripheral, error) {
	panic("discovery must never connect")
}

func TestScanIgnoresCallbacksAfterReturning(t *testing.T) {
	var late func(scale.Candidate)
	radio := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
		found(scale.Candidate{DeviceID: "one", Name: "Body Scan"})
		late = found
		return nil
	})
	report, err := discover(context.Background(), radio, defaultDuration, false)
	if err != nil {
		t.Fatal(err)
	}
	late(scale.Candidate{DeviceID: "one", Name: "Body Smart"})
	if len(report.Devices) != 1 || report.Devices[0].ModelHint != "WBS08" {
		t.Fatalf("late callback changed discovery: %+v", report)
	}
}

func TestScanOnlyRunsOnExplicitValidInvocation(t *testing.T) {
	for _, tt := range []struct {
		args []string
		code int
	}{
		{nil, 2}, {[]string{"--help"}, 0}, {[]string{"scan", "--help"}, 0}, {[]string{"connect", "private"}, 2},
		{[]string{"scan", "--target=private"}, 2}, {[]string{"scan", "private"}, 2},
		{[]string{"scan", "--duration=private"}, 2}, {[]string{"scan", "--duration=0s"}, 2}, {[]string{"scan", "--duration=16s"}, 2},
	} {
		var out, stderr bytes.Buffer
		scan := fakeRadio(func(context.Context, func(scale.Candidate)) error {
			t.Fatal("unexpected radio scan")
			return nil
		})
		if code := run(context.Background(), tt.args, &out, &stderr, scan); code != tt.code || strings.Contains(out.String()+stderr.String(), "private") {
			t.Errorf("exit = %d (want %d); unexpected output: %s / %s", code, tt.code, &out, &stderr)
		}
	}
}

func TestScanReportsEmptyResultsAndSanitizesFailures(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		code int
		want string
	}{
		{"empty", nil, 0, "No scale candidates"},
		{"failed", errors.New("private radio error"), 1, "Bluetooth scan failed"},
		{"timed out", context.DeadlineExceeded, 1, "Bluetooth scan timed out"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			scan := fakeRadio(func(context.Context, func(scale.Candidate)) error { return tt.err })
			code := run(context.Background(), []string{"scan"}, &out, &stderr, scan)
			if combined := out.String() + stderr.String(); code != tt.code || !strings.Contains(combined, tt.want) || strings.Contains(combined, "private") {
				t.Fatalf("exit = %d; output = %q", code, combined)
			}
		})
	}
}

func TestCancelledScanStopsWithoutReportingSuccess(t *testing.T) {
	for _, before := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		if before {
			cancel()
		}
		var stderr bytes.Buffer
		scan := fakeRadio(func(ctx context.Context, _ func(scale.Candidate)) error {
			if before {
				t.Error("already canceled but scanned anyway")
			}
			cancel()
			return ctx.Err()
		})
		code := run(ctx, []string{"scan"}, io.Discard, &stderr, scan)
		cancel()
		if code != 1 || !strings.Contains(stderr.String(), "Bluetooth scan canceled") {
			t.Fatalf("exit = %d; output = %q", code, &stderr)
		}
	}
}

func TestReportWriteFailureDoesNotLeakDetails(t *testing.T) {
	for _, args := range [][]string{{"scan"}, {"scan", "--json"}} {
		var stderr bytes.Buffer
		scan := fakeRadio(func(context.Context, func(scale.Candidate)) error { return nil })
		if code := run(context.Background(), args, brokenOutput{}, &stderr, scan); code != 1 || stderr.String() != "Could not write discovery report.\n" {
			t.Fatalf("exit = %d; output = %q", code, &stderr)
		}
	}
}

type brokenOutput struct{}

func (brokenOutput) Write([]byte) (int, error) { return 0, errors.New("private path") }
