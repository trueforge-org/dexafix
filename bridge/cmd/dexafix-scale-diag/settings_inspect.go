package main

import (
	"context"
	"io"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// runSelectedSettings reads one explicitly selected mat. An account key is optional.
// With --json or --output, the owner must supply a key file explicitly.
func runSelectedSettings(ctx context.Context, scan, selected scanner, candidate discovered, found discoveryReport, discoveryTime time.Duration, out, stderr io.Writer, outputPath string, asJSON bool, keyPath string, expect settingsExpect, nearby bool) int {
	var key string
	if keyPath != "" {
		loaded, err := loadSettingsKey(keyPath)
		if err != nil {
			return settingsFailure(stderr, "load the account key", err)
		}
		key = loaded
		defer func() { key = "" }()
	}
	backend, ok := selected.(scale.Backend)
	if !ok {
		io.WriteString(stderr, "WPP transport unavailable.\n")
		return 1
	}
	report := settingsReport{Selected: candidate, BeforeConnectMS: discoveryTime.Milliseconds(), CandidateCount: len(found.Devices)}
	report.Selected.deviceID = ""
	code := report.collect(ctx, backend, key, expect, nearby)
	if asJSON || outputPath != "" {
		if err := writeDiagnostic(out, outputPath, asJSON, report); err != nil {
			io.WriteString(stderr, "Could not write diagnostic report.\n")
			return 1
		}
		return code
	}
	report.writeText(out)
	return code
}
