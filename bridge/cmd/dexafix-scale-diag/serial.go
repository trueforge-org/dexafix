package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	serialPromptText       = "shell>"
	serialBaudDefault      = 1000000
	serialDefaultDuration  = 2 * time.Minute
	serialMaxDuration      = 10 * time.Minute
	serialDefaultAfterExit = 30 * time.Second
	serialMaxAfterExit     = 5 * time.Minute
	serialReadBuffer       = 4096
	serialTailLimit        = 128
)

var (
	serialReadSlice      = 100 * time.Millisecond
	serialCommandTimeout = 5 * time.Second
	serialCaptureLimit   = 8 << 20
	// openSerialPort is only used by the CLI; tests call runSerialCommand
	// with an explicit opener instead.
	openSerialPort = openPlatformSerial
)

// serialAllowList is the read-only shell subset used by --diagnose. Build 129
// stubs bt, dblib, pressure, raw_data, reset_ctx, spiflash, update, wftl and
// wifi, so they are omitted. Commands that change state are never listed.
var serialAllowList = []string{
	"help",
	"ls",
	"debug_mask get",
	"wlog get",
	"wlog dump",
	"bkp dump",
	"boot_trace print",
	"conso_log dump",
}

var serialSupportedBauds = []int{9600, 19200, 38400, 57600, 115200, 230400, 460800, 921600, 1000000}

// errSerialUnsupported is returned on platforms with no local serial backend.
var errSerialUnsupported = errors.New("local serial is unsupported on this platform")

// serialPort is the small part of a UART the diagnostic session needs.
// Reads are bounded by SetReadDeadline; implementations return
// os.ErrDeadlineExceeded when the deadline passes without data.
type serialPort interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	SetReadDeadline(time.Time) error
	Close() error
}

type serialOpenFunc func(path string, baud int) (serialPort, error)

type serialOptions struct {
	duration  time.Duration
	afterExit time.Duration
	diagnose  bool
	probe     bool
	baud      int
	output    string
	verbose   bool
}

type serialResult struct {
	Bytes          int
	Truncated      bool
	OutputErr      error
	LinkLost       bool
	Interrupted    bool
	PromptDetected bool
	Commands       []string
	WaitTimedOut   bool
	ProbeSent      bool
	ExitSent       bool
}

func serialBaudAllowed(baud int) bool {
	return slices.Contains(serialSupportedBauds, baud)
}

func serialCommandPlan(probe bool) []string {
	plan := append([]string(nil), serialAllowList...)
	if probe {
		plan = append(plan, "probe")
	}
	return plan
}

