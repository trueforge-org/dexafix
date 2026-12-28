package main

import (
	"context"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// probeReport is what the identity reply says about the kind of device. The address, the secret and
// the serial number in the reply are parsed past and never kept.
type probeReport struct {
	Version int    `json:"version"`
	Model   string `json:"model"` // from the reply, never from the service: two models share one
	Service string `json:"service,omitempty"`
	dumpProbeInfo
}

// probeError holds only text made here or in parseDumpProbeReplies, which is safe to print.
type probeError string

func (e probeError) Error() string { return string(e) }

// probeIdentity sends the identity request, and nothing else, to the selected device.
func probeIdentity(ctx context.Context, backend scale.Backend, id string) (probeReport, error) {
	transport, link, err := connectWPP(ctx, backend, id)
	if err != nil {
		return probeReport{}, err
	}
	defer link.Close()
	outcome, err := probeDumpPrerequisites(ctx, transport)
	if err != nil {
		return probeReport{}, err
	}
	if !outcome.HasInfo {
		return probeReport{}, probeError(strings.Join(outcome.Problems, "; "))
	}
	report := probeReport{Version: 1, Model: modelHint(outcome.Info.Name), dumpProbeInfo: outcome.Info}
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
	for _, pair := range scale.WPPServices() {
		if pair.Profile == link.Info().WPPProfile {
			report.Service = pair.Service
		}
	}
	return report, nil
}
