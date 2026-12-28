package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

func onlyIdentityWasAsked(t *testing.T, b *simBackend) {
	t.Helper()
	if got := b.link.writtenCommands(); len(got) != 1 || got[0] != dumpProbeCommand || !b.link.isClosed() {
		t.Fatalf("commands %x, closed %v", got, b.link.isClosed())
	}
}

func TestProbeNamesASleepMatAndKeepsNoIdentifier(t *testing.T) {
	b := &simBackend{probeReply: func() [][]byte { return probeReply("Sleep", 6, 6201, intPtr(1)) }}
	report, err := probeIdentity(t.Context(), b, "id")
	if err != nil {
		t.Fatal(err)
	}
	text, _ := json.Marshal(report)
	if report.Model != "WSM02" || report.Firmware != 6201 || report.Bootloader != 6 || report.Service == "" ||
		strings.Contains(string(text), "00112233445566aa") || strings.Contains(string(text), "AA:BB") {
		t.Fatalf("%s", text)
	}
	onlyIdentityWasAsked(t, b)
}

func TestProbeAcceptsAReplyInPieces(t *testing.T) {
	b := &simBackend{probeReply: func() [][]byte {
		whole := probeReply("Body Scan", 12, 3201, nil)[0]
		return [][]byte{whole[:3], whole[3:20], whole[20:]}
	}}
	report, err := probeIdentity(t.Context(), b, "id")
	if err != nil || report.Model != "WBS08" || report.FactoryState != nil {
		t.Fatalf("%+v %v", report, err)
	}
	onlyIdentityWasAsked(t, b)
}

func TestProbeFailuresSayWhyWithoutTransportDetails(t *testing.T) {
	malformed := &simBackend{probeReply: func() [][]byte { return dumpResponse(dumpProbeCommand, []byte("private")) }}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := probeIdentity(ended, malformed, "id"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		backend scale.Backend
		want    string
	}{
		{&simBackend{probeReply: malformed.probeReply}, "malformed identity probe reply"},
		{refusingBackend{&scale.Error{Kind: scale.ValueError, Message: "no WPP service"}}, "no WPP service"},
		{refusingBackend{errors.New("private address")}, "allow pairing"},
	} {
		var out, stderr bytes.Buffer
		if code := runDiagnostic(t.Context(), "probe", nil, tc.backend, "id", &out, &stderr, "", true); code != 1 || out.Len() != 0 ||
			!strings.Contains(stderr.String(), tc.want) || strings.Contains(stderr.String(), "private") {
			t.Errorf("%d %q %q", code, &out, &stderr)
		}
	}
}

type refusingBackend struct{ err error }

func (refusingBackend) Scan(context.Context, func(scale.Candidate)) error { return nil }
func (b refusingBackend) Connect(context.Context, string, func([]byte), func()) (scale.Transport, error) {
	return nil, b.err
}

func TestDumpStopsAtASleepMatsIdentityWithoutAsking(t *testing.T) {
	b := &simBackend{probeReply: func() [][]byte { return probeReply("Sleep Analyzer", 6, 6201, nil) }}
	adapter := newBackendDump(b)
	adapter.setTarget("id")
	report, err := adapter.run(t.Context(), func(dumpConfirmation) bool { t.Error("asked to continue"); return true })
	if err != nil || !report.Skipped || report.MaskRequest || !strings.Contains(report.Summary(), "Sleep mat") {
		t.Fatalf("%+v %v", report, err)
	}
	onlyIdentityWasAsked(t, b)
}

func TestProbeDoesNotReportAPersonalizedName(t *testing.T) {
	for _, name := range []string{"Sleep private", "private", "Body Smart private"} {
		b := &simBackend{probeReply: func() [][]byte { return probeReply(name, 6, 6201, nil) }}
		r, err := probeIdentity(t.Context(), b, "selected")
		data, _ := json.Marshal(r)
		if err != nil || bytes.Contains(data, []byte("private")) || r.Hardware != 0xffffff {
			t.Fatal(err, string(data))
		}
		onlyIdentityWasAsked(t, b)
	}
}
