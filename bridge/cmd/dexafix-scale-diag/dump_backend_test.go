package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

type simBackend struct {
	link         *simLink
	receive      func([]byte)
	disconnected func()
	probeReply   func() [][]byte
}

type simLink struct {
	mu        sync.Mutex
	writes    []uint16
	closed    bool
	writeHook func([]byte)
}

func (l *simLink) Write(_ context.Context, p []byte) error {
	command, _, _ := parseWPPFrame(p)
	l.mu.Lock()
	l.writes = append(l.writes, command)
	hook := l.writeHook
	l.mu.Unlock()
	if hook != nil {
		hook(p)
	}
	return nil
}
func (l *simLink) Close() error {
	l.mu.Lock()
	l.closed = true
	l.mu.Unlock()
	return nil
}
func (l *simLink) MaxWrite() int { return 512 }
func (l *simLink) Info() scale.TransportInfo {
	return scale.TransportInfo{WPPProfile: "WBS13", IdentityOnly: true}
}
func (l *simLink) writtenCommands() []uint16 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]uint16(nil), l.writes...)
}
func (l *simLink) isClosed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closed
}

func (b *simBackend) Scan(context.Context, func(scale.Candidate)) error { return nil }
func (b *simBackend) Connect(_ context.Context, id string, receive func([]byte), disconnected func()) (scale.Transport, error) {
	b.receive, b.disconnected = receive, disconnected
	link := &simLink{}
	link.writeHook = func(packet []byte) {
		command, _, ok := parseWPPFrame(packet)
		if !ok {
			return
		}
		deliver := func(frames [][]byte) {
			for _, frame := range frames {
				b.receive(frame)
			}
		}
		switch command {
		case dumpProbeCommand:
			if b.probeReply != nil {
				deliver(b.probeReply())
			} else {
				deliver(defaultProbeReply())
			}
		case dumpDebugMaskCommand:
			deliver(dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)))
		case dumpCommand:
			deliver(validDumpReply())
		}
	}
	b.link = link
	return link, nil
}

func TestConcreteBackendAdapterSendsDumpOverSimulatorAndReportsOnlySummary(t *testing.T) {
	b := &simBackend{}
	adapter := newBackendDump(b)
	adapter.setTarget("sim-id")
	report, err := adapter.run(context.Background(), nil)
	if err != nil || !report.Accepted || report.DebugState != "mask-request-sent" || !strings.Contains(report.Summary(), "memory only") {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if report.Records != 1 || report.BankMarkers != 1 || report.Probe == nil || report.Probe.Name != "Body Smart" {
		t.Fatalf("report=%+v", report)
	}
	if !b.link.isClosed() {
		t.Fatal("link was not closed")
	}
}

func TestBackendDumpPromptsOnProbeMismatchAndSkipsWithoutMaskWrite(t *testing.T) {
	b := &simBackend{
		probeReply: func() [][]byte { return probeReply("Body Scan", 2, 1311, intPtr(1)) },
	}
	adapter := newBackendDump(b)
	adapter.setTarget("sim-id")
	var details []string
	report, err := adapter.run(context.Background(), func(c dumpConfirmation) bool {
		details = append([]string(nil), c.Details...)
		return false
	})
	if err != nil || !report.Skipped || report.Status != "not-started" || report.DebugState != "unchanged" || report.MaskRequest {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if !strings.Contains(strings.Join(details, "; "), `probed name "Body Scan", expected "Body Smart"`) {
		t.Fatalf("details=%v", details)
	}
	commands := b.link.writtenCommands()
	if len(commands) != 1 || commands[0] != dumpProbeCommand || !b.link.isClosed() {
		t.Fatalf("commands=%x closed=%v", commands, b.link.isClosed())
	}
}

func TestBackendDumpRequiresBackendAndReportsConnectFailure(t *testing.T) {
	report, err := newBackendDump(nil).run(context.Background(), nil)
	if err == nil || report.Status != "rejected" {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	failing := &failingBackend{}
	report, err = newBackendDump(failing).run(context.Background(), nil)
	if err == nil || report.Status != "rejected" {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

type failingBackend struct{}

func (*failingBackend) Scan(context.Context, func(scale.Candidate)) error { return nil }
func (*failingBackend) Connect(context.Context, string, func([]byte), func()) (scale.Transport, error) {
	return nil, errors.New("private connect error")
}

func TestLateRadioCallbackNeverBlocksAfterDumpFinished(t *testing.T) {
	b := &simBackend{}
	adapter := newBackendDump(b)
	adapter.setTarget("sim-id")
	report, err := adapter.run(context.Background(), nil)
	if err != nil || !report.Accepted {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	raw := appendFrame(nil, dumpCommand, scale.EncodeTLV(dumpEndTLV, nil))
	done := make(chan struct{})
	go func() {
		for i := 0; i < dumpMailboxCapacity*2; i++ {
			b.receive(raw)
		}
		b.disconnected()
		b.disconnected()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("radio callback blocked after dump finished")
	}
	if !b.link.isClosed() {
		t.Fatal("link was not closed")
	}
}
