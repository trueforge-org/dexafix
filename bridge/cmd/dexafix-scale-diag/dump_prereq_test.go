package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

func validDumpReply() [][]byte {
	section := validSection()
	payload := append(sectionHeader(len(section)), chunkTLV(section)...)
	payload = append(payload, scale.EncodeTLV(dumpEndTLV, nil)...)
	return dumpResponse(dumpCommand, payload)
}

func TestDumpPrerequisitesMatchSkipsConfirmationAndReportsOnlyAllowlistedFields(t *testing.T) {
	confirmCalls := 0
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		switch call {
		case 1:
			return defaultProbeReply(), nil
		case 2:
			return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
		default:
			return validDumpReply(), nil
		}
	}}
	report, err := runDump(context.Background(), fake, func(dumpConfirmation) bool {
		confirmCalls++
		return true
	})
	if err != nil || !report.Accepted || confirmCalls != 0 {
		t.Fatalf("report=%+v err=%v confirm=%d", report, err, confirmCalls)
	}
	if report.Probe == nil || report.Probe.Name != "Body Smart" || report.Probe.Bootloader != 2 ||
		report.Probe.Firmware != 1311 || report.Probe.FactoryState == nil || *report.Probe.FactoryState != 1 {
		t.Fatalf("probe=%+v", report.Probe)
	}
	if report.DebugState != "mask-request-sent" || !report.MaskRequest || !report.MaskResponse {
		t.Fatalf("report=%+v", report)
	}
	combined := report.Summary()
	if strings.Contains(combined, "00112233445566aa") || strings.Contains(combined, "AA:BB") || strings.Contains(combined, "synthetic") {
		t.Fatalf("summary leaked private data: %s", combined)
	}
}

func TestDumpPrerequisitesMismatchPromptsWithSafeDetailsAndCanDecline(t *testing.T) {
	invalidFactoryPayload := append(probePayload("Body Smart", 2, 1311, nil), scale.EncodeTLV(dumpProbeFactoryStateTLV, []byte{1, 2})...)
	cases := []struct {
		name      string
		replies   [][]byte
		want      string
		wantProbe bool
	}{
		{"name mismatch", probeReply("Body Scan", 2, 1311, intPtr(1)), `probed name "Body Scan", expected "Body Smart"`, true},
		{"bootloader mismatch", probeReply("Body Smart", 3, 1311, intPtr(1)), "probed bootloader 3, expected 2", true},
		{"firmware mismatch", probeReply("Body Smart", 2, 100, intPtr(1)), "probed firmware 100, expected 1311", true},
		{"factory state absent", probeReply("Body Smart", 2, 1311, nil), "factory-state TLV 0x012c absent or invalid, expected 1", true},
		{"factory state wrong", probeReply("Body Smart", 2, 1311, intPtr(0)), "probed factory-state 0, expected 1", true},
		{"factory state bad length", dumpResponse(dumpProbeCommand, invalidFactoryPayload), "factory-state TLV 0x012c absent or invalid, expected 1", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got dumpConfirmation
			calls := 0
			fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
				if call == 1 {
					return tc.replies, nil
				}
				t.Fatalf("request %d sent after declining prerequisites", call)
				return nil, nil
			}}
			report, err := runDump(context.Background(), fake, func(c dumpConfirmation) bool {
				calls++
				got = c
				return false
			})
			if err != nil || calls != 1 || report.Status != "not-started" || !report.Skipped || report.Accepted {
				t.Fatalf("report=%+v err=%v calls=%d", report, err, calls)
			}
			if report.DebugState != "unchanged" || report.MaskRequest || len(fake.writes) != 1 {
				t.Fatalf("state=%q maskRequest=%v writes=%d", report.DebugState, report.MaskRequest, len(fake.writes))
			}
			if (got.Probe != nil) != tc.wantProbe || !strings.Contains(strings.Join(got.Details, "; "), tc.want) {
				t.Fatalf("confirmation=%+v details=%v want %q", got.Probe, got.Details, tc.want)
			}
			if strings.Contains(strings.Join(got.Details, " "), "00112233445566aa") || strings.Contains(strings.Join(got.Details, " "), "AA:BB") {
				t.Fatalf("details leaked private fields: %v", got.Details)
			}
			if report.Summary() == "" || !strings.Contains(report.Summary(), "not-started") || !strings.Contains(report.Summary(), "debug-state=unchanged") {
				t.Fatalf("summary=%q", report.Summary())
			}
		})
	}
}

