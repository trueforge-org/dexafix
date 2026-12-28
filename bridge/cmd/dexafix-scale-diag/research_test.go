package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/bridge/internal/radio"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

const sleepService = "00000020-5749-5448-003f-000000000000"

type researchBackend struct {
	*simBackend
	candidates []scale.Candidate
	scans      int
}

func (b *researchBackend) Scan(_ context.Context, found func(scale.Candidate)) error {
	b.scans++
	for _, c := range b.candidates {
		found(c)
	}
	return nil
}

func TestUnfilteredScanRetainsSleepHintsWithoutPublishingPrivateNames(t *testing.T) {
	normal := &researchBackend{}
	all := &researchBackend{candidates: []scale.Candidate{
		{DeviceID: "private-id", Name: "private-name", NamePresent: true, AdvertisedServices: []string{"private-service"}},
		{DeviceID: "second", Name: "Sleep Analyzer"},
		{DeviceID: "third", AdvertisedServices: []string{strings.ToUpper(sleepService)}},
		{DeviceID: "third", AdvertisedServices: []string{sleepService}},
	}}
	var out, stderr bytes.Buffer
	if code := run(t.Context(), []string{"scan", "--all", "--json"}, &out, &stderr, diagnosticRadio{Backend: normal, all: all}); code != 0 {
		t.Fatal(code, stderr.String())
	}
	var got discoveryReport
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String()+stderr.String(), "private") || normal.scans != 0 || all.scans != 1 || !got.All || got.Observations != 4 || len(got.Devices) != 3 || !got.Devices[0].NamePresent || got.Devices[0].ModelHint != "unknown" || got.Devices[1].ModelHint != "WSM02" || got.Devices[2].ModelHint != "WSM02" || len(got.Devices[2].Services) != 1 || got.Devices[2].Services[0] != sleepService {
		t.Fatalf("unexpected result %s / %s", &out, &stderr)
	}
}

func TestLayoutRequiresExplicitConsentAndUsesTheFreshSelection(t *testing.T) {
	b := &researchBackend{candidates: []scale.Candidate{{DeviceID: "private-one"}, {DeviceID: "private-two", AdvertisedServices: []string{sleepService}}}}
	calls := 0
	r := diagnosticRadio{Backend: &researchBackend{}, all: b, layout: func(ctx context.Context, id string) (radio.LayoutReport, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok || id != "private-two" {
			t.Fatalf("unexpected selection %q", id)
		}
		return radio.LayoutReport{Services: []radio.LayoutService{{UUID: sleepService}}}, nil
	}}
	args := []string{"gatt-layout", "--all", "--target=prompt"}
	if code := runCommand(t.Context(), args, strings.NewReader("2\n"), io.Discard, io.Discard, r, nil); code != 2 || b.scans != 0 {
		t.Fatal("scanned without consent")
	}
	path := filepath.Join(t.TempDir(), "report.json")
	args = append(args, "--allow-os-pairing", "--verbose", "--output", path)
	var out, stderr bytes.Buffer
	if code := runCommand(t.Context(), args, strings.NewReader("2\n"), &out, &stderr, r, nil); code != 0 {
		t.Fatal(code, stderr.String())
	}
	data, err := os.ReadFile(path)
	if err != nil || !json.Valid(data) || !bytes.Contains(data, []byte(sleepService)) || strings.Contains(string(data)+stderr.String(), "private") || out.Len() != 0 || calls != 1 || b.scans != 1 {
		t.Fatalf("%s / %s: %v", data, &stderr, err)
	}
	if code := runCommand(t.Context(), args, strings.NewReader("2\n"), &out, &stderr, r, nil); code != 1 || !strings.Contains(stderr.String(), "Could not write") {
		t.Fatal("overwrote layout report")
	}
}

func TestProbeDoesNotEnterDumpForARecognizedScale(t *testing.T) {
	b := &researchBackend{simBackend: &simBackend{}, candidates: []scale.Candidate{{DeviceID: "private-id", Name: "Body Smart"}}}
	var out, stderr bytes.Buffer
	code := runCommand(t.Context(), []string{"probe", "--target=prompt", "--allow-os-pairing", "--all"}, strings.NewReader("1\n"), &out, &stderr, diagnosticRadio{Backend: &researchBackend{}, all: b}, nil)
	if code != 0 || !json.Valid(out.Bytes()) || strings.Contains(out.String()+stderr.String(), "private") || b.link == nil || !b.link.isClosed() {
		t.Fatalf("%d %s %s", code, &out, &stderr)
	}
	if got := b.link.writtenCommands(); len(got) != 1 || got[0] != dumpProbeCommand {
		t.Fatalf("wrote %x", got)
	}
}