func runSerialCommand(ctx context.Context, args []string, out, stderr io.Writer, open serialOpenFunc) int {
	flags := flag.NewFlagSet("serial", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // Never echo raw arguments.
	flags.Usage = func() {}
	var opts serialOptions
	var portPath string
	var confirm bool
	flags.StringVar(&portPath, "port", "", "serial device path, such as /dev/ttyUSB0 or /dev/tty.usbserial-...")
	flags.BoolVar(&confirm, "confirm-uart", false, "confirm the wiring and 3.3V TTL levels, and accept opening the UART")
	flags.Func("output", "save the raw serial bytes verbatim to a new owner-only file", func(path string) error {
		if path == "" {
			return errors.New("output path is required")
		}
		opts.output = path
		return nil
	})
	flags.DurationVar(&opts.duration, "duration", serialDefaultDuration, "bound for the whole serial session")
	flags.DurationVar(&opts.afterExit, "after-exit", serialDefaultAfterExit, "passive capture after --diagnose sends exit")
	flags.BoolVar(&opts.diagnose, "diagnose", false, "wait for the shell prompt and send only the read-only allow-list, then exit")
	flags.BoolVar(&opts.probe, "probe", false, "with --diagnose, also send probe (prints device secret, MAC and MCU ID)")
	flags.IntVar(&opts.baud, "baud", serialBaudDefault, "UART baud rate (8N1, no flow control)")
	flags.BoolVar(&opts.verbose, "verbose", false, "write redacted progress to stderr")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(out, help)
		return 0
	} else if err != nil || flags.NArg() != 0 || portPath == "" || !confirm ||
		opts.duration < time.Second || opts.duration > serialMaxDuration ||
		opts.afterExit < 0 || opts.afterExit > serialMaxAfterExit ||
		(opts.probe && !opts.diagnose) || !serialBaudAllowed(opts.baud) {
		fmt.Fprint(stderr, help)
		return 2
	}

	fmt.Fprintln(stderr, "Experimental local UART mode. Expect 3.3V TTL; measure the pins before connecting and never connect 5V or RS-232.")
	fmt.Fprintln(stderr, "Raw serial output can contain identifiers or secrets; saved captures are owner-only and not redacted.")
	if opts.probe {
		fmt.Fprintln(stderr, "Warning: probe output can include the device secret, MAC and MCU ID.")
	}
	if !opts.diagnose {
		fmt.Fprintln(stderr, "Passive capture: no bytes are written to the mat. If attached for boot, the mat waits at shell> until exit or a power cycle; use --diagnose to send exit.")
	}

	// Create the capture file before opening the UART: once a boot shell is open it must be released.
	var output *os.File
	var err error
	if opts.output != "" {
		output, err = os.OpenFile(opts.output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			fmt.Fprintln(stderr, "Could not create output file. Use a new path; existing files are never overwritten.")
			return 1
		}
	}
	port, err := open(portPath, opts.baud)
	if err != nil {
		if output != nil {
			_ = output.Close()
			_ = os.Remove(opts.output)
		}
		if errors.Is(err, errSerialUnsupported) {
			fmt.Fprintln(stderr, "Local serial UART is unsupported on this platform.")
		} else {
			fmt.Fprintln(stderr, "Could not open serial port. Check --port, permissions and the wiring.")
		}
		return 1
	}
	defer port.Close()

	started := time.Now()
	var logf func(string)
	if opts.verbose {
		logf = func(message string) {
			fmt.Fprintf(stderr, "Serial [+%s]: %s\n", time.Since(started).Truncate(time.Millisecond), message)
		}
	} else {
		logf = func(string) {}
	}
	var sink io.Writer
	if output != nil {
		sink = output
	}
	result := runSerialSession(ctx, port, sink, opts, logf)
	if output != nil {
		closeErr := output.Close()
		result.OutputErr = errors.Join(result.OutputErr, closeErr)
	}
	summaryErr := writeSerialSummary(out, opts, result, time.Since(started))
	if summaryErr != nil {
		fmt.Fprintln(stderr, "Could not write serial summary.")
	}
	if summaryErr != nil || result.OutputErr != nil || result.Truncated || result.LinkLost || result.WaitTimedOut {
		return 1
	}
	return 0
}

// serialReader captures bytes (optionally to a file), bounds their total and
// tracks the end of the last output line for the shell> prompt.
type serialReader struct {
	port         serialPort
	out          io.Writer
	maxBytes     int
	total        int
	truncated    bool
	outputErr    error
	line         []byte
	lineOverflow bool
	linkLost     bool
	buf          [serialReadBuffer]byte
}

func (r *serialReader) clearLine() {
	r.line = r.line[:0]
	r.lineOverflow = false
}

func (r *serialReader) appendLine(data []byte) {
	for _, b := range data {
		if b == '\r' || b == '\n' {
			r.clearLine()
			continue
		}
		if len(r.line) < serialTailLimit {
			r.line = append(r.line, b)
		} else {
			r.lineOverflow = true
		}
	}
}

func (r *serialReader) promptAtEnd() bool {
	if r.lineOverflow {
		return false
	}
	return string(bytes.TrimRight(r.line, " \t")) == serialPromptText
}

