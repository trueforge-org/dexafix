package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// probeReport is what the identity reply says about the kind of device. The address, the secret and
// the serial number in the reply are parsed past and never kept.
type probeReport struct {
	Status    string `json:"status"`
	Workflow  string `json:"workflow,omitempty"`
	Reply     string `json:"reply"`
	ModelHint string `json:"modelHint,omitempty"`
	Version   int    `json:"version"`
	Model     string `json:"model"` // from the reply, never from the service: two models share one
	Service   string `json:"service,omitempty"`
	*dumpProbeInfo
}

// probeError holds only text made here or in parseDumpProbeReplies, which is safe to print.
type probeError string

const errProbeChallenge probeError = "device requested authentication (WPP 0x0128); no identity returned"

func (e probeError) Error() string { return string(e) }

type probeOptions struct {
	hint  string
	sleep bool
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
