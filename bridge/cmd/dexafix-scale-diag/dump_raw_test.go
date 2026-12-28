package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

func TestSaveRawCaptureWritesExactContainerBytes(t *testing.T) {
	cases := []struct {
		name     string
		sections [][]byte
		want     []byte
	}{
		{
			"single section",
			[][]byte{[]byte("abc")},
			[]byte("DXFDUMP1" + "\x00\x00\x00\x01" + "\x00\x00\x00\x03" + "abc"),
		},
		{
			"multiple sections",
			[][]byte{[]byte("one"), {0x00, 0xff, 0x10}},
			[]byte("DXFDUMP1" + "\x00\x00\x00\x02" + "\x00\x00\x00\x03" + "one" + "\x00\x00\x00\x03" + "\x00\xff\x10"),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "capture.bin")
			if err := saveRawCapture(path, tc.sections); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(data, tc.want) {
				t.Fatalf("raw capture = %x, want %x", data, tc.want)
			}
			if runtime.GOOS != "windows" {
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if mode := info.Mode().Perm(); mode != 0600 {
					t.Fatalf("raw capture permissions = %o, want 600", mode)
				}
			}
		})
	}
}

func TestSaveRawCaptureRefusesToOverwriteExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "capture.bin")
	if err := os.WriteFile(path, []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveRawCapture(path, [][]byte{[]byte("replacement")}); err == nil {
		t.Fatal("existing file was overwritten")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "keep me" {
		t.Fatalf("existing file changed: %q, %v", data, err)
	}
}

type rawFailWriter struct {
	calls  int
	failAt int
	buf    bytes.Buffer
}

func (w *rawFailWriter) Write(p []byte) (int, error) {
	w.calls++
	if w.calls == w.failAt {
		return 0, errors.New("private write error")
	}
	return w.buf.Write(p)
}

func TestWriteRawCapturePropagatesWriteErrorsAndBounds(t *testing.T) {
	sections := [][]byte{[]byte("abc")}
	for _, failAt := range []int{1, 2, 3} {
		w := &rawFailWriter{failAt: failAt}
		if err := writeRawCapture(w, sections); err == nil {
			t.Fatalf("write failure at call %d was ignored", failAt)
		}
	}
	if err := writeRawCapture(&bytes.Buffer{}, make([][]byte, dumpMaxSections+1)); err == nil {
		t.Fatal("oversized section count was accepted")
	}
	if err := writeRawCapture(&bytes.Buffer{}, [][]byte{make([]byte, dumpMaxBytes+1)}); err == nil {
		t.Fatal("oversized section was accepted")
	}
}

func TestAcceptedDumpRetainsRawSectionsOnlyForExplicitCapture(t *testing.T) {
	sectionA := append(recordBytes(0x0001, []byte("private-a")), bankMarker()...)
	sectionB := append(recordBytes(0x0002, []byte("private-b")), bankMarker()...)
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		if call <= 2 {
			return validProbeAndMask(call)
		}
		if call == 3 {
			payload := append(sectionHeader(len(sectionA)), chunkTLV(sectionA)...)
			payload = append(payload, sectionHeader(len(sectionB))...)
			payload = append(payload, chunkTLV(sectionB)...)
			return dumpResponse(dumpCommand, payload), nil
		}
		return dumpResponse(dumpCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
	}}
	report, err := runDump(context.Background(), fake, nil)
	if err != nil || !report.Accepted || len(report.rawSections) != 2 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if !bytes.Equal(report.rawSections[0], sectionA) || !bytes.Equal(report.rawSections[1], sectionB) {
		t.Fatalf("raw sections do not match accepted bytes")
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "private-") || strings.Contains(report.Summary(), "private-") {
		t.Fatalf("raw data leaked into report output: %s / %s", encoded, report.Summary())
	}
	sections := report.takeRawSections()
	if len(sections) != 2 || !bytes.Equal(sections[0], sectionA) || report.rawSections != nil {
		t.Fatalf("raw sections were not handed over and cleared: %d, %v", len(sections), report.rawSections)
	}
}

func TestDumpRawOutputRejectsEmptyPathBeforeScanning(t *testing.T) {
	for _, args := range [][]string{
		{"--target=prompt", "--allow-os-pairing", "--raw-output="},
		{"--target=prompt", "--allow-os-pairing", "--raw-output"},
	} {
		var out, errOut bytes.Buffer
		scanned := false
		scan := fakeRadio(func(context.Context, func(scale.Candidate)) error {
			scanned = true
			return nil
		})
		code := runDumpFlags(context.Background(), args, strings.NewReader("1\n"), &out, &errOut, scan, nil)
		if code != 2 || scanned || out.Len() != 0 || !strings.Contains(errOut.String(), "--raw-output PATH") {
			t.Fatalf("args=%v code=%d scanned=%v out=%q err=%q", args, code, scanned, out.String(), errOut.String())
		}
	}
}

func TestDumpHelpDocumentsRawCaptureAndMaskReset(t *testing.T) {
	var out, errOut bytes.Buffer
	code := runDumpFlags(context.Background(), []string{"--help"}, strings.NewReader(""), &out, &errOut, nil, nil)
	text := strings.Join(strings.Fields(out.String()), " ")
	if code != 0 || errOut.Len() != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	for _, want := range []string{
		"--raw-output PATH",
		"--reset-mask",
		"identifiers, session secrets",
		"never printed to stdout",
		"zero debug-mask reset",
		"original debug state was restored",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("help missing %q", want)
		}
	}
}

