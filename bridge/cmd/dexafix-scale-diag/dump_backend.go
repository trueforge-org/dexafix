package main

import (
	"context"
	"errors"
	"sync"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

type backendDump struct {
	backend  scale.Backend
	targetID string
}

func newBackendDump(backend scale.Backend) *backendDump {
	return &backendDump{backend: backend}
}

func (b *backendDump) setTarget(target string) { b.targetID = target }

func (b *backendDump) run(ctx context.Context, confirm dumpConfirmFunc) (dumpReport, error) {
	return b.runWithOptions(ctx, confirm, dumpOptions{})
}

func (b *backendDump) runWithOptions(ctx context.Context, confirm dumpConfirmFunc, opts dumpOptions) (dumpReport, error) {
	if b == nil || b.backend == nil {
		return dumpReport{Status: "rejected", DebugState: "unchanged", DebugStateHint: "mask request not sent; DBLIB 0x5B unchanged"}, errors.New("dump transport unavailable")
	}
	transport, link, err := connectWPP(ctx, b.backend, b.targetID, nil)
	if err != nil {
		return dumpReport{Status: "rejected", DebugState: "unchanged", DebugStateHint: "mask request not sent; DBLIB 0x5B unchanged"}, err
	}
	defer link.Close()
	return runDumpWithOptions(ctx, transport, confirm, opts)
}

// connectWPP opens the selected device and collects its WPP frames. The caller closes the link.
func connectWPP(ctx context.Context, backend scale.Backend, id string, trace *probeTrace) (*wppDumpTransport, scale.Transport, error) {
	mailbox := newDumpMailbox(dumpMailboxCapacity)
	closed := make(chan struct{})
	var once sync.Once
	decoder := &scale.Decoder{}
	var decoderMu sync.Mutex
	link, err := backend.Connect(ctx, id, func(data []byte) {
		decoderMu.Lock()
		frames, decodeErr := decoder.Feed(data)
		if trace != nil {
			trace.observe(len(data), frames, decodeErr)
		}
		decoderMu.Unlock()
		if decodeErr != nil {
			mailbox.fail(decodeErr)
			return
		}
		for _, frame := range frames {
			raw, err := scale.Encode(frame.Command, frame.Payload)
			if err != nil {
				mailbox.fail(err)
				continue
			}
			mailbox.push(raw)
		}
	}, func() {
		once.Do(func() { close(closed) })
	})
	if err != nil {
		return nil, nil, err
	}
	return &wppDumpTransport{mailbox: mailbox, write: link.Write, closed: closed}, link, nil
}
