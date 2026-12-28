package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

func resetFrame() []byte {
	// WPP frame: version 1, command 0x0117, payload length 8, TLV 0x011e
	// length 4, value 0.
	return []byte{0x01, 0x01, 0x17, 0x00, 0x08, 0x01, 0x1e, 0x00, 0x04, 0x00, 0x00, 0x00, 0x00}
}

func maskSetFrame() []byte {
	return appendFrame(nil, dumpDebugMaskCommand, scale.EncodeTLV(dumpDebugMaskTLV, []byte{0, 0, 0, 1}))
}

func TestDumpResetMaskSendsZeroFrameAndAcknowledgesOnSameConnection(t *testing.T) {
	fake := &dumpFakeScale{}
	fake.onRoundTrip = func(call int, packet []byte) ([][]byte, error) {
		switch call {
		case 1:
			return defaultProbeReply(), nil
		case 2:
			if !bytes.Equal(packet, maskSetFrame()) {
				t.Fatalf("mask request = %x, want %x", packet, maskSetFrame())
			}
			return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
		case 3:
			if !bytes.Equal(packet, dumpRequestFrame()) {
				t.Fatalf("dump request = %x, want %x", packet, dumpRequestFrame())
			}
			return validDumpReply(), nil
		case 4:
			if !bytes.Equal(packet, resetFrame()) {
				t.Fatalf("reset request = %x, want %x", packet, resetFrame())
			}
			return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
		default:
			t.Fatalf("unexpected request %d", call)
			return nil, nil
		}
	}
	report, err := runDumpWithOptions(context.Background(), fake, nil, dumpOptions{ResetMask: true})
	if err != nil || !report.Accepted {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if !report.MaskResetRequested || !report.MaskReset || report.ResetProblem != "" {
		t.Fatalf("report=%+v", report)
	}
	if report.DebugState != "mask-reset" || report.DebugStateHint != "zero-mask acknowledged; original debug state not verified" {
		t.Fatalf("debug state=%q hint=%q", report.DebugState, report.DebugStateHint)
	}
	if len(fake.writes) != 4 {
		t.Fatalf("writes=%d", len(fake.writes))
	}
	if !strings.Contains(report.Summary(), "reset: zero-mask acknowledged (original debug state not verified)") || strings.Contains(strings.ToLower(report.Summary()), "restored") {
		t.Fatalf("summary=%q", report.Summary())
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"maskResetRequested":true`) || !strings.Contains(string(encoded), `"maskReset":true`) {
		t.Fatalf("report json=%s", encoded)
	}
}

func TestDumpResetMaskReportsSafeFailures(t *testing.T) {
	errorPayload := append([]byte{0x01, 0x17}, []byte{0xff, 0xff, 0xff, 0xff}...)
	cases := []struct {
		name        string
		reply       [][]byte
		err         error
		wantProblem string
	}{
		{"error frame", dumpResponse(dumpErrorCommand, scale.EncodeTLV(dumpErrorTLV, errorPayload)), nil, "scale rejected command 0x0117 (code -1)"},
		{"malformed error frame", dumpResponse(dumpErrorCommand, scale.EncodeTLV(dumpErrorTLV, []byte{1})), nil, "malformed WPP error frame"},
		{"malformed frame", [][]byte{{1, 2}}, nil, "malformed WPP frame"},
		{"missing ack", nil, nil, "missing debug mask reset acknowledgement"},
		{"other command only", dumpResponse(dumpCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil, "missing debug mask reset acknowledgement"},
		{"timeout", nil, context.DeadlineExceeded, "debug mask reset timed out"},
		{"connection closed", nil, errDumpConnectionClosed, "connection closed during debug mask reset"},
		{"transport failure", nil, errors.New("private transport detail"), "debug mask reset failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &dumpFakeScale{}
			fake.onRoundTrip = func(call int, packet []byte) ([][]byte, error) {
				switch call {
				case 1:
					return defaultProbeReply(), nil
				case 2:
					return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
				case 3:
					return validDumpReply(), nil
				case 4:
					if !bytes.Equal(packet, resetFrame()) {
						t.Fatalf("reset request = %x, want %x", packet, resetFrame())
					}
					return tc.reply, tc.err
				default:
					t.Fatalf("unexpected request %d", call)
					return nil, nil
				}
			}
			report, err := runDumpWithOptions(context.Background(), fake, nil, dumpOptions{ResetMask: true})
			if err != nil || !report.Accepted {
				t.Fatalf("report=%+v err=%v", report, err)
			}
			if !report.MaskResetRequested || report.MaskReset || report.ResetProblem != tc.wantProblem {
				t.Fatalf("report=%+v", report)
			}
			if report.DebugState != "mask-request-sent" || report.DebugStateHint != "DBLIB 0x5B may remain at 1; zero-mask reset not acknowledged" {
				t.Fatalf("debug state=%q hint=%q", report.DebugState, report.DebugStateHint)
			}
			summary := report.Summary()
			if !strings.Contains(summary, "reset: zero-mask not acknowledged: "+tc.wantProblem) || strings.Contains(summary, "private") {
				t.Fatalf("summary=%q", summary)
			}
		})
	}
}

func TestDumpResetMaskRunsAfterDumpFailureWithFreshTimeout(t *testing.T) {
	t.Run("dump deadline exceeded", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		resetChecked := false
		fake := &dumpFakeScale{}
		fake.onRoundTrip = func(call int, packet []byte) ([][]byte, error) {
			switch call {
			case 1:
				return defaultProbeReply(), nil
			case 2:
				return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
			case 3:
				<-ctx.Done()
				return nil, ctx.Err()
			case 4:
				resetChecked = true
				checkActiveResetContext(t, fake, packet)
				return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
			default:
				t.Fatalf("unexpected request %d", call)
				return nil, nil
			}
		}
		report, err := runDumpWithOptions(ctx, fake, nil, dumpOptions{ResetMask: true})
		if !errors.Is(err, context.DeadlineExceeded) || !resetChecked {
			t.Fatalf("report=%+v err=%v resetChecked=%v", report, err, resetChecked)
		}
		if report.Accepted || !report.MaskRequest || !report.MaskResetRequested || !report.MaskReset || report.DebugState != "mask-reset" {
			t.Fatalf("report=%+v", report)
		}
		if !strings.Contains(report.Summary(), "reset: zero-mask acknowledged") {
			t.Fatalf("summary=%q", report.Summary())
		}
	})
	t.Run("parent canceled during dump", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		resetChecked := false
		fake := &dumpFakeScale{}
		fake.onRoundTrip = func(call int, packet []byte) ([][]byte, error) {
			switch call {
			case 1:
				return defaultProbeReply(), nil
			case 2:
				return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
			case 3:
				cancel()
				return nil, context.Canceled
			case 4:
				resetChecked = true
				checkActiveResetContext(t, fake, packet)
				return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
			default:
				t.Fatalf("unexpected request %d", call)
				return nil, nil
			}
		}
		report, err := runDumpWithOptions(ctx, fake, nil, dumpOptions{ResetMask: true})
		if !errors.Is(err, context.Canceled) || !resetChecked || !report.MaskReset {
			t.Fatalf("report=%+v err=%v resetChecked=%v", report, err, resetChecked)
		}
	})
	t.Run("dump rejected by error frame", func(t *testing.T) {
		errorPayload := append([]byte{0x01, 0x18}, []byte{0xff, 0xff, 0xff, 0xfd}...)
		resetCalled := false
		fake := &dumpFakeScale{}
		fake.onRoundTrip = func(call int, packet []byte) ([][]byte, error) {
			switch call {
			case 1:
				return defaultProbeReply(), nil
			case 2:
				return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
			case 3:
				return dumpResponse(dumpErrorCommand, scale.EncodeTLV(dumpErrorTLV, errorPayload)), nil
			case 4:
				resetCalled = true
				if !bytes.Equal(packet, resetFrame()) {
					t.Fatalf("reset request = %x, want %x", packet, resetFrame())
				}
				return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
			default:
				t.Fatalf("unexpected request %d", call)
				return nil, nil
			}
		}
		report, err := runDumpWithOptions(context.Background(), fake, nil, dumpOptions{ResetMask: true})
		if err != nil || report.Accepted || !resetCalled || !report.MaskResetRequested || !report.MaskReset {
			t.Fatalf("report=%+v err=%v resetCalled=%v", report, err, resetCalled)
		}
		if !contains(report.Problems, "scale rejected command 0x0118 (code -3)") || report.DebugState != "mask-reset" {
			t.Fatalf("report=%+v", report)
		}
	})
	t.Run("mask rejected by error frame", func(t *testing.T) {
		errorPayload := append([]byte{0x01, 0x17}, []byte{0xff, 0xff, 0xff, 0xff}...)
		resetCalled := false
		fake := &dumpFakeScale{}
		fake.onRoundTrip = func(call int, packet []byte) ([][]byte, error) {
			switch call {
			case 1:
				return defaultProbeReply(), nil
			case 2:
				return dumpResponse(dumpErrorCommand, scale.EncodeTLV(dumpErrorTLV, errorPayload)), nil
			case 3:
				resetCalled = true
				if !bytes.Equal(packet, resetFrame()) {
					t.Fatalf("reset request = %x, want %x", packet, resetFrame())
				}
				return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
			default:
				t.Fatalf("unexpected request %d", call)
				return nil, nil
			}
		}
		report, err := runDumpWithOptions(context.Background(), fake, nil, dumpOptions{ResetMask: true})
		if err != nil || report.Accepted || !resetCalled || !report.MaskRequest || !report.MaskResetRequested || !report.MaskReset {
			t.Fatalf("report=%+v err=%v resetCalled=%v", report, err, resetCalled)
		}
	})
}

func checkActiveResetContext(t *testing.T, fake *dumpFakeScale, packet []byte) {
	t.Helper()
	resetCtx := fake.contexts[len(fake.contexts)-1]
	if resetCtx.Err() != nil {
		t.Fatalf("reset context already done: %v", resetCtx.Err())
	}
	deadline, ok := resetCtx.Deadline()
	if !ok {
		t.Fatal("reset has no fresh deadline")
	}
	remaining := time.Until(deadline)
	if remaining <= dumpResetTimeout-2*time.Second || remaining > dumpResetTimeout+time.Second {
		t.Fatalf("reset remaining=%v, want about %v", remaining, dumpResetTimeout)
	}
	if !bytes.Equal(packet, resetFrame()) {
		t.Fatalf("reset request = %x, want %x", packet, resetFrame())
	}
}

func TestDumpResetMaskNotSentWhenDumpSkippedBeforeMask(t *testing.T) {
	fake := &dumpFakeScale{}
	fake.onRoundTrip = func(call int, packet []byte) ([][]byte, error) {
		if call != 1 || !bytes.Equal(packet, probeRequestFrame()) {
			t.Fatalf("unexpected request %d %x", call, packet)
		}
		return probeReply("Body Scan", 2, 1311, intPtr(1)), nil
	}
	report, err := runDumpWithOptions(context.Background(), fake, func(dumpConfirmation) bool { return false }, dumpOptions{ResetMask: true})
	if err != nil || !report.Skipped || report.MaskRequest || report.MaskResetRequested || report.MaskReset || report.ResetProblem != "" {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if len(fake.writes) != 1 || report.DebugState != "unchanged" {
		t.Fatalf("writes=%d report=%+v", len(fake.writes), report)
	}
	if strings.Contains(report.Summary(), "reset:") {
		t.Fatalf("summary=%q", report.Summary())
	}
}

func TestDumpReportSummaryShowsResetStatus(t *testing.T) {
	cases := []struct {
		name    string
		report  dumpReport
		want    string
		notWant string
	}{
		{"acknowledged", dumpReport{Status: "accepted", Accepted: true, MaskResetRequested: true, MaskReset: true}, "reset: zero-mask acknowledged (original debug state not verified)", "restored"},
		{"failed with problem", dumpReport{Status: "accepted", Accepted: true, MaskResetRequested: true, ResetProblem: "missing debug mask reset acknowledgement"}, "reset: zero-mask not acknowledged: missing debug mask reset acknowledgement", ""},
		{"failed without problem", dumpReport{Status: "accepted", Accepted: true, MaskResetRequested: true}, "reset: zero-mask not acknowledged", ""},
		{"not requested", dumpReport{Status: "accepted", Accepted: true}, "", "reset:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			summary := tc.report.Summary()
			if tc.want != "" && !strings.Contains(summary, tc.want) {
				t.Fatalf("summary=%q missing %q", summary, tc.want)
			}
			if tc.notWant != "" && strings.Contains(strings.ToLower(summary), tc.notWant) {
				t.Fatalf("summary=%q contains %q", summary, tc.notWant)
			}
		})
	}
}

func TestDumpCLIResetMaskExitCodesAndSafeMessages(t *testing.T) {
	cases := []struct {
		name      string
		report    dumpReport
		dumpErr   error
		wantCode  int
		wantOut   []string
		wantErr   []string
		notOutErr []string
	}{
		{
			"acknowledged",
			dumpReport{Status: "accepted", Accepted: true, MaskRequest: true, MaskResetRequested: true, MaskReset: true, DebugState: "mask-reset"},
			nil, 0,
			[]string{"accepted", "reset: zero-mask acknowledged"},
			nil,
			[]string{"Debug mask reset was not acknowledged."},
		},
		{
			"not acknowledged after accepted dump",
			dumpReport{Status: "accepted", Accepted: true, MaskRequest: true, MaskResetRequested: true, ResetProblem: "missing debug mask reset acknowledgement", DebugState: "mask-request-sent", rawSections: [][]byte{[]byte("private-raw-sentinel")}},
			nil, 1,
			[]string{"accepted", "reset: zero-mask not acknowledged: missing debug mask reset acknowledgement"},
			[]string{"Debug mask reset was not acknowledged."},
			[]string{"private-raw-sentinel"},
		},
		{
			"not acknowledged after rejected dump",
			dumpReport{Status: "rejected", MaskRequest: true, MaskResetRequested: true, ResetProblem: "scale rejected command 0x0117 (code -1)", DebugState: "mask-request-sent"},
			nil, 1,
			[]string{"rejected", "reset: zero-mask not acknowledged"},
			[]string{"Debug mask reset was not acknowledged."},
			nil,
		},
		{
			"dump error after mask sent",
			dumpReport{Status: "rejected", MaskRequest: true, MaskResetRequested: true, ResetProblem: "connection closed during debug mask reset", DebugState: "mask-request-sent"},
			errors.New("private transport detail"), 1,
			[]string{"Dump rejected:", "reset: zero-mask not acknowledged: connection closed during debug mask reset"},
			[]string{"Bluetooth dump failed.", "Debug mask reset was not acknowledged."},
			[]string{"private transport detail"},
		},
		{
			"skipped before mask with reset flag",
			dumpReport{Status: "not-started", Skipped: true, DebugState: "unchanged"},
			nil, 0,
			[]string{"not-started"},
			nil,
			[]string{"reset:", "Debug mask reset was not acknowledged."},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			gotOpts := false
			scan := fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
				found(scale.Candidate{DeviceID: "private-id", Name: "Body Scan"})
				return nil
			})
			code := runDumpFlags(context.Background(), []string{"--target=prompt", "--allow-os-pairing", "--reset-mask"}, strings.NewReader("1\n"), &out, &errOut, scan,
				func(_ context.Context, id string, _ dumpConfirmFunc, opts dumpOptions) (dumpReport, error) {
					if id != "private-id" {
						t.Fatal(id)
					}
					gotOpts = opts.ResetMask
					return tc.report, tc.dumpErr
				})
			combined := out.String() + errOut.String()
			if code != tc.wantCode || !gotOpts || strings.Contains(combined, "private-id") {
				t.Fatalf("code=%d gotOpts=%v out=%q err=%q", code, gotOpts, out.String(), errOut.String())
			}
			for _, want := range tc.wantOut {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("stdout=%q missing %q", out.String(), want)
				}
			}
			for _, want := range tc.wantErr {
				if !strings.Contains(errOut.String(), want) {
					t.Fatalf("stderr=%q missing %q", errOut.String(), want)
				}
			}
			for _, notWant := range tc.notOutErr {
				if strings.Contains(combined, notWant) {
					t.Fatalf("output=%q contains %q", combined, notWant)
				}
			}
		})
	}
}

func TestBackendDumpAdapterWithResetMask(t *testing.T) {
	b := &simBackend{}
	adapter := newBackendDump(b)
	adapter.setTarget("sim-id")
	report, err := adapter.runWithOptions(context.Background(), nil, dumpOptions{ResetMask: true})
	if err != nil || !report.Accepted {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if !report.MaskResetRequested || !report.MaskReset || report.ResetProblem != "" {
		t.Fatalf("report=%+v", report)
	}
	if report.DebugState != "mask-reset" || report.DebugStateHint != "zero-mask acknowledged; original debug state not verified" {
		t.Fatalf("debug state=%q hint=%q", report.DebugState, report.DebugStateHint)
	}
	commands := b.link.writtenCommands()
	want := []uint16{dumpProbeCommand, dumpDebugMaskCommand, dumpCommand, dumpDebugMaskCommand}
	if len(commands) != len(want) {
		t.Fatalf("commands=%x want %x", commands, want)
	}
	for i := range want {
		if commands[i] != want[i] {
			t.Fatalf("commands=%x want %x", commands, want)
		}
	}
	if !b.link.isClosed() {
		t.Fatal("link was not closed")
	}
	if !strings.Contains(report.Summary(), "reset: zero-mask acknowledged") {
		t.Fatalf("summary=%q", report.Summary())
	}
	t.Run("skipped probe mismatch sends no reset", func(t *testing.T) {
		b := &simBackend{probeReply: func() [][]byte { return probeReply("Body Scan", 2, 1311, intPtr(1)) }}
		adapter := newBackendDump(b)
		adapter.setTarget("sim-id")
		report, err := adapter.runWithOptions(context.Background(), func(dumpConfirmation) bool { return false }, dumpOptions{ResetMask: true})
		if err != nil || !report.Skipped || report.MaskResetRequested || report.MaskReset {
			t.Fatalf("report=%+v err=%v", report, err)
		}
		commands := b.link.writtenCommands()
		if len(commands) != 1 || commands[0] != dumpProbeCommand {
			t.Fatalf("commands=%x", commands)
		}
	})
}
