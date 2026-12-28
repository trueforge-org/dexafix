// dexafix-scale-diag discovers BLE scales and can inspect standard GATT fields.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"sync"
	"time"

	"github.com/trueforge-org/dexafix/bridge/internal/radio"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

const (
	defaultDuration = 5 * time.Second
	maxDuration     = 15 * time.Second
	maxDevices      = 32
	maxHintBytes    = 64
	help            = `Usage: dexafix-scale-diag scan [--duration=5s] [--json]
       dexafix-scale-diag inspect --target=prompt --allow-os-pairing [--duration=5s] [--json] [--output PATH] [--verbose]
       dexafix-scale-diag dump --target=prompt --allow-os-pairing [--duration=5s] [--raw-output PATH] [--reset-mask]

Run only after confirming the scale is in Bluetooth lookup mode.
Dump first sends a read-only identity probe. Recognized profiles are WBS13
(name "Body Smart", bootloader 2, firmware 1311, factory-state 1) and WBS08
(name "Body Scan", bootloader 12, firmware 3201; factory-state is reported,
not required). If the probe matches a recognized profile and its required
checks pass, Dump continues without a prompt. If no profile matches, WBS13
factory-state differs or is absent, or the probe fails, it prompts on stderr
to continue; the default is No, and if declined the mask request is not sent.
If confirmed, Dump sends the debug-mask request (which may leave the scale's
debug state changed; no reset is sent unless --reset-mask is given) and reads
the diagnostic stream into memory. It reports framing checks, not
authenticity. Use --raw-output PATH to save
reassembled section bytes when the dump is accepted to a new file (owner-only,
never overwritten); the raw file may contain identifiers, session secrets or
other raw dump data, is written only on explicit request and is never printed
to stdout. Its format is "DXFDUMP1", a big-endian section count, then each
section's big-endian length and bytes. Use --reset-mask to send a zero
debug-mask reset (command 0x0117) on the same connection after the dump
attempt, including after a rejected or failed dump once the mask was sent,
with a fresh 5s timeout. Debug-state mask-reset only means the zero mask was
acknowledged, not that the original debug state was restored; exit is nonzero
if the reset is not acknowledged.
Scan does not connect or read. WBS13 and WBS08 names are hints only.
Inspect (Linux BlueZ and macOS CoreBluetooth) scans again, then asks for a
candidate number. On macOS, allow Bluetooth for the terminal or app if asked.
It reads standard Device Information and Battery fields only. The OS may
prompt to pair; you can decline. No firmware-specific diagnostics are used.
Use --output PATH to save the JSON report to a new file instead of stdout.
The file is created only when there is a report; existing files are not overwritten.
Use --verbose for redacted inspection progress on stderr.
Identifiers and raw names are omitted. Scan duration must be from 1s to 15s.
`
)

// scanner deliberately excludes the adapter's connection and transport methods.
type scanner interface {
	Scan(context.Context, func(scale.Candidate)) error
}

type discovered struct {
	ModelHint string `json:"modelHint"`
	RSSI      *int   `json:"rssi,omitempty"`
	deviceID  string // used only for in-process selection after this scan
}

