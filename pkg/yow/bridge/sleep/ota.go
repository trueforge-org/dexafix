package sleep

import (
	"context"
	"encoding/binary"
	"fmt"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// Installed is the result of Install. The transfer says nothing about what the mat runs now.
type Installed struct {
	Transferred              bool   `json:"transferred"`
	RunningFirmwareConfirmed bool   `json:"runningFirmwareConfirmed"`
	DeviceDisconnected       bool   `json:"deviceDisconnected"`
	NextAction               string `json:"nextAction"`
}

// The stages Install reports.
const (
	StageStarting     = "starting"
	StageTransferring = "transferring"
	StageComplete     = "transfer_complete"
)

// Install transfers a full image (at most 1,024,000 bytes) with 0x0401, raw chunks, 0x0402 window
// acknowledgments and 0x0403. Nothing is sent twice; ctx can cancel before START, after which only
// the timeouts and a lost link end it. After 0x0403 it keeps the link open and waits for the mat to
// disconnect itself, because closing early cancels the update; the caller must not close it before
// Install returns. Every failure once START was sent matches ErrOutcomeUnknown and its cause.
func (s *Session) Install(ctx context.Context, image []byte, progress func(stage string, done, total int)) (Installed, error) {
	if _, err := s.current(); err != nil {
		return Installed{}, err
	}
	total := len(image)
	if total < 1 || total > MaxImageBytes {
		return Installed{}, valueError("OTA_IMAGE", "Firmware image must be 1–1024000 bytes")
	}
	if err := ctx.Err(); err != nil {
		return Installed{}, err
	}
	t := s.link()
	if t == nil {
		return Installed{}, ErrDisconnected
	}
	limit := t.MaxWrite()
	if limit < 20 {
		return Installed{}, protocolError("Bluetooth write size is too small")
	}
	s.mu.Lock()
	if s.otaStarted {
		s.mu.Unlock()
		return Installed{}, ErrAlreadyStarted
	}
	s.otaStarted = true
	s.mu.Unlock()
	report := func(stage string, done int) {
		if progress != nil {
			progress(stage, done, total)
		}
	}
	report(StageStarting, 0)
	result, err := s.transfer(context.WithoutCancel(ctx), t, limit, image, report)
	if err != nil {
		return result, fmt.Errorf("%w: %w", ErrOutcomeUnknown, err)
	}
	return result, nil
}

// transfer is Install from START on.
func (s *Session) transfer(ctx context.Context, t Transport, limit int, image []byte, report func(string, int)) (Installed, error) {
	total := len(image)
	startValue := binary.BigEndian.AppendUint32([]byte{0}, uint32(total))
	packet, _ := scale.Encode(0x401, scale.EncodeTLV(0x401, startValue))
	s.purge()
	if err := s.send(ctx, packet); err != nil {
		return Installed{}, err
	}
	reply, err := s.wait(ctx, 0x401, s.timings.OTAStart, func(f scale.Frame) (bool, error) {
		return f.Command == 0x401, nil
	})
	if err != nil {
		return Installed{}, err
	}
	if len(reply.Payload) != 4 || reply.Payload[0] != 0 {
		return Installed{}, protocolError("OTA START rejected or malformed")
	}
	offered := int(binary.BigEndian.Uint16(reply.Payload[1:]))
	batch := int(reply.Payload[3])
	if offered < 20 || offered > 512 || batch < 1 || batch > 32 {
		return Installed{}, protocolError("Invalid OTA packet/window size")
	}
	size := min(offered, limit, 512)
	sent, packets := 0, 0
	for sent < total {
		chunk := image[sent:min(sent+size, total)]
		if err := s.writePacket(ctx, t, chunk); err != nil {
			return Installed{}, err
		}
		sent += len(chunk)
		packets++
		report(StageTransferring, sent)
		if packets%batch == 0 && sent < total {
			if _, err := s.wait(ctx, 0x401, s.timings.OTAAck, func(f scale.Frame) (bool, error) {
				switch f.Command {
				case 0x402:
					if len(f.Payload) != 0 {
						return false, protocolError("Invalid OTA progress acknowledgment")
					}
					return true, nil
				case 0x401, 0x403:
					return false, protocolError("Unexpected OTA response order")
				default:
					return false, nil
				}
			}); err != nil {
				return Installed{}, err
			}
			_ = pause(ctx, s.timings.OTAPause)
		} else if sent < total {
			_ = pause(ctx, s.timings.OTAPacket)
		}
	}
	if _, err := s.wait(ctx, 0x401, s.timings.OTAComplete, func(f scale.Frame) (bool, error) {
		switch f.Command {
		case 0x403:
			if len(f.Payload) != 0 {
				return false, protocolError("Invalid OTA completion response")
			}
			return true, nil
		case 0x402:
			if len(f.Payload) != 0 {
				return false, protocolError("Invalid OTA progress acknowledgment")
			}
			return false, nil
		case 0x401:
			return false, protocolError("Unexpected OTA response order")
		default:
			return false, nil
		}
	}); err != nil {
		return Installed{}, err
	}
	report(StageComplete, total)
	result := Installed{Transferred: true, NextAction: "Reconnect and probe, then configure the patched firmware"}
	// The context cannot be cancelled any more, so there is no error to see here.
	result.DeviceDisconnected, _ = s.waitDisconnected(ctx, s.timings.OTADisconnect)
	if !result.DeviceDisconnected {
		return result, ErrTimeout
	}
	return result, nil
}
