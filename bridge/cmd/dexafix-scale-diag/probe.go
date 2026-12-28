package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// probeReport is what the identity reply says about the kind of device. By default the address, the
// secret and the serial number are omitted; --full adds them in FullIdentity.
type probeReport struct {
	Status    string `json:"status"`
	Workflow  string `json:"workflow,omitempty"`
	Reply     string `json:"reply"`
	ModelHint string `json:"modelHint,omitempty"`
	Version   int    `json:"version"`
	Model     string `json:"model"` // from the reply, never from the service: two models share one
	Service   string `json:"service,omitempty"`
	*dumpProbeInfo
	FullIdentity *identityDetail `json:"fullIdentity,omitempty"`
}

// identityDetail is the complete 0x0101 identity, emitted only with --full. It
// is a local development read of the owner's own device.
type identityDetail struct {
	Raw           string `json:"raw"`
	Name          string `json:"name,omitempty"`
	MAC           string `json:"mac,omitempty"`
	Secret        string `json:"secret,omitempty"`
	Hardware      int64  `json:"hardware"`
	Identifier    string `json:"deviceIdentifier,omitempty"`
	Bootloader    int64  `json:"bootloader"`
	Firmware      int64  `json:"firmware"`
	RescueVersion int64  `json:"rescueVersion"`
}

// fullIdentity re-walks the raw 0x0101 TLV, keeping every field. nil when the
// layout does not match. See parseDumpProbeIdentity for the structure.
func fullIdentity(data []byte) *identityDetail {
	d := &identityDetail{Raw: fmt.Sprintf("%x", data)}
	off := 4
	if len(data) < off {
		return nil
	}
	text := func() (string, bool) {
		if off >= len(data) {
			return "", false
		}
		n := int(data[off])
		off++
		if n > len(data)-off {
			return "", false
		}
		v := data[off : off+n]
		off += n
		return fmt.Sprintf("%x", v), true
	}
	num := func() (int64, bool) {
		if len(data)-off < 4 {
			return 0, false
		}
		v := int64(binary.BigEndian.Uint32(data[off:]))
		off += 4
		return v, true
	}
	var ok bool
	var name string
	if name, ok = text(); ok {
		if nb := data[4+1 : 4+1+len(name)/2]; utf8.Valid(nb) {
			d.Name = string(nb)
		}
	} else {
		return nil
	}
	if d.MAC, ok = text(); !ok {
		return nil
	}
	if d.Secret, ok = text(); !ok {
		return nil
	}
	if d.Hardware, ok = num(); !ok {
		return nil
	}
	if d.Identifier, ok = text(); !ok {
		return nil
	}
	if d.Bootloader, ok = num(); !ok {
		return nil
	}
	if d.Firmware, ok = num(); !ok {
		return nil
	}
	if d.RescueVersion, ok = num(); !ok {
		return nil
	}
	return d
}

// probeError holds only text made here or in parseDumpProbeReplies, which is safe to print.
type probeError string

const errProbeChallenge probeError = "device requested authentication (WPP 0x0128); no identity returned"

func (e probeError) Error() string { return string(e) }

type probeOptions struct {
	hint  string
	sleep bool
	full  bool
	log   func(string)
}

// Record metadata only. The radio callback may arrive during a write or
// after cancellation, and must never wait for the terminal.
type probeTrace struct {
	mu                     sync.Mutex
	packets, bytes, frames int
	last                   uint16
	malformed              bool
}

func (t *probeTrace) observe(n int, frames []scale.Frame, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.packets++
	t.bytes += n
	t.frames += len(frames)
	if len(frames) > 0 {
		t.last = frames[len(frames)-1].Command
	}
	t.malformed = t.malformed || err != nil
}

func (t *probeTrace) summary() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := fmt.Sprintf("notifications=%d bytes=%d complete-frames=%d", t.packets, t.bytes, t.frames)
	if t.frames > 0 {
		s += fmt.Sprintf(" last-command=0x%04x", t.last)
	}
	if t.malformed {
		s += " decode-error"
	}
	return s
}

// probeIdentity sends the identity request, and nothing else, to the selected device.
func probeIdentity(ctx context.Context, backend scale.Backend, id string, opts probeOptions) (probeReport, error) {
	var trace *probeTrace
	if opts.log != nil {
		trace = new(probeTrace)
		opts.log("connecting and subscribing to WPP notifications")
	}
	transport, link, err := connectWPP(ctx, backend, id, trace)
	if err != nil {
		return probeReport{}, err
	}
	defer link.Close()
	profile := link.Info().WPPProfile
	if opts.sleep && profile != "WSM02" && profile != scale.SharedWPPProfile {
		return probeReport{}, probeError("not a Sleep-compatible WPP service")
	}
	if opts.log != nil {
		for _, pair := range scale.WPPServices() {
			if pair.Profile == profile {
				opts.log(fmt.Sprintf("subscribed: service=%s characteristic=%s max-write=%d", pair.Service, pair.Characteristic, link.MaxWrite()))
			}
		}
		transport.write = func(ctx context.Context, packet []byte) error {
			opts.log(fmt.Sprintf("writing identity 0x0101: %d bytes, sleep=%t", len(packet), opts.sleep))
			err := link.Write(ctx, packet)
			if err == nil {
				opts.log("identity write completed")
			} else {
				opts.log("identity write failed or timed out")
			}
			return err
		}
	}
	report := probeReport{Version: 1, Model: "unknown"}
	for _, pair := range scale.WPPServices() {
		if pair.Profile == profile {
			report.Service = pair.Service
			break
		}
	}
	outcome, err := requestIdentity(ctx, transport, opts.sleep)
	if trace != nil {
		opts.log(trace.summary())
	}
	if errors.Is(err, errProbeChallenge) {
		report.Status, report.Reply = "authentication-required", "0x0128"
		if profile == "WSM02" || (profile == scale.SharedWPPProfile && opts.hint == "WSM02") {
			report.ModelHint, report.Workflow = "WSM02", "existing-association"
		}
		return report, err
	}
	if err != nil {
		return probeReport{}, err
	}
	if !outcome.HasInfo {
		return probeReport{}, probeError(strings.Join(outcome.Problems, "; "))
	}
	report.Status, report.Reply = "identity", "0x0101"
	info := outcome.Info
	report.dumpProbeInfo = &info
	if opts.full {
		report.FullIdentity = fullIdentity(info.identity)
	}
	// Publish a fixed label only. The device may return a personalized name.
	switch strings.ToLower(strings.TrimSpace(outcome.Info.Name)) {
	case "body comp":
		report.Name, report.Model = "Body Comp", "WBS12"
	case "body smart":
		report.Name, report.Model = "Body Smart", "WBS13"
	case "body scan":
		report.Name, report.Model = "Body Scan", "WBS08"
	case "body cardio":
		report.Name, report.Model = "Body Cardio", "WBS04"
	case "body+":
		report.Name = "Body+"
	case "body":
		report.Name = "Body"
	default:
		report.Name = ""
		if scale.SleepCandidate(outcome.Info.Name, nil) {
			report.Model, report.Name = "WSM02", "Sleep"
		}
	}
	if report.Model == "WSM02" {
		report.Workflow = "undetermined"
		if report.FactoryState != nil && *report.FactoryState == 1 && (profile == scale.SharedWPPProfile || profile == "WSM02") {
			report.Workflow = "initial-onboarding"
		}
	}
	return report, nil
}
