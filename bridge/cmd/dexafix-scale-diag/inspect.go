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
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/bridge/internal/radio"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

type gattReader func(context.Context, string, radio.GATTProgress) (radio.GATTReport, error)

func runCommand(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer, scan scanner, read gattReader) int {
	if len(args) > 0 && args[0] == "serial" {
		return runSerialCommand(ctx, args[1:], out, stderr, openSerialPort)
	}
	if len(args) > 0 && args[0] == "dump" {
		var backend scale.Backend
		if b, ok := scan.(scale.Backend); ok {
			backend = b
		}
		adapter := newBackendDump(backend)
		return runDumpFlags(ctx, args[1:], in, out, stderr, scan, func(ctx context.Context, id string, confirm dumpConfirmFunc, opts dumpOptions) (dumpReport, error) {
			adapter.setTarget(id)
			return adapter.runWithOptions(ctx, confirm, opts)
		})
	}
	if len(args) == 0 || (args[0] != "inspect" && args[0] != "gatt-layout" && args[0] != "probe" && args[0] != "settings") {
		return run(ctx, args, out, stderr, scan)
	}
	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	var opts probeOptions
	var sleepInspection bool
	if command == "inspect" {
		flags.BoolVar(&sleepInspection, "sleep", false, "read Sleep GATT metadata instead of standard fields")
	}
	if command == "probe" {
		flags.BoolVar(&opts.sleep, "sleep", false, "use the experimental Sleep identity request")
	}
	var expect settingsExpect
	var keyPath string
	var bridgeDir string
	var nearby bool
	if command == "settings" {
		flags.StringVar(&keyPath, "account-key-file", "", "local file with your mat's 32-character hexadecimal account key")
		flags.StringVar(&bridgeDir, "bridge-state-dir", "", "dexafix-bridge state folder whose pairing fetched the stored account key (default: the local bridge pairing, when present)")
		flags.StringVar(&expect.server, "expect-server", "", "the server set-up should have written, such as https://mat.example.com")
		flags.StringVar(&expect.ssid, "expect-ssid", "", "the Wi-Fi network set-up should have written")
		flags.BoolVar(&nearby, "nearby-networks", false, "include every named nearby 2.4 GHz SSID from the mat's scan")
	}
	var all bool
	if command != "inspect" {
		flags.BoolVar(&all, "all", false, "include all BLE candidates")
	}
	flags.SetOutput(io.Discard) // Never echo raw arguments.
	flags.Usage = func() {}
	target := flags.String("target", "", "select from this scan by prompt")
	consent := flags.Bool("allow-os-pairing", false, "allow OS access controls to prompt for pairing")
	duration := flags.Duration("duration", defaultDuration, "BLE scan duration")
	verbose := flags.Bool("verbose", false, "write redacted progress to stderr")
	full := flags.Bool("full", false, "emit raw values and the complete identity (development use)")
	asJSON := flags.Bool("json", false, "write a JSON inspection report")
	var outputPath string
	flags.Func("output", "save the JSON report to a new file instead of stdout", func(path string) error {
		if path == "" {
			return errors.New("output path is required")
		}
		outputPath = path
		return nil
	})
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(out, help)
		return 0
	} else if err != nil || flags.NArg() != 0 || *target != "prompt" || !*consent || *duration < time.Second || *duration > maxDuration ||
		(command == "settings" && (*full || ((*asJSON || outputPath != "") && keyPath == "" && !bridgePairingRequested(bridgeDir)))) {
		fmt.Fprint(stderr, help)
		return 2
	}
	if command == "inspect" && sleepInspection {
		r, ok := scan.(diagnosticRadio)
		if !ok || r.sleep == nil {
			return inspectFailure(stderr, radio.ErrGATTUnsupported)
		}
	} else if command == "inspect" && read == nil {
		return inspectFailure(stderr, radio.ErrGATTUnsupported)
	}
	started := time.Now()
	logProgress := func(message string) {
		label := command
		if command == "inspect" {
			label = "Inspect"
		}
		fmt.Fprintf(stderr, "%s [+%s]: %s\n", label, time.Since(started).Truncate(time.Millisecond), message)
	}
	if *verbose {
		if command == "inspect" {
			logProgress(fmt.Sprintf("scan: starting (%s, up to %s)", radio.GATTInspectionBackend, *duration))
		} else {
			logProgress(fmt.Sprintf("scan: starting (up to %s)", *duration))
		}
	}
	selectedRadio := scanMode(scan, all)
	discovered, err := discover(ctx, selectedRadio, *duration, *full)
	discovered.All = all
	if err != nil {
		return inspectFailure(stderr, err)
	}
	if *verbose {
		logProgress(fmt.Sprintf("scan: %d candidates listed", len(discovered.Devices)))
	}
	var prompt bytes.Buffer
	discovered.writeCandidates(&prompt)
	if len(discovered.Devices) == 0 {
		fmt.Fprint(stderr, prompt.String())
		return 1
	}
	fmt.Fprintln(&prompt, "The OS may prompt to pair; you can decline. Select a candidate number (or Ctrl+C to cancel):")
	if _, err = prompt.WriteTo(stderr); err != nil {
		return 1
	} // Never read if selection was not shown.
	selectionCtx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	choice, err := candidateNumber(selectionCtx, in)
	if selectionCtx.Err() != nil {
		return inspectFailure(stderr, selectionCtx.Err())
	}
	if err != nil || choice < 1 || choice > len(discovered.Devices) {
		fmt.Fprintln(stderr, "Invalid selection. No device was inspected.")
		return 2
	}
	stop()
	limit := 20 * time.Second
	if command == "probe" || command == "settings" {
		limit = time.Minute // a person may have to answer the system's pairing prompt
	}
	inspectCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	candidate := discovered.Devices[choice-1]
	var progress radio.GATTProgress
	if *verbose {
		selected := fmt.Sprintf("selected candidate %d", choice)
		if candidate.RSSI != nil {
			selected += fmt.Sprintf(" (RSSI %d dBm)", *candidate.RSSI)
		}
		logProgress(selected)
	}
	if sleepInspection {
		if candidate.ModelHint != "WSM02" {
			fmt.Fprintln(stderr, "No Sleep hint for this candidate. Use gatt-layout or probe; the shared service alone is ambiguous.")
			return 1
		}
		if *verbose {
			logProgress("discovering Sleep metadata; no WPP exchange")
		}
		result, err := scan.(diagnosticRadio).sleep(inspectCtx, candidate.deviceID, *full)
		if err != nil {
			return inspectFailure(stderr, err)
		}
		if err = writeDiagnostic(out, outputPath, *asJSON, result); err != nil {
			fmt.Fprintln(stderr, "Could not write diagnostic report.")
			return 1
		}
		if result.Status == "partial" || result.Status == "ambiguous" || result.Status == "incomplete" {
			return 1
		}
		return 0
	}
	if command == "settings" {
		if keyPath == "" && bridgePairingRequested(bridgeDir) {
			return runBridgeSettings(inspectCtx, selectedRadio, candidate, discovered, time.Since(started), out, stderr, outputPath, *asJSON, bridgeDir, expect, nearby)
		}
		return runSelectedSettings(inspectCtx, scan, selectedRadio, candidate, discovered, time.Since(started), out, stderr, outputPath, *asJSON, keyPath, expect, nearby)
	}
	if command != "inspect" {
		opts.hint = candidate.ModelHint
		opts.full = *full
		if *verbose {
			opts.log = logProgress
		}
		return runDiagnostic(inspectCtx, command, scan, selectedRadio, candidate.deviceID, out, stderr, outputPath, *asJSON, opts)
	}
	var diagnostics []inspectionEvent
	if *verbose || outputPath != "" {
		progress = func(item radio.GATTItem, outcome radio.GATTOutcome) {
			if *verbose {
				logProgress(fmt.Sprintf("%s: %s", item, outcome))
			}
			if outputPath != "" && len(diagnostics) < 64 {
				diagnostics = append(diagnostics, inspectionEvent{Item: item.String(), Outcome: outcome.String()})
			}
		}
	}
	report, err := read(inspectCtx, candidate.deviceID, progress)
	if err == nil {
		err = inspectCtx.Err()
	}
	if err == nil || report.DeviceInformation || report.BatteryService {
		var writeErr error
		if outputPath != "" {
			writeErr = saveInspection(outputPath, report, err != nil, diagnostics)
		} else {
			writeErr = writeInspection(out, *asJSON, report, err != nil)
		}
		if writeErr != nil {
			fmt.Fprintln(stderr, "Could not write inspection report.")
			if err == nil {
				return 1
			}
		}
	}
	if err != nil {
		return inspectFailure(stderr, err)
	}
	return 0
}

