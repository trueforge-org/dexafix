package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

func TestMatchDumpProfileRequiresExactIdentityFields(t *testing.T) {
	cases := []struct {
		name string
		info dumpProbeInfo
		want string
	}{
		{"WBS13 exact", dumpProbeInfo{Name: "Body Smart", Bootloader: 2, Firmware: 1311, FactoryState: intPtr(0)}, "WBS13"},
		{"WBS08 exact", dumpProbeInfo{Name: "Body Scan", Bootloader: 12, Firmware: 3201}, "WBS08"},
		{"WBS08 wrong bootloader", dumpProbeInfo{Name: "Body Scan", Bootloader: 2, Firmware: 3201}, ""},
		{"WBS08 wrong firmware", dumpProbeInfo{Name: "Body Scan", Bootloader: 12, Firmware: 1311}, ""},
		{"WBS13 wrong name", dumpProbeInfo{Name: "Body Scan", Bootloader: 2, Firmware: 1311}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			profile, matched := matchDumpProfile(tc.info)
			if (tc.want != "") != matched || (matched && profile.Key != tc.want) {
				t.Fatalf("profile=%+v matched=%v want %q", profile, matched, tc.want)
			}
		})
	}
}

func TestDumpWBS08ProfileAutoAcceptsWithoutPromptRegardlessOfFactoryState(t *testing.T) {
	cases := []struct {
		name    string
		factory *int
	}{
		{"factory state 0", intPtr(0)},
		{"factory state other", intPtr(7)},
		{"factory state absent", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			confirmCalls := 0
			fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
				switch call {
				case 1:
					return probeReply("Body Scan", 12, 3201, tc.factory), nil
				case 2:
					return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
				default:
					return validDumpReply(), nil
				}
			}}
			report, err := runDump(context.Background(), fake, func(dumpConfirmation) bool {
				confirmCalls++
				return false
			})
			if err != nil || !report.Accepted || report.Skipped || confirmCalls != 0 {
				t.Fatalf("report=%+v err=%v confirm=%d", report, err, confirmCalls)
			}
			if report.Profile != "WBS08" || len(fake.writes) != 3 || !report.MaskRequest {
				t.Fatalf("profile=%q writes=%d report=%+v", report.Profile, len(fake.writes), report)
			}
			if report.Probe == nil || report.Probe.Name != "Body Scan" || report.Probe.Bootloader != 12 || report.Probe.Firmware != 3201 {
				t.Fatalf("probe=%+v", report.Probe)
			}
			switch {
			case tc.factory == nil && report.Probe.FactoryState != nil:
				t.Fatalf("factory state=%d, want absent", *report.Probe.FactoryState)
			case tc.factory != nil && (report.Probe.FactoryState == nil || *report.Probe.FactoryState != *tc.factory):
				t.Fatalf("factory state=%v, want %d", report.Probe.FactoryState, *tc.factory)
			}
			summary := report.Summary()
			if !strings.Contains(summary, "profile=WBS08") || !strings.Contains(summary, "memory only") {
				t.Fatalf("summary=%q", summary)
			}
			encoded, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			for _, text := range []string{summary, string(encoded)} {
				if !strings.Contains(text, "WBS08") {
					t.Fatalf("matched profile missing: %s", text)
				}
				for _, private := range []string{"00112233445566aa", "AA:BB", "synthetic-record-bytes"} {
					if strings.Contains(text, private) {
						t.Fatalf("profile output leaked private data %q: %s", private, text)
					}
				}
			}
		})
	}
}

func TestDumpWBS13ProfileAutoAcceptsAndReportsProfile(t *testing.T) {
	confirmCalls := 0
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		if call <= 2 {
			return validProbeAndMask(call)
		}
		return validDumpReply(), nil
	}}
	report, err := runDump(context.Background(), fake, func(dumpConfirmation) bool {
		confirmCalls++
		return false
	})
	if err != nil || !report.Accepted || confirmCalls != 0 || report.Profile != "WBS13" {
		t.Fatalf("report=%+v err=%v confirm=%d", report, err, confirmCalls)
	}
	if !strings.Contains(report.Summary(), "profile=WBS13") {
		t.Fatalf("summary=%q", report.Summary())
	}
	encoded, err := json.Marshal(report)
	if err != nil || !strings.Contains(string(encoded), `"profile":"WBS13"`) {
		t.Fatalf("encoded=%s err=%v", encoded, err)
	}
}

func TestDumpWBS13FactoryStateMismatchPromptsWithMatchedProfile(t *testing.T) {
	for name, factory := range map[string]*int{"wrong": intPtr(0), "absent": nil} {
		t.Run(name, func(t *testing.T) {
			var got dumpConfirmation
			calls := 0
			fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
				if call == 1 {
					return probeReply("Body Smart", 2, 1311, factory), nil
				}
				t.Fatalf("request %d sent after declining factory-state mismatch", call)
				return nil, nil
			}}
			report, err := runDump(context.Background(), fake, func(c dumpConfirmation) bool {
				calls++
				got = c
				return false
			})
			if err != nil || calls != 1 || !report.Skipped || report.Status != "not-started" || report.Profile != "WBS13" {
				t.Fatalf("report=%+v err=%v calls=%d", report, err, calls)
			}
			if got.Profile != "WBS13" || got.Probe == nil || len(got.Details) == 0 || !strings.Contains(strings.Join(got.Details, "; "), "factory-state") {
				t.Fatalf("confirmation=%+v", got)
			}
			if report.DebugState != "unchanged" || report.MaskRequest || len(fake.writes) != 1 {
				t.Fatalf("report=%+v writes=%d", report, len(fake.writes))
			}
			if !strings.Contains(report.Summary(), "profile=WBS13") {
				t.Fatalf("summary=%q", report.Summary())
			}
		})
	}
}