func TestDumpPrerequisitesMismatchAcceptedContinuesToMask(t *testing.T) {
	var got dumpConfirmation
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		switch call {
		case 1:
			return probeReply("Body Scan", 2, 1311, intPtr(1)), nil
		case 2:
			return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
		default:
			return validDumpReply(), nil
		}
	}}
	report, err := runDump(context.Background(), fake, func(c dumpConfirmation) bool {
		got = c
		return true
	})
	if err != nil || !report.Accepted || report.Skipped || report.DebugState != "mask-request-sent" || !report.MaskRequest {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if len(fake.writes) != 3 || len(got.Details) == 0 || len(report.PrerequisiteProblems) == 0 {
		t.Fatalf("writes=%d confirmation=%+v report=%+v", len(fake.writes), got, report)
	}
}

func TestDumpProbeFailurePromptsWithSafeDetails(t *testing.T) {
	probeError := append([]byte{0x01, 0x01}, []byte{0xff, 0xff, 0xff, 0xfb}...)
	cases := []struct {
		name  string
		reply func() ([][]byte, error)
		want  string
	}{
		{"timeout", func() ([][]byte, error) { return nil, context.DeadlineExceeded }, "identity probe timed out"},
		{"transport error", func() ([][]byte, error) { return nil, errors.New("private address") }, "identity probe failed"},
		{"connection closed", func() ([][]byte, error) { return nil, errDumpConnectionClosed }, "connection closed during identity probe"},
		{"malformed frame", func() ([][]byte, error) { return [][]byte{{1, 2}}, nil }, "malformed WPP frame"},
		{"missing reply", func() ([][]byte, error) { return nil, nil }, "identity probe reply missing"},
		{"duplicate reply", func() ([][]byte, error) {
			return append(defaultProbeReply(), defaultProbeReply()...), nil
		}, "duplicate identity probe reply"},
		{"scale error frame", func() ([][]byte, error) {
			return dumpResponse(dumpErrorCommand, scale.EncodeTLV(dumpErrorTLV, probeError)), nil
		}, "scale rejected command 0x0101 (code -5)"},
		{"malformed probe payload", func() ([][]byte, error) {
			return dumpResponse(dumpProbeCommand, []byte{0, 1, 0, 9}), nil
		}, "malformed identity probe reply"},
		{"malformed error frame", func() ([][]byte, error) {
			return dumpResponse(dumpErrorCommand, scale.EncodeTLV(dumpErrorTLV, []byte{1})), nil
		}, "malformed WPP error frame"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var details []string
			calls := 0
			fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
				if call == 1 {
					return tc.reply()
				}
				t.Fatalf("request %d sent after probe problem", call)
				return nil, nil
			}}
			report, err := runDump(context.Background(), fake, func(c dumpConfirmation) bool {
				calls++
				details = append([]string(nil), c.Details...)
				return false
			})
			if err != nil || calls != 1 || !report.Skipped || report.Status != "not-started" || report.DebugState != "unchanged" {
				t.Fatalf("report=%+v err=%v calls=%d", report, err, calls)
			}
			if !strings.Contains(strings.Join(details, "; "), tc.want) {
				t.Fatalf("details=%v want %q", details, tc.want)
			}
			if strings.Contains(strings.Join(details, " "), "private") {
				t.Fatalf("prompt leaked transport detail: %v", details)
			}
			if len(fake.writes) != 1 || report.MaskRequest {
				t.Fatalf("writes=%d report=%+v", len(fake.writes), report)
			}
		})
	}
}

