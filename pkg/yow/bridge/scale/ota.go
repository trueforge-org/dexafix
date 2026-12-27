package scale

import (
	"context"
	"encoding/binary"
)

// Installed is the result of Install. The transfer says nothing about what the scale runs now.
type Installed struct {
	Transferred              bool   `json:"transferred"`
	RunningFirmwareConfirmed bool   `json:"runningFirmwareConfirmed"`
	NextAction               string `json:"nextAction"`
}

// The stages Install reports.
const (
	StageStarting     = "starting"
	StageTransferring = "transferring"
	StageComplete     = "transfer_complete"
)

// OTAStarted reports whether a START was sent since the last successful probe. From then on the
// outcome of a failure is unknown and the operation cannot be cancelled.
func (s *Session) OTAStarted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.otaStarted
}

// Install transfers a full image that the caller has inspected for this scale. Nothing is ever sent
// twice. ctx can cancel it until START is sent; after that only the timeouts and a lost link end it.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.install
func (s *Session) Install(ctx context.Context, image []byte, progress func(stage string, done, total int)) (Installed, error) {
	id, spec, caps, err := s.supported()
	if err != nil {
		return Installed{}, err
	}
	if !caps.OTA {
		if w := warningFor(&id, s.kind); w != "" {
			return Installed{}, protocolError(w)
		}
		return Installed{}, protocolError("Unqualified source firmware; OTA is unavailable")
	}
	t := s.link()
	classic := s.kind == "classic"
	tooSmall := protocolError("Classic OTA packet exceeds the RFCOMM MTU")
	// A dual-mode model needs 512 bytes and the four of the serial framing: refuse before START can
	// erase anything.
	if spec.classicOTA && classic && t.MaxWrite() < 512+4 {
		return Installed{}, tooSmall
	}
	if err := ctx.Err(); err != nil {
		return Installed{}, err
	}
	ctx = context.WithoutCancel(ctx)
	s.mu.Lock()
	s.otaStarted = true // START may erase even if its reply is lost.
	s.mu.Unlock()
	total := len(image)
	progress(StageStarting, 0, total)
	start := binary.BigEndian.AppendUint32([]byte{0}, uint32(total))
	reply, err := s.request(ctx, 0x401, EncodeTLV(0x401, start), s.timings.OTAStart)
	if err != nil {
		return Installed{}, err
	}
	if len(reply.Payload) != 4 || reply.Payload[0] != 0 {
		return Installed{}, protocolError("OTA START rejected or malformed")
	}
	offered, batch := int(binary.BigEndian.Uint16(reply.Payload[1:])), int(reply.Payload[3])
	mtu := s.writeSize()
	maximum, framing, gap := 512, 0, s.timings.OTAPause
	if classic {
		maximum, framing, gap = mtu, 4, s.timings.OTAPauseClassic
	}
	switch {
	case offered < 1 || offered > maximum || batch < 1 || batch > 32:
		return Installed{}, protocolError("Invalid OTA packet/window size")
	case spec.key == "WBS13" && batch != 15:
		return Installed{}, protocolError("WBS13 OTA window differs from the reviewed BLE protocol")
	case spec.key == "WBS06" && classic && (offered != 512 || batch != 4):
		return Installed{}, protocolError("WBS06 v551 OTA packet/window differs from the reviewed Classic protocol")
	case classic && offered+4 > t.MaxWrite():
		// Sending less than offered would change the acknowledgment window.
		return Installed{}, tooSmall
	}
	size := min(offered, t.MaxWrite()-framing, mtu)
	if !classic && size < 20 {
		return Installed{}, protocolError("BLE negotiated write size is too small")
	}
	sent, packets := 0, 0
	for sent < total {
		chunk := image[sent:min(sent+size, total)]
		if err := s.send(ctx, chunk); err != nil {
			return Installed{}, err
		}
		sent += len(chunk)
		packets++
		progress(StageTransferring, sent, total)
		if packets%batch == 0 && sent < total {
			ack, err := s.wait(ctx, 0x402, s.timings.OTAAck)
			if err != nil {
				return Installed{}, err
			}
			if len(ack.Payload) != 0 {
				return Installed{}, protocolError("Invalid OTA progress acknowledgment")
			}
			_ = pause(ctx, gap) // ctx cannot be cancelled any more
		}
	}
	// A last full window may report progress before the completion.
	wctx, cancel := context.WithTimeout(ctx, s.timings.OTAComplete)
	defer cancel()
	for {
		f, err := s.next(ctx, wctx)
		if err != nil {
			return Installed{}, err
		}
		if f.Command == 0x402 && len(f.Payload) == 0 {
			if wctx.Err() != nil {
				return Installed{}, ErrTimeout
			}
			continue
		}
		if f.Command != 0x403 || len(f.Payload) != 0 {
			return Installed{}, protocolError("Invalid OTA completion response")
		}
		break
	}
	progress(StageComplete, sent, total)
	return Installed{Transferred: true, NextAction: "Reconnect and Probe & Complete Connection"}, nil
}
