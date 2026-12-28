package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/bridge/internal/radio"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

func TestInspectSelectsFromCurrentScanWithoutPrintingIdentifiers(t *testing.T) {
	var out, stderr bytes.Buffer
	scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
		found(scale.Candidate{DeviceID: "private-one", Name: "Body Smart"})
		found(scale.Candidate{DeviceID: "private-two", Name: "Body Scan"})
		return nil
	})
	read := func(ctx context.Context, target string, progress radio.GATTProgress) (radio.GATTReport, error) {
		if !strings.Contains(stderr.String(), "2. model hint WBS08") || target != "private-two" {
			t.Fatalf("inspection did not use the explicitly selected candidate")
		}
		if progress != nil {
			t.Fatal("progress enabled without --verbose")
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("inspection has no deadline")
		}
		return radio.GATTReport{}, nil
	}
	code := runCommand(context.Background(), []string{"inspect", "--target=prompt", "--allow-os-pairing", "--json"}, strings.NewReader("2\n"), &out, &stderr, scan, read)
	if code != 0 || !strings.Contains(out.String(), `"status":"unsupported"`) || strings.Contains(out.String()+stderr.String(), "private") || !strings.Contains(stderr.String(), "may prompt") {
		t.Fatalf("exit = %d, output = %s / %s", code, &out, &stderr)
	}
}

func TestInspectRequiresConsentAndNeverEchoesTargetOrErrors(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		input string
		err   error
		code  int
		want  string
	}{
		{[]string{"--target=prompt"}, "1\n", nil, 2, "--allow-os-pairing"},
		{[]string{"--target=private", "--allow-os-pairing"}, "1\n", nil, 2, "--target=prompt"},
		{[]string{"--target=prompt", "--allow-os-pairing"}, "private\n", nil, 2, "Invalid selection"},
		{[]string{"--target=prompt", "--allow-os-pairing"}, "2\n", nil, 2, "Invalid selection"},
		{[]string{"--target=prompt", "--allow-os-pairing"}, "1\n", radio.ErrGATTDenied, 1, "denied"},
		{[]string{"--target=prompt", "--allow-os-pairing", "--verbose"}, "1\n", errors.New("private error"), 1, "failed"},
	} {
		var stderr bytes.Buffer
		scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
			if len(tc.args) < 2 || tc.args[0] != "--target=prompt" {
				t.Fatal("scanned without valid flags")
			}
			found(scale.Candidate{DeviceID: "private-id", Name: "Body Scan"})
			return nil
		})
		read := func(context.Context, string, radio.GATTProgress) (radio.GATTReport, error) {
			if tc.err == nil {
				t.Fatal("read without valid selection")
			}
			return radio.GATTReport{}, tc.err
		}
		code := runCommand(context.Background(), append([]string{"inspect"}, tc.args...), strings.NewReader(tc.input), io.Discard, &stderr, scan, read)
		if code != tc.code || !strings.Contains(stderr.String(), tc.want) || strings.Contains(stderr.String(), "private") {
			t.Fatalf("exit = %d, stderr = %q", code, &stderr)
		}
	}
}

func TestInspectWritesPartialResultsButFailsWhenAccessIsDenied(t *testing.T) {
	var out, stderr bytes.Buffer
	scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
		found(scale.Candidate{DeviceID: "private-id", Name: "Body Scan"})
		return nil
	})
	read := func(context.Context, string, radio.GATTProgress) (radio.GATTReport, error) {
		return radio.GATTReport{DeviceInformation: true, Model: "Body Scan"}, radio.ErrGATTDenied
	}
	code := runCommand(context.Background(), []string{"inspect", "--target=prompt", "--allow-os-pairing", "--json"}, strings.NewReader("1\n"), &out, &stderr, scan, read)
	if code != 1 || !strings.Contains(out.String(), `"status":"incomplete"`) || !strings.Contains(out.String(), `"model":"Body Scan"`) || !strings.Contains(stderr.String(), "access denied") {
		t.Fatalf("exit = %d, output = %s / %s", code, &out, &stderr)
	}
}

func TestInspectOutputSavesTheReportAndSafeDiagnosticEvents(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		args         []string
		err          error
		code         int
	}{
		{name: "output implies JSON", status: "available"},
		{name: "partial report with explicit JSON", status: "incomplete", args: []string{"--json", "--verbose"}, err: errors.Join(radio.ErrGATTDenied, errors.New("private-raw-value")), code: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "private-report.json")
			var out, stderr bytes.Buffer
			scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
				found(scale.Candidate{DeviceID: "private-id", Name: "private-raw-name"})
				return nil
			})
			verbose := tc.err != nil
			read := func(_ context.Context, id string, progress radio.GATTProgress) (radio.GATTReport, error) {
				if id != "private-id" || progress == nil {
					t.Fatal("missing candidate selection or capture callback")
				}
				progress(radio.GATTFirmware, radio.GATTInvalid)
				return radio.GATTReport{DeviceInformation: true, Model: "Body Scan"}, tc.err
			}
			args := append([]string{"inspect", "--target=prompt", "--allow-os-pairing", "--output", path}, tc.args...)
			code := runCommand(t.Context(), args, strings.NewReader("1\n"), &out, &stderr, scan, read)
			gotProgress := strings.Contains(stderr.String(), "standard GATT Firmware revision: invalid")
			if code != tc.code || out.Len() != 0 || strings.Contains(stderr.String(), "private-") || gotProgress != verbose {
				t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, &out, &stderr)
			}
			if tc.err != nil && !strings.Contains(stderr.String(), "access denied") {
				t.Fatal("missing inspection error for partial report")
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want := `{"version":1,"status":"` + tc.status + `","deviceInformation":true,"batteryService":false,"model":"Body Scan","diagnostics":[{"item":"standard GATT Firmware revision","outcome":"invalid"}]}` + "\n"
			if string(data) != want {
				t.Fatalf("report = %q, want %q", data, want)
			}
			if runtime.GOOS != "windows" {
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if mode := info.Mode().Perm(); mode != 0600 {
					t.Fatalf("report permissions = %o, want 600", mode)
				}
			}
		})
	}
}