func (r *serialReader) accept(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	remaining := r.maxBytes - r.total
	if remaining <= 0 {
		r.truncated = true
		return
	}
	if len(chunk) >= remaining {
		chunk = chunk[:remaining]
		r.truncated = true
	}
	r.total += len(chunk)
	r.appendLine(chunk)
	if r.out != nil {
		n, err := r.out.Write(chunk)
		if err == nil && n != len(chunk) {
			err = io.ErrShortWrite
		}
		if err != nil {
			r.outputErr = err
		}
	}
}

func (r *serialReader) applyTo(result *serialResult) {
	result.Bytes = r.total
	result.Truncated = r.truncated
	result.OutputErr = r.outputErr
	result.LinkLost = r.linkLost
}

type serialStopKind int

const (
	serialStopNone serialStopKind = iota
	serialStopDeadline
	serialStopCanceled
	serialStopLink
	serialStopResource
)

type serialWait struct {
	prompt bool
	stop   serialStopKind
}

func (r *serialReader) stopReason(ctx context.Context) serialStopKind {
	switch {
	case r.linkLost:
		return serialStopLink
	case r.outputErr != nil || r.truncated:
		return serialStopResource
	case ctx.Err() != nil:
		return serialStopCanceled
	default:
		return serialStopNone
	}
}

// waitUntil reads and captures until a prompt is seen, or the bound, context,
// output limit or link stops the wait.
func (r *serialReader) waitUntil(ctx context.Context, until time.Time, watchPrompt bool) serialWait {
	for {
		if stop := r.stopReason(ctx); stop != serialStopNone {
			return serialWait{stop: stop}
		}
		now := time.Now()
		if !now.Before(until) {
			return serialWait{stop: serialStopDeadline}
		}
		sliceEnd := now.Add(serialReadSlice)
		if sliceEnd.After(until) {
			sliceEnd = until
		}
		if err := r.port.SetReadDeadline(sliceEnd); err != nil {
			r.linkLost = true
			return serialWait{stop: serialStopLink}
		}
		n, err := r.port.Read(r.buf[:])
		if n > 0 {
			r.accept(r.buf[:n])
			if watchPrompt && r.promptAtEnd() {
				r.clearLine()
				if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
					r.linkLost = true
					return serialWait{prompt: true, stop: serialStopLink}
				}
				if r.outputErr != nil || r.truncated {
					return serialWait{prompt: true, stop: serialStopResource}
				}
				return serialWait{prompt: true, stop: serialStopNone}
			}
			if r.outputErr != nil || r.truncated {
				return serialWait{stop: serialStopResource}
			}
		}
		if err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				continue
			}
			r.linkLost = true
			return serialWait{stop: serialStopLink}
		}
	}
}

func sendSerial(port serialPort, text string) error {
	data := []byte(text)
	n, err := port.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	return err
}

func runSerialSession(ctx context.Context, port serialPort, out io.Writer, opts serialOptions, logf func(string)) serialResult {
	if logf == nil {
		logf = func(string) {}
	}
	if serialCaptureLimit < 1 {
		serialCaptureLimit = serialReadBuffer
	}
	r := &serialReader{port: port, out: out, maxBytes: serialCaptureLimit}
	deadline := time.Now().Add(opts.duration)
	var result serialResult

	if !opts.diagnose {
		r.waitUntil(ctx, deadline, false)
		r.applyTo(&result)
		result.Interrupted = ctx.Err() != nil
		return result
	}

	first := r.waitUntil(ctx, deadline, true)
	if first.prompt {
		result.PromptDetected = true
		logf("shell prompt detected")
	}
	timedOut := false
	if first.prompt && !r.linkLost {
		for _, command := range serialCommandPlan(opts.probe) {
			if r.linkLost || r.outputErr != nil || r.truncated || ctx.Err() != nil || !time.Now().Before(deadline) {
				break
			}
			logf("sending " + command)
			if err := sendSerial(port, command+"\r"); err != nil {
				r.linkLost = true
				break
			}
			result.Commands = append(result.Commands, command)
			if command == "probe" {
				result.ProbeSent = true
			}
			until := time.Now().Add(serialCommandTimeout)
			if until.After(deadline) {
				until = deadline
			}
			wait := r.waitUntil(ctx, until, true)
			if wait.stop == serialStopDeadline {
				timedOut = true
				break
			}
			if wait.stop != serialStopNone {
				break
			}
		}
	}
	if result.PromptDetected && !r.linkLost {
		logf("sending exit")
		if err := sendSerial(port, "exit\r"); err != nil {
			r.linkLost = true
		} else {
			result.ExitSent = true
		}
	}
	if result.ExitSent && opts.afterExit > 0 && ctx.Err() == nil && !r.linkLost && r.outputErr == nil && !r.truncated && time.Now().Before(deadline) {
		end := time.Now().Add(opts.afterExit)
		if end.After(deadline) {
			end = deadline
		}
		logf("capturing passively after exit")
		r.waitUntil(ctx, end, false)
	}

	r.applyTo(&result)
	result.WaitTimedOut = timedOut
	result.Interrupted = ctx.Err() != nil
	return result
}