func TestDumpProbeFailureConfirmedContinuesToMask(t *testing.T) {
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		switch call {
		case 1:
			return nil, context.DeadlineExceeded
		case 2:
			return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
		default:
			return validDumpReply(), nil
		}
	}}
	report, err := runDump(context.Background(), fake, func(dumpConfirmation) bool { return true })
	if err != nil || !report.Accepted || report.DebugState != "mask-request-sent" || report.Probe != nil {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

func TestDumpProbeTimeoutUsesSeparateShortDeadline(t *testing.T) {
	sawProbeDeadline := false
	var probeRemaining time.Duration
	transport := &funcDumpTransport{roundTrip: func(ctx context.Context, _ []byte) ([][]byte, error) {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatal("probe has no deadline")
		}
		probeRemaining = time.Until(deadline)
		sawProbeDeadline = true
		return nil, context.DeadlineExceeded
	}}
	report, err := runDump(context.Background(), transport, func(dumpConfirmation) bool { return false })
	if err != nil || !report.Skipped {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if !sawProbeDeadline || probeRemaining <= 0 || probeRemaining > dumpProbeTimeout+time.Second {
		t.Fatalf("probe remaining=%v", probeRemaining)
	}
	if dumpProbeTimeout >= dumpDeadline {
		t.Fatalf("probe timeout %v is not shorter than dump deadline %v", dumpProbeTimeout, dumpDeadline)
	}
}

type funcDumpTransport struct {
	roundTrip func(context.Context, []byte) ([][]byte, error)
}

func (f *funcDumpTransport) RoundTrip(ctx context.Context, packet []byte) ([][]byte, error) {
	return f.roundTrip(ctx, packet)
}

func TestDumpProbeParentCancellationReturnsErrorWithoutPrompt(t *testing.T) {
	t.Run("already canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		fake := &dumpFakeScale{}
		confirmCalls := 0
		report, err := runDump(ctx, fake, func(dumpConfirmation) bool {
			confirmCalls++
			return true
		})
		if !errors.Is(err, context.Canceled) || confirmCalls != 0 || len(fake.writes) != 0 || report.DebugState != "unchanged" {
			t.Fatalf("report=%+v err=%v confirm=%d writes=%d", report, err, confirmCalls, len(fake.writes))
		}
	})
	t.Run("canceled during probe", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
			cancel()
			return nil, context.Canceled
		}}
		confirmCalls := 0
		report, err := runDump(ctx, fake, func(dumpConfirmation) bool {
			confirmCalls++
			return true
		})
		if !errors.Is(err, context.Canceled) || confirmCalls != 0 || report.DebugState != "unchanged" {
			t.Fatalf("report=%+v err=%v confirm=%d", report, err, confirmCalls)
		}
	})
}

