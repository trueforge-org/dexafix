package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

func TestDumpCLIRequiresTransportAndRunsExplicitCommand(t *testing.T) {
	var out, errOut strings.Builder
	code := runDumpFlags(context.Background(), []string{"--target=prompt", "--allow-os-pairing"}, strings.NewReader("1\n"), &out, &errOut, fakeRadio(func(_ context.Context, found func(scale.Candidate)) error {
		found(scale.Candidate{DeviceID: "id"})
		return nil
	}), nil)
	if code != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "dump transport unavailable") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}

func TestDumpReportDoesNotClaimRollbackAndIsBounded(t *testing.T) {
	r := dumpReport{Status: "rejected", DebugState: "mask-request-sent", DebugStateHint: "no rollback sent"}
	if strings.Contains(r.Summary(), "synthetic") || !strings.Contains(r.Summary(), "memory only") || r.Summary() == "" {
		t.Fatal(r.Summary())
	}
	if dumpDeadline <= 0 || dumpDeadline > time.Minute || dumpMaxBytes <= 0 {
		t.Fatal("invalid limits")
	}
}

func probeRequestFrame() []byte {
	return appendFrame(nil, dumpProbeCommand, scale.EncodeTLV(dumpProbeRequestTLV, []byte{1, 1, 0, 0, 0, 1}))
}

func dumpRequestFrame() []byte {
	return appendFrame(nil, dumpCommand, scale.EncodeTLV(dumpReadModeTLV, []byte{0, 0, 0, 0}))
}

func TestDumpMailboxPushNeverBlocksAndReportsOverflow(t *testing.T) {
	m := newDumpMailbox(2)
	m.push([]byte("one"))
	m.push([]byte("two"))
	frame, err, ok := m.next()
	if err != nil || !ok || string(frame) != "one" {
		t.Fatalf("frame=%q err=%v ok=%v", frame, err, ok)
	}
	frame, err, ok = m.next()
	if err != nil || !ok || string(frame) != "two" {
		t.Fatalf("frame=%q err=%v ok=%v", frame, err, ok)
	}
	m.push([]byte("three"))
	m.push([]byte("four"))
	m.push([]byte("five")) // must not block; reports overflow
	m.push([]byte("six"))
	if _, err, ok := m.next(); !ok || !errors.Is(err, errDumpQueueOverflow) {
		t.Fatalf("err=%v ok=%v", err, ok)
	}
}

type roundTripResult struct {
	frames [][]byte
	err    error
}