func writeSerialSummary(out io.Writer, opts serialOptions, result serialResult, elapsed time.Duration) error {
	var text bytes.Buffer
	if opts.diagnose {
		fmt.Fprintln(&text, "Experimental UART serial diagnostic summary.")
	} else {
		fmt.Fprintln(&text, "Experimental UART passive capture summary (no bytes written to the mat).")
	}
	fmt.Fprintf(&text, "Captured: %d bytes in %s.\n", result.Bytes, elapsed.Truncate(time.Millisecond))
	if opts.output != "" {
		fmt.Fprintf(&text, "Raw capture file: %s (owner-only; bytes stored verbatim, metadata is this summary only).\n", opts.output)
	} else {
		fmt.Fprintln(&text, "Raw capture not saved (use --output PATH to keep it).")
	}
	if opts.diagnose {
		if result.PromptDetected {
			fmt.Fprintln(&text, "Shell prompt detected: yes.")
		} else {
			fmt.Fprintln(&text, "Shell prompt detected: no; no shell commands were sent.")
		}
		if len(result.Commands) > 0 {
			fmt.Fprintf(&text, "Read-only commands sent: %s.\n", strings.Join(result.Commands, ", "))
		} else if result.PromptDetected {
			fmt.Fprintln(&text, "Read-only commands sent: none.")
		}
		if result.ProbeSent {
			fmt.Fprintln(&text, "Probe was sent; its output may contain the device secret, MAC and MCU ID.")
		}
		if result.WaitTimedOut {
			fmt.Fprintln(&text, "A shell prompt did not return within the command bound; later commands were skipped.")
		}
		if result.ExitSent {
			fmt.Fprintln(&text, "Exit command sent to release startup.")
		} else if result.LinkLost {
			fmt.Fprintln(&text, "Exit command not sent: the serial link was lost first.")
		}
	}
	if result.OutputErr != nil {
		fmt.Fprintln(&text, "The output file could not be written completely; the capture is incomplete.")
	}
	if result.Truncated {
		fmt.Fprintf(&text, "Capture limit reached (%d bytes); later output was not captured.\n", serialCaptureLimit)
	}
	if result.LinkLost {
		fmt.Fprintln(&text, "The serial link closed or failed before the session ended.")
	}
	if result.Interrupted {
		fmt.Fprintln(&text, "Stopped by interrupt (SIGINT); the session did not run to its time bound.")
	}
	if !result.LinkLost && result.OutputErr == nil && !result.Truncated && !result.Interrupted && !result.WaitTimedOut {
		fmt.Fprintln(&text, "Session completed within its bounds.")
	}
	fmt.Fprintln(&text, "The raw serial output may contain identifiers or secrets; it is not redacted.")
	_, err := text.WriteTo(out)
	return err
}
