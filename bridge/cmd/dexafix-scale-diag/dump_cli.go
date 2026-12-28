package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

type dumpFunc func(context.Context, string, dumpConfirmFunc, dumpOptions) (dumpReport, error)

var (
	errDumpConnectionClosed = errors.New("dump connection closed")
	errDumpQueueOverflow    = errors.New("dump frame queue overflow")
)

const dumpMailboxCapacity = 64

// dumpMailbox is a bounded, non-blocking handoff from the radio callback to
// RoundTrip. The callback never waits for a consumer or for link close.
type dumpMailbox struct {
	mu     sync.Mutex
	frames [][]byte
	limit  int
	err    error
	notify chan struct{}
}

func newDumpMailbox(limit int) *dumpMailbox {
	if limit < 1 {
		limit = 1
	}
	return &dumpMailbox{limit: limit, notify: make(chan struct{}, 1)}
}

func (m *dumpMailbox) signal() {
	select {
	case m.notify <- struct{}{}:
	default:
	}
}

func (m *dumpMailbox) push(frame []byte) {
	m.mu.Lock()
	if m.err == nil {
		if len(m.frames) >= m.limit {
			m.err = errDumpQueueOverflow
		} else {
			m.frames = append(m.frames, frame)
		}
	}
	m.mu.Unlock()
	m.signal()
}

func (m *dumpMailbox) fail(err error) {
	if err == nil {
		return
	}
	m.mu.Lock()
	if m.err == nil {
		m.err = err
	}
	m.mu.Unlock()
	m.signal()
}

func (m *dumpMailbox) drain() {
	m.mu.Lock()
	m.frames = nil
	m.mu.Unlock()
	select {
	case <-m.notify:
	default:
	}
}

func (m *dumpMailbox) next() ([]byte, error, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err, true
	}
	if len(m.frames) == 0 {
		return nil, nil, false
	}
	frame := m.frames[0]
	m.frames = m.frames[1:]
	return frame, nil, true
}

// wppDumpTransport is a minimal reply collector over one connected scale.
type wppDumpTransport struct {
	mailbox *dumpMailbox
	write   func(context.Context, []byte) error
	closed  <-chan struct{}
}

func (t *wppDumpTransport) isClosed() bool {
	select {
	case <-t.closed:
		return true
	default:
		return false
	}
}

