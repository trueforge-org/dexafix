// dexafix-scale-diag discovers BLE peripherals and inspects GATT and WPP identity.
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
	"slices"
	"strings"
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
	help            = `Usage: dexafix-scale-diag scan [--all] [--full] [--duration=5s] [--json]
       dexafix-scale-diag gatt-layout --target=prompt --allow-os-pairing [--all] [--duration=5s] [--json] [--output PATH] [--verbose]
       dexafix-scale-diag probe [--sleep] [--full] --target=prompt --allow-os-pairing [--all] [--duration=5s] [--json] [--output PATH] [--verbose]
       dexafix-scale-diag settings [--expect-server=URL] [--expect-ssid=NAME] [--account-key-file=FILE] [--bridge-state-dir=DIR] [--nearby-networks] [--json] [--output=FILE] --target=prompt --allow-os-pairing [--all] [--duration=5s] [--verbose]
       dexafix-scale-diag inspect [--sleep] [--full] --target=prompt --allow-os-pairing [--duration=5s] [--json] [--output PATH] [--verbose]
       dexafix-scale-diag dump --target=prompt --allow-os-pairing [--duration=5s] [--raw-output PATH] [--reset-mask]
       dexafix-scale-diag serial --port=PATH --confirm-uart [--diagnose] [--probe] [--baud=1000000] [--duration=2m] [--after-exit=30s] [--output PATH] [--verbose]

Use only with your own device in Bluetooth lookup mode.
--all lists unfiltered BLE candidates (up to 32); no names or addresses.
Gatt-layout discovers service and characteristic UUIDs without reading values.
Probe requests WPP identity only. It never sets a mask or starts a dump.
Inspect --sleep reports GATT roles, read lengths, recognized semaphore state
and service-data format. It sends no WPP commands. --full additionally emits
raw characteristic bytes and the decoded identifier; probe --full adds the
complete identity (MAC, secret, rescue version); scan --full adds raw names
and addresses. Without --full these are omitted so a shared report stays clean.
Probe --sleep adds the extra identity TLV observed during Sleep setup on firmware
6251. Only for a known Sleep mat; no automatic retry or transport switch.
Settings is for your own Sleep mat. It reads BLE link and WPP GATT metadata,
firmware/hardware/bootloader/rescue/factory state, stored server and saved
Wi-Fi name, and the mat's Wi-Fi scan summary, comparing with --expect-server
and --expect-ssid. It writes nothing. A mat that stored an account key asks
for authentication and shows nothing more unless the owner supplies
--account-key-file, or the local dexafix-bridge pairing is present (or
--bridge-state-dir names it): the pairing asks the server, read-only, for the
registered mat's stored account key, which is used in memory only and never
displayed or logged. Nearby networks are counted and only the saved SSID is
shown unless --nearby-networks is given. Scan results are not a current link
check. The mat does not expose post-boot logs, leases, gateway, DNS or TLS
status, or an automatic sync history. --json and --output require a key source
and save the private report to a new owner-only file. No join, reset or change
is sent.
Both rescan and prompt for one device. The OS may pair. Do not select an
unidentified device. Use --json for compact JSON or --output for a new file.
Probe and dump stop on an authentication challenge (0x0128).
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
Scan does not connect or read. WBS13, WBS08 and WSM02 names are hints only.
Inspect (Linux BlueZ and macOS CoreBluetooth) scans again, then asks for a
candidate number. On macOS, allow Bluetooth for the terminal or app if asked.
It reads standard Device Information and Battery fields only. The OS may
prompt to pair; you can decline. No firmware-specific diagnostics are used.
Use --output PATH to save the JSON report to a new file instead of stdout.
The file is created only when there is a report; existing files are not overwritten.
Use --verbose for redacted inspection progress on stderr.
Identifiers and raw names are omitted. Scan duration must be from 1s to 15s.
Serial is an explicit, experimental local UART mode for your own WSM02 Sleep mat.
It opens only the named --port (no auto-detection) after --confirm-uart, so check
the wiring first: 3.3V TTL is expected, never connect 5V or RS-232. Build 129
statically contains a local shell; retail pinout and physical access are not
verified. Passive capture is the default and writes nothing to the mat.
Start it before the mat boots to capture boot output and see the prompt.
--diagnose waits for the shell> prompt, sends only read-only commands one at a
time (help, ls, debug_mask get, wlog get, wlog dump, bkp dump, boot_trace print,
conso_log dump), then sends exit to release startup; --probe also sends probe,
which can print the device secret, MAC and MCU ID. No-op build 129 commands and
commands that change state are not sent. --duration bounds the whole session and
--after-exit bounds passive capture after exit (0 disables it). Ctrl+C stops the
session; in --diagnose exit is still attempted when the prompt was seen.
--output saves the raw bytes verbatim to a new owner-only file (0600, never
overwritten); only a summary is printed, and the raw log may contain identifiers
or secrets and is not redacted. Supported on Linux and macOS; Windows reports
unsupported. --baud accepts 9600, 19200, 38400, 57600, 115200, 230400, 460800,
921600 or 1000000 (8N1, no flow control).
`
)

// scanner deliberately excludes the adapter's connection and transport methods.
type scanner interface {
	Scan(context.Context, func(scale.Candidate)) error
}