func TestDumpUnknownProfilePromptsWithSafeObservedIdentity(t *testing.T) {
	var got dumpConfirmation
	calls := 0
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		if call == 1 {
			return probeReply("Body Scale", 9, 42, intPtr(3)), nil
		}
		t.Fatalf("request %d sent after declining unknown profile", call)
		return nil, nil
	}}
	report, err := runDump(context.Background(), fake, func(c dumpConfirmation) bool {
		calls++
		got = c
		return false
	})
	if err != nil || calls != 1 || !report.Skipped || report.Status != "not-started" || report.Profile != "" {
		t.Fatalf("report=%+v err=%v calls=%d", report, err, calls)
	}
	if got.Profile != "" || got.Probe == nil || got.Probe.Name != "Body Scale" || got.Probe.Bootloader != 9 || got.Probe.Firmware != 42 || got.Probe.FactoryState == nil || *got.Probe.FactoryState != 3 {
		t.Fatalf("confirmation=%+v", got)
	}
	details := strings.Join(got.Details, "; ")
	for _, want := range []string{
		`probed name "Body Scale", expected "Body Smart"`,
		"probed bootloader 9, expected 2",
		"probed firmware 42, expected 1311",
		"probed factory-state 3, expected 1",
	} {
		if !strings.Contains(details, want) {
			t.Fatalf("details=%v missing %q", got.Details, want)
		}
	}
	if len(fake.writes) != 1 || report.MaskRequest || report.DebugState != "unchanged" {
		t.Fatalf("writes=%d report=%+v", len(fake.writes), report)
	}
	if strings.Contains(report.Summary(), "profile=") || strings.Contains(details, "00112233445566aa") || strings.Contains(details, "AA:BB") {
		t.Fatalf("summary=%q details=%v", report.Summary(), got.Details)
	}
}

func TestDumpConfirmationPromptDescribesRecognizedProfilesSafely(t *testing.T) {
	t.Run("unknown profile", func(t *testing.T) {
		var stderr bytes.Buffer
		confirmed := promptDumpConfirmation(context.Background(), strings.NewReader("n\n"), &stderr, dumpConfirmation{
			Probe:   &dumpProbeInfo{Name: "Body Scan", Bootloader: 12, Firmware: 3201, FactoryState: intPtr(0)},
			Details: []string{"no recognized profile matched"},
		})
		if confirmed {
			t.Fatal("n should decline")
		}
		out := stderr.String()
		for _, want := range []string{
			"Identity probe did not confirm a recognized dump profile.",
			`Expected: name "Body Smart", bootloader 2, firmware 1311, factory-state 1.`,
			`Recognized profiles: WBS13 (name "Body Smart", bootloader 2, firmware 1311, factory-state 1); WBS08 (name "Body Scan", bootloader 12, firmware 3201; factory-state reported, not required).`,
			`Observed: name="Body Scan" bootloader=12 firmware=3201 factory-state=0.`,
			"- no recognized profile matched",
			"Continue anyway? [y/N] (default No):",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("prompt=%q missing %q", out, want)
			}
		}
		if strings.Contains(out, "00112233445566aa") || strings.Contains(out, "AA:BB") {
			t.Fatalf("prompt leaked private fields: %q", out)
		}
	})
	t.Run("matched WBS13 factory mismatch", func(t *testing.T) {
		var stderr bytes.Buffer
		confirmed := promptDumpConfirmation(context.Background(), strings.NewReader("y\n"), &stderr, dumpConfirmation{
			Profile: "WBS13",
			Probe:   &dumpProbeInfo{Name: "Body Smart", Bootloader: 2, Firmware: 1311, FactoryState: intPtr(0)},
			Details: []string{"probed factory-state 0, expected 1"},
		})
		if !confirmed {
			t.Fatal("y should confirm")
		}
		out := stderr.String()
		for _, want := range []string{
			"Identity probe did not confirm the expected WBS13 prerequisites.",
			"Recognized profiles: WBS13 (name \"Body Smart\", bootloader 2, firmware 1311, factory-state 1); WBS08 (name \"Body Scan\", bootloader 12, firmware 3201; factory-state reported, not required).",
			`Observed: name="Body Smart" bootloader=2 firmware=1311 factory-state=0.`,
			"- probed factory-state 0, expected 1",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("prompt=%q missing %q", out, want)
			}
		}
	})
}

func TestBackendDumpWBS08ProfileAutoContinuesWithoutPrompt(t *testing.T) {
	b := &simBackend{
		probeReply: func() [][]byte { return probeReply("Body Scan", 12, 3201, intPtr(0)) },
	}
	adapter := newBackendDump(b)
	adapter.setTarget("sim-id")
	promptCalls := 0
	report, err := adapter.run(context.Background(), func(dumpConfirmation) bool {
		promptCalls++
		return false
	})
	if err != nil || !report.Accepted || report.Profile != "WBS08" || promptCalls != 0 {
		t.Fatalf("report=%+v err=%v prompts=%d", report, err, promptCalls)
	}
	commands := b.link.writtenCommands()
	if len(commands) != 3 || commands[0] != dumpProbeCommand || commands[1] != dumpDebugMaskCommand || commands[2] != dumpCommand {
		t.Fatalf("commands=%x", commands)
	}
	if !strings.Contains(report.Summary(), "profile=WBS08") || !b.link.isClosed() {
		t.Fatalf("summary=%q closed=%v", report.Summary(), b.link.isClosed())
	}
}