func (t *wppDumpTransport) RoundTrip(ctx context.Context, packet []byte) ([][]byte, error) {
	t.mailbox.drain()
	if t.isClosed() {
		return nil, errDumpConnectionClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := t.write(ctx, packet); err != nil {
		return nil, err
	}
	requestCommand, _, requestValid := parseWPPFrame(packet)
	var out [][]byte
	for {
		frame, err, ok := t.mailbox.next()
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, frame)
			command, _, valid := parseWPPFrame(frame)
			if !valid {
				return out, nil
			}
			if command == dumpErrorCommand || (requestValid && requestCommand == dumpProbeCommand && command == probeChallengeCommand) {
				return out, nil
			}
			if requestValid && (requestCommand == dumpProbeCommand || requestCommand == dumpDebugMaskCommand) && command == requestCommand {
				return out, nil
			}
			if hasTLV(frame, dumpEndTLV) {
				return out, nil
			}
			continue
		}
		if t.isClosed() {
			return nil, errDumpConnectionClosed
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		select {
		case <-t.mailbox.notify:
		case <-t.closed:
			return nil, errDumpConnectionClosed
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func hasTLV(frame []byte, kind uint16) bool {
	command, payload, ok := parseWPPFrame(frame)
	if !ok {
		return false
	}
	tlvs, err := (scale.Frame{Command: command, Payload: payload}).TLVs()
	if err != nil {
		return false
	}
	for _, tlv := range tlvs {
		if tlv.Kind == kind {
			return true
		}
	}
	return false
}

func promptDumpConfirmation(ctx context.Context, in io.Reader, stderr io.Writer, c dumpConfirmation) bool {
	if c.Profile != "" {
		fmt.Fprintf(stderr, "Identity probe did not confirm the expected %s prerequisites.\n", c.Profile)
	} else {
		fmt.Fprintln(stderr, "Identity probe did not confirm a recognized dump profile.")
	}
	fmt.Fprintf(stderr, "Expected: name %q, bootloader %d, firmware %d, factory-state %d.\n",
		dumpExpectedName, dumpExpectedBootloader, dumpExpectedFirmware, dumpExpectedFactoryState)
	fmt.Fprintf(stderr, "Recognized profiles: %s.\n", dumpProfilesDescription())
	if c.Probe != nil {
		fmt.Fprintf(stderr, "Observed: %s.\n", c.Probe.ObservedSummary())
	}
	for _, detail := range c.Details {
		fmt.Fprintf(stderr, "- %s\n", detail)
	}
	fmt.Fprintln(stderr, "Continue anyway? [y/N] (default No):")
	line, err := readPromptLine(ctx, in, 16)
	if err != nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	default:
		return false
	}
}

func runDumpFlags(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer, scan scanner, dump dumpFunc) int {
	flags := flag.NewFlagSet("dump", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Usage = func() {}
	target := flags.String("target", "", "select from this scan by prompt")
	consent := flags.Bool("allow-os-pairing", false, "allow OS access controls to prompt for pairing")
	duration := flags.Duration("duration", defaultDuration, "BLE scan duration")
	resetMask := flags.Bool("reset-mask", false, "send a zero debug-mask reset after the dump")
	var rawOutputPath string
	flags.Func("raw-output", "save reassembled raw dump sections to a new file", func(path string) error {
		if path == "" {
			return errors.New("raw output path is required")
		}
		rawOutputPath = path
		return nil
	})
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(out, help)
		return 0
	} else if err != nil || flags.NArg() != 0 || *target != "prompt" || !*consent || *duration < time.Second || *duration > maxDuration {
		fmt.Fprint(stderr, help)
		return 2
	}
	discovered, err := discover(ctx, scan, *duration, false)
	if err != nil {
		return inspectFailure(stderr, err)
	}
	var prompt bytes.Buffer
	discovered.writeCandidates(&prompt)
	if len(discovered.Devices) == 0 {
		fmt.Fprint(stderr, prompt.String())
		return 1
	}
	fmt.Fprintln(&prompt, "Select a candidate number (or Ctrl+C to cancel):")
	if _, err = prompt.WriteTo(stderr); err != nil {
		return 1
	}
	selectionCtx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	choice, err := candidateNumber(selectionCtx, in)
	if selectionCtx.Err() != nil {
		return inspectFailure(stderr, selectionCtx.Err())
	}
	if err != nil || choice < 1 || choice > len(discovered.Devices) {
		fmt.Fprintln(stderr, "Invalid selection. No device was dumped.")
		return 2
	}
	stop()
	if discovered.Devices[choice-1].ModelHint == "WSM02" {
		fmt.Fprintln(stderr, "Sleep mats have no scale dump profile. Use probe instead.")
		return 1
	}
	if dump == nil {
		fmt.Fprintln(stderr, "dump transport unavailable")
		return 1
	}
	confirm := func(c dumpConfirmation) bool {
		return promptDumpConfirmation(ctx, in, stderr, c)
	}
	report, err := dump(ctx, discovered.Devices[choice-1].deviceID, confirm, dumpOptions{ResetMask: *resetMask})
	sections := report.takeRawSections()
	if err != nil {
		sections = nil
		if report.MaskRequest {
			fmt.Fprintln(out, report.Summary())
		}
		if errors.Is(err, errProbeChallenge) {
			fmt.Fprintln(stderr, "Dump stopped:", errProbeChallenge)
		} else {
			fmt.Fprintln(stderr, "Bluetooth dump failed.")
		}
		if report.MaskResetRequested && !report.MaskReset {
			fmt.Fprintln(stderr, "Debug mask reset was not acknowledged.")
		}
		return 1
	}
	fmt.Fprintln(out, report.Summary())
	exitCode := 0
	if !report.Skipped && !report.Accepted {
		exitCode = 1
	}
	if report.Accepted && rawOutputPath != "" {
		if err := saveRawCapture(rawOutputPath, sections); err != nil {
			fmt.Fprintln(stderr, "Could not write raw dump capture.")
			exitCode = 1
		}
	}
	sections = nil
	if report.MaskResetRequested && !report.MaskReset {
		fmt.Fprintln(stderr, "Debug mask reset was not acknowledged.")
		exitCode = 1
	}
	return exitCode
}