type discoveryReport struct {
	Version   int          `json:"version"`
	Identity  string       `json:"identity"`
	Firmware  string       `json:"firmware"`
	Truncated bool         `json:"truncated"`
	Devices   []discovered `json:"devices"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	// The model key chooses the LE adapter, not which devices its scan returns.
	// Passing a nil logger keeps the adapter's names, addresses and errors off the terminal.
	var read gattReader
	if radio.GATTInspectionAvailable {
		read = radio.InspectGATT
	}
	code := runCommand(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr, radio.Factory(nil)("WBS13"), read)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, out, stderr io.Writer, radio scanner) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(out, help)
		return 0
	}
	if len(args) == 0 || args[0] != "scan" {
		fmt.Fprint(stderr, help)
		return 2
	}
	flags := flag.NewFlagSet("scan", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // Flag errors can echo input values.
	flags.Usage = func() {}
	duration := flags.Duration("duration", defaultDuration, "BLE scan duration")
	asJSON := flags.Bool("json", false, "write a JSON discovery report")
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(out, help)
		return 0
	} else if err != nil || flags.NArg() != 0 || *duration < time.Second || *duration > maxDuration {
		fmt.Fprint(stderr, help)
		return 2
	}

	report, err := discover(ctx, radio, *duration)
	switch {
	case errors.Is(err, context.Canceled):
		fmt.Fprintln(stderr, "Bluetooth scan canceled.")
	case errors.Is(err, context.DeadlineExceeded):
		fmt.Fprintln(stderr, "Bluetooth scan timed out.")
	case err != nil:
		fmt.Fprintln(stderr, "Bluetooth scan failed. Check that the adapter is on and accessible.")
	case report.write(out, *asJSON) != nil:
		fmt.Fprintln(stderr, "Could not write discovery report.")
	default:
		return 0
	}
	return 1
}

var modelHints = func() map[string]*regexp.Regexp {
	hints := make(map[string]*regexp.Regexp, 2)
	for _, key := range []string{"WBS13", "WBS08"} {
		if p, ok := yowprofile.Lookup(key); ok && p.Transport == yowprofile.BLE && p.NamePattern != "" {
			hints[key] = regexp.MustCompile(p.NamePattern)
		}
	}
	return hints
}()

func modelHint(name string) string {
	if len(name) <= maxHintBytes {
		for model, pattern := range modelHints {
			if pattern.MatchString(name) {
				return model
			}
		}
	}
	return "unknown"
}

func discover(ctx context.Context, radio scanner, duration time.Duration) (discoveryReport, error) {
	if err := ctx.Err(); err != nil {
		return discoveryReport{}, err
	}
	scanCtx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()
	report := discoveryReport{Version: 1, Identity: "unsupported", Firmware: "unsupported", Devices: []discovered{}}
	seen := make(map[string]int, maxDevices)
	var mu sync.Mutex
	err := radio.Scan(scanCtx, func(c scale.Candidate) {
		mu.Lock()
		defer mu.Unlock()
		if scanCtx.Err() != nil || c.DeviceID == "" || len(c.DeviceID) > maxHintBytes {
			return
		}
		index, known := seen[c.DeviceID]
		if !known {
			if len(report.Devices) == maxDevices {
				report.Truncated = true
				return
			}
			index = len(report.Devices)
			seen[c.DeviceID] = index
			report.Devices = append(report.Devices, discovered{})
		}
		// The adapter's ModelCandidate is a placeholder for BLE, not evidence of model.
		d := discovered{ModelHint: modelHint(c.Name), deviceID: c.DeviceID}
		if c.RSSI != nil && *c.RSSI >= -127 && *c.RSSI <= 20 {
			rssi := *c.RSSI
			d.RSSI = &rssi
		}
		report.Devices[index] = d
	})
	cancel()
	// Finish any callback already in flight before handing the result to the writer.
	mu.Lock()
	defer mu.Unlock()
	if ctx.Err() != nil {
		return discoveryReport{}, ctx.Err()
	}
	return report, err
}

func (r discoveryReport) write(out io.Writer, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(out).Encode(r)
	}
	var text bytes.Buffer
	fmt.Fprintln(&text, "BLE discovery. No connection or device reads; identity and firmware are unsupported.")
	r.writeCandidates(&text)
	_, err := text.WriteTo(out)
	return err
}

func (r discoveryReport) writeCandidates(text *bytes.Buffer) {
	if len(r.Devices) == 0 {
		fmt.Fprintln(text, "No scale candidates detected. Check that the scale is in lookup mode.")
	}
	for i, device := range r.Devices {
		fmt.Fprintf(text, "%d. model hint %s", i+1, device.ModelHint)
		if device.RSSI != nil {
			fmt.Fprintf(text, " (RSSI %d dBm)", *device.RSSI)
		}
		fmt.Fprintln(text)
	}
	if r.Truncated {
		fmt.Fprintf(text, "Results limited to %d devices.\n", maxDevices)
	}
}
