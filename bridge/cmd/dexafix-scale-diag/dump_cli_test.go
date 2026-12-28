package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

func TestDumpCLIRequiresTransport(t *testing.T) {
	var out, errOut bytes.Buffer
	code := runDumpFlags(context.Background(), []string{"--target=prompt", "--allow-os-pairing"}, strings.NewReader("1\n"), &out, &errOut, fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
		found(scale.Candidate{DeviceID: "id"})
		return nil
	}), nil)
	if code != 1 || !strings.Contains(errOut.String(), "dump transport unavailable") {
		t.Fatalf("unexpected code %d err=%q", code, errOut.String())
	}
}

func TestDumpCLIRejectsMissingConsent(t *testing.T) {
	var out, errOut bytes.Buffer
	code := runDumpFlags(context.Background(), []string{"--target=prompt"}, strings.NewReader("1\n"), &out, &errOut, nil, nil)
	if code != 2 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}

func TestDumpFlagsPromptInvokesInjectedDumpAndNeverPrintsRawData(t *testing.T) {
	scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
		found(scale.Candidate{DeviceID: "private-id", Name: "Body Scan"})
		return nil
	})
	var out, errOut bytes.Buffer
	code := runDumpFlags(context.Background(), []string{"--target=prompt", "--allow-os-pairing"}, strings.NewReader("1\n"), &out, &errOut, scan, func(_ context.Context, id string, _ dumpConfirmFunc, _ dumpOptions) (dumpReport, error) {
		if id != "private-id" {
			t.Fatal(id)
		}
		return dumpReport{Accepted: true, Status: "accepted", DebugState: "mask-request-sent", DebugStateHint: "DBLIB 0x5B may remain at 1; no rollback sent", Sections: 1, SectionBytes: 8, Chunks: 1}, nil
	})
	if code != 0 || strings.Contains(out.String(), "private") || strings.Contains(errOut.String(), "private") || !strings.Contains(out.String(), "memory only") || !strings.Contains(out.String(), "mask-request-sent") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}

func TestDumpCLIPromptUsesSameInputAfterSelectionAndSkipsWithExitZero(t *testing.T) {
	for _, tc := range []struct {
		name       string
		input      string
		wantAccept bool
		wantStatus string
		wantCode   int
	}{
		{"accept y", "1\ny\n", true, "accepted", 0},
		{"accept yes", "1\nyes\n", true, "accepted", 0},
		{"decline n", "1\nn\n", false, "not-started", 0},
		{"decline default blank", "1\n\n", false, "not-started", 0},
		{"decline EOF", "1\n", false, "not-started", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
				found(scale.Candidate{DeviceID: "private-id", Name: "Body Scan"})
				return nil
			})
			var out, errOut bytes.Buffer
			confirmedCalled := false
			code := runDumpFlags(context.Background(), []string{"--target=prompt", "--allow-os-pairing"}, strings.NewReader(tc.input), &out, &errOut, scan,
				func(_ context.Context, id string, confirm dumpConfirmFunc, _ dumpOptions) (dumpReport, error) {
					confirmedCalled = true
					if id != "private-id" {
						t.Fatal(id)
					}
					accepted := confirm(dumpConfirmation{
						Probe:   &dumpProbeInfo{Name: "Body Scan", Bootloader: 2, Firmware: 1311, FactoryState: intPtr(1)},
						Details: []string{`probed name "Body Scan", expected "Body Smart"`},
					})
					if accepted != tc.wantAccept {
						t.Fatalf("accepted=%v want %v", accepted, tc.wantAccept)
					}
					if accepted {
						return dumpReport{Accepted: true, Status: "accepted", DebugState: "mask-request-sent"}, nil
					}
					return dumpReport{Status: "not-started", Skipped: true, DebugState: "unchanged"}, nil
				})
			if code != tc.wantCode || !confirmedCalled {
				t.Fatalf("code=%d confirmed=%v out=%q err=%q", code, confirmedCalled, out.String(), errOut.String())
			}
			if !strings.Contains(out.String(), tc.wantStatus) {
				t.Fatalf("stdout=%q want status %q", out.String(), tc.wantStatus)
			}
			for _, want := range []string{"Expected: name \"Body Smart\", bootloader 2, firmware 1311, factory-state 1.", `probed name "Body Scan", expected "Body Smart"`, "Continue anyway? [y/N]"} {
				if !strings.Contains(errOut.String(), want) {
					t.Fatalf("stderr=%q missing %q", errOut.String(), want)
				}
			}
			if strings.Contains(out.String()+errOut.String(), "private-id") {
				t.Fatalf("identifier leaked: %q / %q", out.String(), errOut.String())
			}
		})
	}
}

func TestDumpCLISkipReportExitsZeroWithoutPromptWhenDumpSaysSkipped(t *testing.T) {
	scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
		found(scale.Candidate{DeviceID: "id"})
		return nil
	})
	var out, errOut bytes.Buffer
	code := runDumpFlags(context.Background(), []string{"--target=prompt", "--allow-os-pairing"}, strings.NewReader("1\n"), &out, &errOut, scan,
		func(_ context.Context, _ string, _ dumpConfirmFunc, _ dumpOptions) (dumpReport, error) {
			return dumpReport{Status: "not-started", Skipped: true, DebugState: "unchanged"}, nil
		})
	if code != 0 || !strings.Contains(out.String(), "not-started") || strings.Contains(errOut.String(), "Continue anyway") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}

func TestCandidateNumberDoesNotOverreadFollowingPromptLine(t *testing.T) {
	in := strings.NewReader("1\nn\n")
	choice, err := candidateNumber(context.Background(), in)
	if err != nil || choice != 1 {
		t.Fatalf("choice=%d err=%v", choice, err)
	}
	line, err := readPromptLine(context.Background(), in, 16)
	if err != nil || line != "n" {
		t.Fatalf("line=%q err=%v", line, err)
	}
}

type blockingReader struct {
	unblock chan struct{}
}

func (r blockingReader) Read([]byte) (int, error) {
	<-r.unblock
	return 0, io.EOF
}

func TestReadPromptLineRejectsLongLinesAndHonorsCancel(t *testing.T) {
	if _, err := candidateNumber(context.Background(), strings.NewReader(strings.Repeat("1", 20))); err == nil {
		t.Fatal("overlong line was accepted")
	}
	if _, err := readPromptLine(context.Background(), nil, 16); err == nil {
		t.Fatal("nil input was accepted")
	}
	reader := blockingReader{unblock: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := readPromptLine(ctx, reader, 16)
	close(reader.unblock)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
	if _, err := readPromptLine(context.Background(), strings.NewReader("abc\ndef\n"), 16); err != nil {
		t.Fatal(err)
	}
	// A reader error other than EOF is returned without detail.
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Hour)
	defer cancel2()
	if _, err := readPromptLine(ctx2, errorReader{}, 16); err == nil {
		t.Fatal("read error was accepted")
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("private read error") }