func TestDumpTransportWakesOnQueueOverflowWhileWaiting(t *testing.T) {
	m := newDumpMailbox(1)
	wrote := make(chan struct{})
	transport := &wppDumpTransport{
		mailbox: m,
		write: func(context.Context, []byte) error {
			close(wrote)
			return nil
		},
		closed: make(chan struct{}),
	}
	result := make(chan roundTripResult, 1)
	go func() {
		frames, err := transport.RoundTrip(context.Background(), probeRequestFrame())
		result <- roundTripResult{frames, err}
	}()
	<-wrote
	m.push([]byte("one"))
	m.push([]byte("two"))
	select {
	case got := <-result:
		if !errors.Is(got.err, errDumpQueueOverflow) {
			t.Fatalf("frames=%d err=%v", len(got.frames), got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RoundTrip did not wake on queue overflow")
	}
}

func TestDumpTransportWakesOnDisconnect(t *testing.T) {
	m := newDumpMailbox(2)
	wrote := make(chan struct{})
	closed := make(chan struct{})
	transport := &wppDumpTransport{
		mailbox: m,
		write: func(context.Context, []byte) error {
			close(wrote)
			return nil
		},
		closed: closed,
	}
	result := make(chan roundTripResult, 1)
	go func() {
		frames, err := transport.RoundTrip(context.Background(), dumpRequestFrame())
		result <- roundTripResult{frames, err}
	}()
	<-wrote
	close(closed)
	select {
	case got := <-result:
		if !errors.Is(got.err, errDumpConnectionClosed) {
			t.Fatalf("err=%v", got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RoundTrip did not wake on disconnect")
	}
	writeCalled := false
	transport.write = func(context.Context, []byte) error {
		writeCalled = true
		return nil
	}
	if _, err := transport.RoundTrip(context.Background(), dumpRequestFrame()); !errors.Is(err, errDumpConnectionClosed) || writeCalled {
		t.Fatalf("err=%v wrote=%v", err, writeCalled)
	}
}

func TestDumpTransportWakesOnCancellation(t *testing.T) {
	m := newDumpMailbox(2)
	wrote := make(chan struct{})
	transport := &wppDumpTransport{
		mailbox: m,
		write: func(context.Context, []byte) error {
			close(wrote)
			return nil
		},
		closed: make(chan struct{}),
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan roundTripResult, 1)
	go func() {
		frames, err := transport.RoundTrip(ctx, dumpRequestFrame())
		result <- roundTripResult{frames, err}
	}()
	<-wrote
	cancel()
	select {
	case got := <-result:
		if !errors.Is(got.err, context.Canceled) {
			t.Fatalf("err=%v", got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RoundTrip did not wake on cancellation")
	}
	alreadyCanceled, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if _, err := transport.RoundTrip(alreadyCanceled, dumpRequestFrame()); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
}

func TestDumpTransportReportsWriteAndCallbackErrors(t *testing.T) {
	writeErr := errors.New("private write failure")
	writeTransport := &wppDumpTransport{
		mailbox: newDumpMailbox(2),
		write:   func(context.Context, []byte) error { return writeErr },
		closed:  make(chan struct{}),
	}
	if _, err := writeTransport.RoundTrip(context.Background(), dumpRequestFrame()); !errors.Is(err, writeErr) {
		t.Fatalf("err=%v", err)
	}

	m := newDumpMailbox(2)
	wrote := make(chan struct{})
	transport := &wppDumpTransport{
		mailbox: m,
		write: func(context.Context, []byte) error {
			close(wrote)
			return nil
		},
		closed: make(chan struct{}),
	}
	callbackErr := errors.New("private callback failure")
	result := make(chan roundTripResult, 1)
	go func() {
		frames, err := transport.RoundTrip(context.Background(), dumpRequestFrame())
		result <- roundTripResult{frames, err}
	}()
	<-wrote
	m.fail(callbackErr)
	select {
	case got := <-result:
		if !errors.Is(got.err, callbackErr) {
			t.Fatalf("err=%v", got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RoundTrip did not wake on callback error")
	}
}

func TestDumpTransportDrainsStaleFramesAndReturnsFreshProbeReply(t *testing.T) {
	m := newDumpMailbox(4)
	stale := appendFrame(nil, dumpProbeCommand, scale.EncodeTLV(dumpProbeIdentityTLV, []byte("stale")))
	fresh := appendFrame(nil, dumpProbeCommand, scale.EncodeTLV(dumpProbeIdentityTLV, []byte("fresh")))
	m.push(stale)
	transport := &wppDumpTransport{
		mailbox: m,
		write: func(context.Context, []byte) error {
			m.push(fresh)
			return nil
		},
		closed: make(chan struct{}),
	}
	frames, err := transport.RoundTrip(context.Background(), probeRequestFrame())
	if err != nil || len(frames) != 1 || string(frames[0]) != string(fresh) {
		t.Fatalf("frames=%q err=%v", frames, err)
	}
}

func TestDumpTransportCollectsUntilEndMarkerErrorOrMalformedFrame(t *testing.T) {
	t.Run("collects frames until end marker", func(t *testing.T) {
		m := newDumpMailbox(4)
		first := appendFrame(nil, dumpCommand, scale.EncodeTLV(dumpChunkTLV, []byte{1, 2}))
		last := appendFrame(nil, dumpCommand, scale.EncodeTLV(dumpEndTLV, nil))
		transport := &wppDumpTransport{
			mailbox: m,
			write: func(context.Context, []byte) error {
				m.push(first)
				m.push(last)
				return nil
			},
			closed: make(chan struct{}),
		}
		frames, err := transport.RoundTrip(context.Background(), dumpRequestFrame())
		if err != nil || len(frames) != 2 {
			t.Fatalf("frames=%d err=%v", len(frames), err)
		}
	})
	t.Run("mask acknowledgement completes response without end marker", func(t *testing.T) {
		m := newDumpMailbox(4)
		ack := appendFrame(nil, dumpDebugMaskCommand, nil)
		transport := &wppDumpTransport{
			mailbox: m,
			write: func(context.Context, []byte) error {
				m.push(ack)
				return nil
			},
			closed: make(chan struct{}),
		}
		maskRequest := appendFrame(nil, dumpDebugMaskCommand, scale.EncodeTLV(dumpDebugMaskTLV, []byte{0, 0, 0, 1}))
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		frames, err := transport.RoundTrip(ctx, maskRequest)
		if err != nil || len(frames) != 1 || string(frames[0]) != string(ack) {
			t.Fatalf("frames=%q err=%v", frames, err)
		}
	})
	t.Run("error frame completes response", func(t *testing.T) {
		m := newDumpMailbox(4)
		errorFrame := appendFrame(nil, dumpErrorCommand, scale.EncodeTLV(dumpErrorTLV, []byte{1, 2, 0, 0, 0, 0, 0, 0}))
		transport := &wppDumpTransport{
			mailbox: m,
			write: func(context.Context, []byte) error {
				m.push(errorFrame)
				return nil
			},
			closed: make(chan struct{}),
		}
		frames, err := transport.RoundTrip(context.Background(), dumpRequestFrame())
		if err != nil || len(frames) != 1 {
			t.Fatalf("frames=%d err=%v", len(frames), err)
		}
	})
	t.Run("malformed frame is returned to caller", func(t *testing.T) {
		m := newDumpMailbox(4)
		bad := []byte{1, 2}
		transport := &wppDumpTransport{
			mailbox: m,
			write: func(context.Context, []byte) error {
				m.push(bad)
				return nil
			},
			closed: make(chan struct{}),
		}
		frames, err := transport.RoundTrip(context.Background(), dumpRequestFrame())
		if err != nil || len(frames) != 1 || string(frames[0]) != string(bad) {
			t.Fatalf("frames=%q err=%v", frames, err)
		}
	})
}