func TestDumpConfirmThinkTimeDoesNotConsumeDumpDeadline(t *testing.T) {
	var confirmReturned time.Time
	fake := &dumpFakeScale{onRoundTrip: func(call int, packet []byte) ([][]byte, error) {
		switch call {
		case 1:
			return probeReply("Body Scan", 2, 1311, intPtr(1)), nil
		case 2:
			return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
		default:
			return validDumpReply(), nil
		}
	}}
	report, err := runDump(context.Background(), fake, func(dumpConfirmation) bool {
		time.Sleep(200 * time.Millisecond)
		confirmReturned = time.Now()
		return true
	})
	if err != nil || !report.Accepted {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if len(fake.contexts) < 2 {
		t.Fatalf("writes=%d", len(fake.writes))
	}
	maskDeadline, ok := fake.contexts[1].Deadline()
	if !ok {
		t.Fatal("mask request had no dump deadline")
	}
	if maskDeadline.Sub(confirmReturned) < dumpDeadline-100*time.Millisecond {
		t.Fatalf("mask deadline %v after confirm, want about %v", maskDeadline.Sub(confirmReturned), dumpDeadline)
	}
}

func TestParseProbeIdentityRejectsMalformedValuesSafely(t *testing.T) {
	valueTLVs, err := (scale.Frame{Command: dumpProbeCommand, Payload: probePayload("Body Smart", 2, 1311, intPtr(1))}).TLVs()
	if err != nil {
		t.Fatal(err)
	}
	valid := valueTLVs[0].Value
	badUTF8 := append([]byte(nil), valid...)
	badUTF8[5] = 0xff
	truncatedString := append([]byte(nil), valid[:5]...)
	truncatedString[4] = 200
	for name, value := range map[string][]byte{
		"too short":        valid[:3],
		"truncated string": truncatedString,
		"invalid utf8":     badUTF8,
		"trailing data":    append(append([]byte(nil), valid...), 0),
		"truncated number": valid[:len(valid)-1],
	} {
		t.Run(name, func(t *testing.T) {
			outcome := parseDumpProbeReplies(dumpResponse(dumpProbeCommand, scale.EncodeTLV(dumpProbeIdentityTLV, value)))
			if outcome.HasInfo || len(outcome.Problems) != 1 || outcome.Problems[0] != "malformed identity probe reply" {
				t.Fatalf("outcome=%+v", outcome)
			}
		})
	}
}

func TestParseProbeRejectsMalformedOrDuplicateTLVs(t *testing.T) {
	valueTLVs, err := (scale.Frame{Command: dumpProbeCommand, Payload: probePayload("Body Smart", 2, 1311, intPtr(1))}).TLVs()
	if err != nil {
		t.Fatal(err)
	}
	value := valueTLVs[0].Value
	payload := append(scale.EncodeTLV(dumpProbeIdentityTLV, value), scale.EncodeTLV(dumpProbeIdentityTLV, value)...)
	outcome := parseDumpProbeReplies(dumpResponse(dumpProbeCommand, payload))
	if outcome.HasInfo || len(outcome.Problems) == 0 || outcome.Problems[0] != "malformed identity probe reply" {
		t.Fatalf("duplicate identity outcome=%+v", outcome)
	}
	payload = append(scale.EncodeTLV(dumpProbeIdentityTLV, value),
		scale.EncodeTLV(dumpProbeFactoryStateTLV, []byte{1})...)
	payload = append(payload, scale.EncodeTLV(dumpProbeFactoryStateTLV, []byte{1})...)
	outcome = parseDumpProbeReplies(dumpResponse(dumpProbeCommand, payload))
	if !outcome.HasInfo || outcome.Info.FactoryState != nil {
		t.Fatalf("duplicate factory outcome=%+v", outcome)
	}
	if problems := checkDumpPrerequisites(outcome.Info); len(problems) != 1 || !strings.Contains(problems[0], "factory-state") {
		t.Fatalf("problems=%v", problems)
	}
}

func TestProbeNameDisplayIsBoundedAndSafe(t *testing.T) {
	if got := probeNameDisplay("Body Smart"); got != `"Body Smart"` {
		t.Fatalf("display=%q", got)
	}
	long := strings.Repeat("A", 200)
	got := probeNameDisplay(long)
	if len(got) > 70 || !strings.HasSuffix(got, "...") {
		t.Fatalf("long display=%q", got)
	}
	if got := probeNameDisplay(strings.Repeat("é", 40)); !strings.HasSuffix(got, "...") || strings.Contains(got, "\ufffd") {
		t.Fatalf("unicode display=%q", got)
	}
	if got := probeNameDisplay("a" + strings.Repeat("é", 40)); !strings.HasSuffix(got, "...") || strings.Contains(got, "\ufffd") {
		t.Fatalf("split unicode display=%q", got)
	}
}