func TestDumpRefusesSleepHintEvenWhenConfirmed(t *testing.T) {
	b := &researchBackend{simBackend: &simBackend{}, candidates: []scale.Candidate{{DeviceID: "mat", Name: "Sleep"}}}
	var stderr bytes.Buffer
	if code := runCommand(t.Context(), []string{"dump", "--target=prompt", "--allow-os-pairing"}, strings.NewReader("1\ny\n"), io.Discard, &stderr, b, nil); code != 1 || b.link != nil || !strings.Contains(stderr.String(), "Use probe") {
		t.Fatal(code, stderr.String())
	}
}

func TestDiagnosticErrorsDoNotPrintPrivateTransportDetails(t *testing.T) {
	b := &researchBackend{candidates: []scale.Candidate{{DeviceID: "private-device"}}}
	for _, failure := range []error{radio.ErrGATTUnsupported, errors.New("private-error"), context.DeadlineExceeded} {
		var out, stderr bytes.Buffer
		r := diagnosticRadio{Backend: b, layout: func(context.Context, string) (radio.LayoutReport, error) { return radio.LayoutReport{}, failure }}
		if code := runCommand(t.Context(), []string{"gatt-layout", "--target=prompt", "--allow-os-pairing"}, strings.NewReader("1\n"), &out, &stderr, r, nil); code != 1 || out.Len() != 0 || stderr.Len() == 0 || strings.Contains(stderr.String(), "private") {
			t.Fatalf("%d %s %s", code, &out, &stderr)
		}
	}
}

func TestSleepInspectorRequiresConsentAndSleepHint(t *testing.T) {
	b := &researchBackend{candidates: []scale.Candidate{{DeviceID: "private-id", Name: "Body Comp"}, {DeviceID: "private-two", Name: "Sleep"}}}
	calls := 0
	r := diagnosticRadio{Backend: b, sleep: func(_ context.Context, id string) (radio.SleepReport, error) {
		if id != "private-two" {
			t.Fatal("wrong device")
		}
		calls++
		return radio.SleepReport{Version: 1, Status: "available", Layout: "shared-wbs12-wsm02"}, nil
	}}
	args := []string{"inspect", "--sleep", "--target=prompt", "--json", "--verbose"}
	if code := runCommand(t.Context(), args, strings.NewReader("2\n"), io.Discard, io.Discard, r, nil); code != 2 || b.scans != 0 {
		t.Fatal(code)
	}
	args = append(args, "--allow-os-pairing")
	var out, stderr bytes.Buffer
	if code := runCommand(t.Context(), args, strings.NewReader("1\n"), &out, &stderr, r, nil); code != 1 || calls != 0 {
		t.Fatal(code)
	}
	if code := runCommand(t.Context(), args, strings.NewReader("2\n"), &out, &stderr, r, nil); code != 0 || calls != 1 || !strings.Contains(out.String(), "shared-wbs12-wsm02") || strings.Contains(out.String()+stderr.String(), "private") {
		t.Fatal(code, out.String(), stderr.String())
	}
}

func TestProbeWorkflowsAreBasedOnTheReplyNotTheSharedPair(t *testing.T) {
	for _, tc := range []struct {
		name, model, workflow string
		state                 *int
		challenge             bool
	}{
		{"Sleep", "WSM02", "initial-onboarding", intPtr(1), false},
		{"Sleep", "WSM02", "undetermined", nil, false},
		{"Sleep", "WSM02", "undetermined", intPtr(0), false},
		{"Body Comp", "WBS12", "", nil, false},
		{"unrecognized", "unknown", "", nil, false},
		{"challenge", "unknown", "existing-association", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &matBackend{simBackend: &simBackend{probeReply: func() [][]byte {
				if tc.challenge {
					return dumpResponse(0x128, []byte("private"))
				}
				return probeReply(tc.name, 6, 6201, tc.state)
			}}}
			var out, stderr bytes.Buffer
			code := runCommand(t.Context(), []string{"probe", "--target=prompt", "--allow-os-pairing", "--json"}, strings.NewReader("1\n"), &out, &stderr, b, nil)
			var result map[string]any
			if err := json.Unmarshal(out.Bytes(), &result); err != nil || result["model"] != tc.model || strings.Contains(out.String(), "private") {
				t.Fatal(code, err, out.String())
			}
			if workflow, _ := result["workflow"].(string); workflow != tc.workflow {
				t.Fatal(result)
			}
			if tc.challenge {
				if code != 1 || result["status"] != "authentication-required" || result["reply"] != "0x0128" || result["modelHint"] != "WSM02" || result["firmware"] != nil || result["hardware"] != nil {
					t.Fatal(result)
				}
			} else if code != 0 || result["status"] != "identity" || result["reply"] != "0x0101" {
				t.Fatal(code, result)
			}
			onlyIdentityWasAsked(t, b.simBackend)
		})
	}
}