var errPromptLineTooLong = errors.New("prompt line too long")

// readPromptLine reads one small line byte by byte so that it never buffers
// past the newline. A later prompt on the same stream sees the following line.
// The process exits on cancellation; a blocked stdin read cannot block shutdown.
func readPromptLine(ctx context.Context, in io.Reader, limit int) (string, error) {
	if in == nil {
		return "", errors.New("input unavailable")
	}
	if limit < 1 {
		limit = 1
	}
	type result struct {
		line string
		err  error
	}
	answer := make(chan result, 1)
	go func() {
		var buf []byte
		one := make([]byte, 1)
		total := 0
		for {
			n, err := in.Read(one)
			if n > 0 {
				total++
				if total >= limit {
					answer <- result{err: errPromptLineTooLong}
					return
				}
				if one[0] == '\n' {
					answer <- result{line: string(buf)}
					return
				}
				buf = append(buf, one[0])
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					answer <- result{line: string(buf)}
					return
				}
				answer <- result{err: err}
				return
			}
		}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case got := <-answer:
		return got.line, got.err
	}
}

func candidateNumber(ctx context.Context, in io.Reader) (int, error) {
	line, err := readPromptLine(ctx, in, 16)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(line))
}

func inspectFailure(stderr io.Writer, err error) int {
	switch {
	case errors.Is(err, radio.ErrGATTUnsupported):
		fmt.Fprintln(stderr, "Standard GATT inspection is unsupported on this platform. Use scan for discovery only.")
	case errors.Is(err, radio.ErrGATTTarget):
		fmt.Fprintln(stderr, "Selected candidate is no longer available or is ambiguous. Scan again before inspecting.")
	case errors.Is(err, radio.ErrGATTDenied):
		fmt.Fprintln(stderr, "Bluetooth access denied; inspection stopped without retrying.")
	case errors.Is(err, context.Canceled):
		fmt.Fprintln(stderr, "Bluetooth inspection canceled.")
	case errors.Is(err, context.DeadlineExceeded):
		fmt.Fprintln(stderr, "Bluetooth inspection timed out.")
	default:
		fmt.Fprintln(stderr, "Bluetooth inspection failed. Check that the adapter and scale are available.")
	}
	return 1
}

