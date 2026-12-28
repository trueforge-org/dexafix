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
	report, err := probeIdentity(t.Context(), b, "id", probeOptions{})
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
	report, err := probeIdentity(t.Context(), b, "id", probeOptions{})
	if err != nil || report.Model != "WBS08" || report.FactoryState != nil {
		t.Fatalf("%+v %v", report, err)
	}
	onlyIdentityWasAsked(t, b)
}

func TestProbeFailuresSayWhyWithoutTransportDetails(t *testing.T) {
	malformed := &simBackend{probeReply: func() [][]byte { return dumpResponse(dumpProbeCommand, []byte("private")) }}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := probeIdentity(ended, malformed, "id", probeOptions{}); !errors.Is(err, context.Canceled) {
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
		if code := runDiagnostic(t.Context(), "probe", nil, tc.backend, "id", &out, &stderr, "", true, probeOptions{}); code != 1 || out.Len() != 0 ||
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
		r, err := probeIdentity(t.Context(), b, "selected", probeOptions{})
		data, _ := json.Marshal(r)
		if err != nil || bytes.Contains(data, []byte("private")) || r.Hardware != 0xffffff {
			t.Fatal(err, string(data))
		}
		onlyIdentityWasAsked(t, b)
	}
}

// Mimic a mat on the same pair as Body Comp; the service is not the identity.
type matLink struct{ scale.Transport }

func (l matLink) Info() scale.TransportInfo {
	return scale.TransportInfo{WPPProfile: scale.SharedWPPProfile, IdentityOnly: true}
}

type matBackend struct {
	*simBackend
	packet []byte
}

func (b *matBackend) Scan(_ context.Context, found func(scale.Candidate)) error {
	found(scale.Candidate{DeviceID: "private-id", Name: "Sleep private-name"})
	return nil
}
func (b *matBackend) Connect(ctx context.Context, id string, receive func([]byte), lost func()) (scale.Transport, error) {
	link, err := b.simBackend.Connect(ctx, id, receive, lost)
	orig := b.link.writeHook
	b.link.writeHook = func(p []byte) { b.packet = bytes.Clone(p); orig(p) }
	return matLink{link}, err
}
func TestSleepProbeVariesOnlyTheExtraTLVAndLogsMetadata(t *testing.T) {
	for _, sleep := range []bool{false, true} {
		b := &matBackend{simBackend: &simBackend{probeReply: func() [][]byte {
			data := probeReply("Sleep private-name", 6, 6251, nil)[0]
			return [][]byte{data[:4], data[4:]}
		}}}
		args := []string{"probe", "--verbose", "--json", "--target=prompt", "--allow-os-pairing"}
		want := []byte{1, 1, 1, 0, 10, 1, 0x2a, 0, 6, 1, 1, 0, 0, 0, 1}
		if sleep {
			args = append(args, "--sleep")
			want[4] = 15
			want = append(want, 9, 0x76, 0, 1, 1)
		}
		var out, stderr bytes.Buffer
		code := runCommand(t.Context(), args, strings.NewReader("1\n"), &out, &stderr, b, nil)
		if code != 0 || !bytes.Equal(b.packet, want) || !strings.Contains(out.String(), `"model":"WSM02"`) {
			t.Fatalf("code %d packet %x stderr %s", code, b.packet, stderr.String())
		}
		onlyIdentityWasAsked(t, b.simBackend)
		for _, field := range []string{"characteristic=00000004-", "identity write completed", "notifications=2", "complete-frames=1 last-command=0x0101"} {
			if !strings.Contains(stderr.String(), field) {
				t.Error(field, stderr.String())
			}
		}
		for _, private := range []string{"private-", "AA:BB", "00112233445566aa"} {
			if strings.Contains(out.String()+stderr.String(), private) {
				t.Error("private field leaked")
			}
		}
	}
}
func TestSleepProbeDoesNotWriteToAScaleOnlyService(t *testing.T) {
	b := &simBackend{}
	if _, err := probeIdentity(t.Context(), b, "selected", probeOptions{sleep: true}); err == nil || !b.link.isClosed() || len(b.link.writtenCommands()) != 0 {
		t.Fatal("wrong service not refused cleanly")
	}
}

func TestIdentityChallengeStopsProbeAndDumpWithoutFollowup(t *testing.T) {
	for _, command := range []string{"probe", "probe --sleep", "dump"} {
		t.Run(command, func(t *testing.T) {
			// Match the observed frame length, not any private challenge contents.
			frame := dumpResponse(0x0128, bytes.Repeat([]byte("x"), 39))[0]
			b := &matBackend{simBackend: &simBackend{probeReply: func() [][]byte { return [][]byte{frame[:7], frame[7:]} }}}
			// No name hint: make the dump guard rely on the actual response.
			r := &anonymousMat{b}
			args := append(strings.Fields(command), "--target=prompt", "--allow-os-pairing")
			var out, stderr bytes.Buffer
			code := runCommand(t.Context(), args, strings.NewReader("1\ny\n"), &out, &stderr, r, nil)
			msg := stderr.String()
			if code != 1 || out.Len() != 0 || !strings.Contains(msg, "authentication (WPP 0x0128)") || strings.Contains(msg, "Continue anyway") || strings.Contains(msg, "xxxx") {
				t.Fatalf("exit %d: %s / %s", code, &out, msg)
			}
			onlyIdentityWasAsked(t, b.simBackend)
		})
	}
}

type anonymousMat struct{ *matBackend }

func (*anonymousMat) Scan(_ context.Context, found func(scale.Candidate)) error {
	found(scale.Candidate{DeviceID: "selected"})
	return nil
}
