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