type inspectionEvent struct {
	Item    string `json:"item"`
	Outcome string `json:"outcome"`
}

func writeDiagnostic(out io.Writer, path string, compact bool, report any) error {
	write := func(w io.Writer) error {
		enc := json.NewEncoder(w)
		if !compact && path == "" {
			enc.SetIndent("", "  ")
		}
		return enc.Encode(report)
	}
	if path != "" {
		return saveReport(path, write)
	}
	return write(out)
}

func saveInspection(path string, r radio.GATTReport, incomplete bool, diagnostics []inspectionEvent) error {
	return saveReport(path, func(w io.Writer) error {
		return writeInspectionJSON(w, r, inspectionStatus(r, incomplete), diagnostics)
	})
}

func saveReport(path string, write func(io.Writer) error) error {
	// Create the file only when there is a report, without following an
	// existing destination symlink or overwriting an existing file.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	writeErr := write(file)
	return errors.Join(writeErr, file.Close())
}

func writeInspectionJSON(out io.Writer, r radio.GATTReport, status string, diagnostics []inspectionEvent) error {
	return json.NewEncoder(out).Encode(struct {
		Version int    `json:"version"`
		Status  string `json:"status"`
		radio.GATTReport
		Diagnostics []inspectionEvent `json:"diagnostics,omitempty"`
	}{1, status, r, diagnostics})
}