// Keep the normal filtered scanner for dump. An explicit --all selects the
// unfiltered backend for both discovery and the subsequent connection.
type diagnosticRadio struct {
	scale.Backend
	all    scale.Backend
	layout func(context.Context, string) (radio.LayoutReport, error)
	sleep  func(context.Context, string, bool) (radio.SleepReport, error)
}

func scanMode(s scanner, all bool) scanner {
	if r, ok := s.(diagnosticRadio); ok && all {
		return r.all
	}
	return s
}

type discovered struct {
	NamePresent bool     `json:"namePresent,omitempty"`
	Services    []string `json:"knownServices,omitempty"`
	ModelHint   string   `json:"modelHint"`
	RSSI        *int     `json:"rssi,omitempty"`
	Name        string   `json:"name,omitempty"`    // only with --full
	Address     string   `json:"address,omitempty"` // only with --full
	deviceID    string   // used only for in-process selection after this scan
}

type discoveryReport struct {
	Version      int          `json:"version"`
	All          bool         `json:"all,omitempty"`
	Observations int          `json:"observations,omitempty"`
	Identity     string       `json:"identity"`
	Firmware     string       `json:"firmware"`
	Truncated    bool         `json:"truncated"`
	Devices      []discovered `json:"devices"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	// The model key chooses the LE adapter, not which devices its scan returns.
	// Passing a nil logger keeps the adapter's names, addresses and errors off the terminal.
	var read gattReader
	if radio.GATTInspectionAvailable {
		read = radio.InspectGATT
	}
	adapters := diagnosticRadio{
		Backend: radio.Factory(nil)("WBS13"),
		all:     radio.DiagnosticBackend(),
		layout:  radio.InspectLayout,
		sleep:   radio.InspectSleep,
	}
	code := runCommand(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr, adapters, read)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, out, stderr io.Writer, scan scanner) int {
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
	all := flags.Bool("all", false, "include all BLE advertisements")
	duration := flags.Duration("duration", defaultDuration, "BLE scan duration")
	asJSON := flags.Bool("json", false, "write a JSON discovery report")
	full := flags.Bool("full", false, "include raw advertised names and addresses")
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(out, help)
		return 0
	} else if err != nil || flags.NArg() != 0 || *duration < time.Second || *duration > maxDuration {
		fmt.Fprint(stderr, help)
		return 2
	}

	report, err := discover(ctx, scanMode(scan, *all), *duration, *full)
	report.All = *all
	switch {
	case errors.Is(err, radio.ErrGATTDenied):
		fmt.Fprintln(stderr, "Bluetooth access denied. Allow Bluetooth for this terminal or app in system settings.")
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

func discover(ctx context.Context, radio scanner, duration time.Duration, full bool) (discoveryReport, error) {
	if err := ctx.Err(); err != nil {
		return discoveryReport{}, err
	}
	scanCtx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()
	report := discoveryReport{Version: 1, Identity: "unsupported", Firmware: "unsupported", Devices: []discovered{}}
	pairs := scale.WPPServices()
	seen := make(map[string]int, maxDevices)
	var mu sync.Mutex
	err := radio.Scan(scanCtx, func(c scale.Candidate) {
		mu.Lock()
		defer mu.Unlock()
		if scanCtx.Err() != nil || c.DeviceID == "" || len(c.DeviceID) > maxHintBytes {
			return
		}
		report.Observations++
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
		d := report.Devices[index]
		d.deviceID = c.DeviceID
		d.NamePresent = d.NamePresent || c.NamePresent
		// Raw name and address only in full mode, for development use.
		if full {
			if c.Name != "" {
				d.Name = c.Name
			}
			d.Address = c.DeviceID
		}
		// Only report known service UUIDs, never arbitrary advertisement data.
		for _, pair := range pairs {
			if !slices.Contains(d.Services, pair.Service) && slices.ContainsFunc(c.AdvertisedServices, func(u string) bool { return strings.EqualFold(u, pair.Service) }) {
				d.Services = append(d.Services, pair.Service)
			}
		}
		if scale.SleepCandidate(c.Name, d.Services) {
			d.ModelHint = "WSM02"
		} else if hint := modelHint(c.Name); d.ModelHint == "" || hint != "unknown" {
			d.ModelHint = hint
		}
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
	if r.All {
		fmt.Fprintf(text, "%d BLE observations, %d listed devices.\n", r.Observations, len(r.Devices))
	}
	if len(r.Devices) == 0 {
		if r.All {
			fmt.Fprintln(text, "No BLE advertisements reported by the adapter.")
		} else {
			fmt.Fprintln(text, "No scale candidates or Sleep mats detected. Try scan --all.")
		}
	}
	for i, device := range r.Devices {
		fmt.Fprintf(text, "%d. model hint %s", i+1, device.ModelHint)
		if device.RSSI != nil {
			fmt.Fprintf(text, " (RSSI %d dBm)", *device.RSSI)
		}
		switch {
		case device.Name != "":
			fmt.Fprintf(text, " name %q", device.Name)
		case r.All && device.NamePresent:
			fmt.Fprint(text, " (name redacted)")
		}
		fmt.Fprintln(text)
		if device.Address != "" {
			fmt.Fprintf(text, "   Address: %s\n", device.Address)
		}
		if len(device.Services) > 0 {
			fmt.Fprintf(text, "   Known services: %s\n", strings.Join(device.Services, ", "))
		}
	}
	if r.Truncated {
		fmt.Fprintf(text, "Results limited to %d devices.\n", maxDevices)
	}
}