func TestDumpCLIAcceptedWritesRawFileWithoutPrintingRawBytes(t *testing.T) {
	rawA := []byte("private-raw-sentinel-A")
	rawB := []byte{0x00, 0x01, 's', 'e', 'c', 'r', 'e', 't'}
	path := filepath.Join(t.TempDir(), "private-capture.bin")
	var out, errOut bytes.Buffer
	var gotOpts dumpOptions
	scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
		found(scale.Candidate{DeviceID: "private-id", Name: "Body Scan"})
		return nil
	})
	code := runDumpFlags(context.Background(), []string{"--target=prompt", "--allow-os-pairing", "--raw-output", path}, strings.NewReader("1\n"), &out, &errOut, scan,
		func(_ context.Context, id string, _ dumpConfirmFunc, opts dumpOptions) (dumpReport, error) {
			if id != "private-id" {
				t.Fatal(id)
			}
			gotOpts = opts
			return dumpReport{
				Accepted: true, Status: "accepted", DebugState: "mask-request-sent",
				Sections: 2, SectionBytes: len(rawA) + len(rawB),
				rawSections: [][]byte{rawA, rawB},
			}, nil
		})
	if code != 0 || gotOpts.ResetMask {
		t.Fatalf("code=%d opts=%+v out=%q err=%q", code, gotOpts, out.String(), errOut.String())
	}
	want := append([]byte("DXFDUMP1"+"\x00\x00\x00\x02"+"\x00\x00\x00\x16"), rawA...)
	want = append(want, append([]byte("\x00\x00\x00\x08"), rawB...)...)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, want) {
		t.Fatalf("raw file = %x, want %x", data, want)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0600 {
			t.Fatalf("raw file permissions = %o, want 600", mode)
		}
	}
	combined := out.String() + errOut.String()
	if !strings.Contains(out.String(), "accepted") || strings.Contains(combined, "private-raw-sentinel-A") || strings.Contains(combined, "secret") || strings.Contains(combined, "private-id") {
		t.Fatalf("unexpected output: out=%q err=%q", out.String(), errOut.String())
	}
}

func TestDumpCLIRawFileCreatedOnlyForAcceptedDump(t *testing.T) {
	cases := []struct {
		name       string
		report     dumpReport
		dumpErr    error
		wantCode   int
		wantOutput string
	}{
		{
			"rejected",
			dumpReport{Status: "rejected", DebugState: "mask-request-sent", rawSections: [][]byte{[]byte("never-write")}},
			nil, 1, "rejected",
		},
		{
			"skipped",
			dumpReport{Status: "not-started", Skipped: true, DebugState: "unchanged", rawSections: [][]byte{[]byte("never-write")}},
			nil, 0, "not-started",
		},
		{
			"error after mask",
			dumpReport{Status: "rejected", MaskRequest: true, DebugState: "mask-request-sent", rawSections: [][]byte{[]byte("never-write")}},
			errors.New("private transport error"), 1, "rejected",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "capture.bin")
			var out, errOut bytes.Buffer
			scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
				found(scale.Candidate{DeviceID: "private-id"})
				return nil
			})
			code := runDumpFlags(context.Background(), []string{"--target=prompt", "--allow-os-pairing", "--raw-output", path}, strings.NewReader("1\n"), &out, &errOut, scan,
				func(context.Context, string, dumpConfirmFunc, dumpOptions) (dumpReport, error) {
					return tc.report, tc.dumpErr
				})
			if code != tc.wantCode || !strings.Contains(out.String(), tc.wantOutput) || strings.Contains(out.String()+errOut.String(), "private") {
				t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("raw file should not exist: %v", err)
			}
		})
	}
}

func TestDumpCLIRawWriteFailureIsSafeAndDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "private-existing.bin")
	if err := os.WriteFile(existing, []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "private-missing", "capture.bin")
	for _, path := range []string{existing, missing} {
		var out, errOut bytes.Buffer
		scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
			found(scale.Candidate{DeviceID: "private-id"})
			return nil
		})
		code := runDumpFlags(context.Background(), []string{"--target=prompt", "--allow-os-pairing", "--raw-output=" + path}, strings.NewReader("1\n"), &out, &errOut, scan,
			func(context.Context, string, dumpConfirmFunc, dumpOptions) (dumpReport, error) {
				return dumpReport{Accepted: true, Status: "accepted", DebugState: "mask-request-sent", rawSections: [][]byte{[]byte("replacement")}}, nil
			})
		if code != 1 || !strings.Contains(out.String(), "accepted") || !strings.Contains(errOut.String(), "Could not write raw dump capture.") || strings.Contains(out.String()+errOut.String(), "private-") {
			t.Fatalf("path=%s code=%d out=%q err=%q", path, code, out.String(), errOut.String())
		}
	}
	if data, err := os.ReadFile(existing); err != nil || string(data) != "keep me" {
		t.Fatalf("existing file changed: %q, %v", data, err)
	}
}