func TestInspectOutputProtectsExistingFilesAndRedactsPathErrors(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "private-existing.json")
	if err := os.WriteFile(existing, []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{existing, filepath.Join(dir, "private-missing", "report.json")} {
		var out, stderr bytes.Buffer
		scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
			found(scale.Candidate{DeviceID: "private-id"})
			return nil
		})
		read := func(context.Context, string, radio.GATTProgress) (radio.GATTReport, error) {
			return radio.GATTReport{}, nil
		}
		args := []string{"inspect", "--target=prompt", "--allow-os-pairing", "--output=" + path}
		code := runCommand(t.Context(), args, strings.NewReader("1\n"), &out, &stderr, scan, read)
		if code != 1 || out.Len() != 0 || strings.Contains(stderr.String(), "private-") || !strings.Contains(stderr.String(), "Could not write inspection report") {
			t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, &out, &stderr)
		}
	}
	if data, err := os.ReadFile(existing); err != nil || string(data) != "keep me" {
		t.Fatalf("existing file changed: %q, %v", data, err)
	}
}

func TestInspectOutputDoesNotCreateAFileWithoutAReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	var out, stderr bytes.Buffer
	scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
		found(scale.Candidate{DeviceID: "fake-id"})
		return nil
	})
	read := func(context.Context, string, radio.GATTProgress) (radio.GATTReport, error) {
		return radio.GATTReport{}, radio.ErrGATTDenied
	}
	args := []string{"inspect", "--target=prompt", "--allow-os-pairing", "--output", path}
	code := runCommand(t.Context(), args, strings.NewReader("1\n"), &out, &stderr, scan, read)
	if code != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), "access denied") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, &out, &stderr)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("report destination should not exist: %v", err)
	}
}

func TestInspectOutputRejectsAnEmptyPathBeforeScanning(t *testing.T) {
	var out, stderr bytes.Buffer
	args := []string{"inspect", "--target=prompt", "--allow-os-pairing", "--output="}
	code := runCommand(t.Context(), args, strings.NewReader("1\n"), &out, &stderr, nil, nil)
	if code != 2 || out.Len() != 0 || !strings.Contains(stderr.String(), "--output PATH") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, &out, &stderr)
	}
}

func TestInspectOnUnsupportedPlatformDoesNotScan(t *testing.T) {
	var stderr bytes.Buffer
	code := runCommand(context.Background(), []string{"inspect", "--target=prompt", "--allow-os-pairing"}, strings.NewReader("1\n"), io.Discard, &stderr, nil, nil)
	if code != 1 || !strings.Contains(stderr.String(), "unsupported on this platform") {
		t.Fatalf("exit = %d, stderr = %q", code, &stderr)
	}
}

func TestInspectVerboseWritesOnlyRedactedProgressToStderr(t *testing.T) {
	var out, stderr bytes.Buffer
	scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
		if !strings.Contains(stderr.String(), "scan: starting") {
			t.Fatal("scan started without progress")
		}
		rssi := -61
		found(scale.Candidate{DeviceID: "private-id", Name: "private-name", RSSI: &rssi})
		return nil
	})
	read := func(_ context.Context, id string, progress radio.GATTProgress) (radio.GATTReport, error) {
		if id != "private-id" || !strings.Contains(stderr.String(), "selected candidate 1 (RSSI -61 dBm)") || progress == nil {
			t.Fatal("missing selection or progress")
		}
		progress(radio.GATTConnection, radio.GATTStarting)
		progress(radio.GATTDeviceInformation, radio.GATTNotExposed)
		progress(radio.GATTWithingsService, radio.GATTPresent)
		progress(radio.GATTModel, radio.GATTNotExposed)
		progress(radio.GATTCleanup, radio.GATTComplete)
		return radio.GATTReport{}, nil
	}
	code := runCommand(context.Background(), []string{"inspect", "--verbose", "--target=prompt", "--allow-os-pairing", "--json"}, strings.NewReader("1\n"), &out, &stderr, scan, read)
	if code != 0 || out.String() != "{\"version\":1,\"status\":\"unsupported\",\"deviceInformation\":false,\"batteryService\":false}\n" || strings.Contains(stderr.String(), "private") {
		t.Fatalf("exit = %d, output = %s / %s", code, &out, &stderr)
	}
	for _, want := range []string{radio.GATTInspectionBackend, "scan: 1 candidate", "native connection: starting", "standard GATT Device Information: not exposed", "known Withings service: present", "standard GATT Model: not exposed", "cleanup: complete"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("missing progress %q", want)
		}
	}
	elapsed := regexp.MustCompile(`^Inspect \[\+[0-9][0-9.msµsh]*\]: `)
	for _, line := range strings.Split(stderr.String(), "\n") {
		if strings.HasPrefix(line, "Inspect") && !elapsed.MatchString(line) {
			t.Errorf("no elapsed time in %q", line)
		}
	}

}