func inspectionStatus(r radio.GATTReport, incomplete bool) string {
	status := "available"
	switch {
	case incomplete:
		status = "incomplete"
	case !r.DeviceInformation && !r.BatteryService:
		status = "unsupported"
	}
	return status
}

func writeInspection(out io.Writer, asJSON bool, r radio.GATTReport, incomplete bool) error {
	status := inspectionStatus(r, incomplete)
	if asJSON {
		return writeInspectionJSON(out, r, status, nil)
	}
	var text bytes.Buffer
	fmt.Fprintf(&text, "Standard GATT inspection: %s. Field availability below is for standard GATT only.\n", status)
	service := func(present bool) string {
		if present {
			return "present"
		}
		return "not exposed"
	}
	fmt.Fprintf(&text, "Device Information: %s\nBattery Service: %s\n", service(r.DeviceInformation), service(r.BatteryService))
	for _, field := range []struct{ label, value string }{
		{"Model", r.Model}, {"Firmware revision", r.Firmware}, {"Hardware revision", r.Hardware}, {"Software revision", r.Software},
	} {
		value := field.value
		if value == "" {
			value = "unavailable"
		}
		fmt.Fprintf(&text, "%s: %s\n", field.label, value)
	}
	if r.Battery == nil {
		fmt.Fprintln(&text, "Battery level: unavailable")
	} else {
		fmt.Fprintf(&text, "Battery level: %d%%\n", *r.Battery)
	}
	_, err := text.WriteTo(out)
	return err
}

func runDiagnostic(ctx context.Context, command string, scan, selectedRadio scanner, id string, out, stderr io.Writer, outputPath string, asJSON bool, opts probeOptions) int {
	var report any
	var err error
	if command == "gatt-layout" {
		r, ok := scan.(diagnosticRadio)
		if !ok || r.layout == nil {
			return inspectFailure(stderr, radio.ErrGATTUnsupported)
		}
		report, err = r.layout(ctx, id)
	} else {
		backend, ok := selectedRadio.(scale.Backend)
		if !ok {
			fmt.Fprintln(stderr, "WPP probe transport unavailable.")
			return 1
		}
		report, err = probeIdentity(ctx, backend, id, opts)
		if errors.Is(err, errProbeChallenge) && (asJSON || outputPath != "") {
			if writeDiagnostic(out, outputPath, asJSON, report) != nil {
				fmt.Fprintln(stderr, "Could not write diagnostic report.")
			}
		}
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		if errors.Is(err, radio.ErrGATTUnsupported) {
			fmt.Fprintln(stderr, "GATT layout discovery is unsupported on this platform.")
			return 1
		}
		if command == "probe" && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			// Only texts of our own: an error of the system can hold an address.
			var probe probeError
			var known *scale.Error
			switch {
			case errors.As(err, &probe):
				fmt.Fprintf(stderr, "WPP identity unavailable: %s.\n", probe)
			case errors.As(err, &known):
				fmt.Fprintf(stderr, "WPP identity unavailable: %s.\n", known.Message)
			default:
				fmt.Fprintln(stderr, "WPP identity unavailable. Check the services with gatt-layout, and allow pairing if asked.")
			}
			return 1
		}
		return inspectFailure(stderr, err)
	}
	if err := writeDiagnostic(out, outputPath, asJSON, report); err != nil {
		fmt.Fprintln(stderr, "Could not write diagnostic report.")
		return 1
	}
	return 0
}
