package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type fakeSerialPort struct {
	reads       [][]byte
	readErr     error
	onRead      func([]byte)
	writes      []string
	writeErr    error
	shortWrite  bool
	onWrite     func(*fakeSerialPort, string)
	deadline    time.Time
	deadlineErr error
	chunkErr    error
	closed      bool
}

func (f *fakeSerialPort) queue(text string) {
	f.reads = append(f.reads, []byte(text))
}

func (f *fakeSerialPort) Read(b []byte) (int, error) {
	if len(f.reads) > 0 {
		chunk := f.reads[0]
		if len(chunk) > len(b) {
			n := copy(b, chunk[:len(b)])
			f.reads[0] = chunk[len(b):]
			return n, nil
		}
		f.reads = f.reads[1:]
		n := copy(b, chunk)
		if f.onRead != nil {
			f.onRead(chunk)
		}
		if f.chunkErr != nil {
			err := f.chunkErr
			f.chunkErr = nil
			return n, err
		}
		return n, nil
	}
	if f.readErr != nil {
		return 0, f.readErr
	}
	wait := time.Until(f.deadline)
	if wait <= 0 {
		return 0, os.ErrDeadlineExceeded
	}
	timer := time.NewTimer(wait)
	<-timer.C
	return 0, os.ErrDeadlineExceeded
}

func (f *fakeSerialPort) Write(b []byte) (int, error) {
	f.writes = append(f.writes, string(b))
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	if f.onWrite != nil {
		f.onWrite(f, string(b))
	}
	if f.shortWrite && len(b) > 0 {
		return len(b) - 1, nil
	}
	return len(b), nil
}

func (f *fakeSerialPort) SetReadDeadline(t time.Time) error {
	if f.deadlineErr != nil {
		return f.deadlineErr
	}
	f.deadline = t
	return nil
}

func (f *fakeSerialPort) Close() error {
	f.closed = true
	return nil
}

func setSerialTiming(t *testing.T, slice, commandTimeout time.Duration) {
	t.Helper()
	oldSlice, oldTimeout := serialReadSlice, serialCommandTimeout
	serialReadSlice, serialCommandTimeout = slice, commandTimeout
	t.Cleanup(func() {
		serialReadSlice, serialCommandTimeout = oldSlice, oldTimeout
	})
}

func setSerialLimit(t *testing.T, limit int) {
	t.Helper()
	old := serialCaptureLimit
	serialCaptureLimit = limit
	t.Cleanup(func() { serialCaptureLimit = old })
}

func shellResponder(onExit func(*fakeSerialPort)) func(*fakeSerialPort, string) {
	return func(f *fakeSerialPort, s string) {
		if s == "exit\r" {
			f.queue("exit ack\r\nnetwork attempt\r\n")
			if onExit != nil {
				onExit(f)
			}
			return
		}
		command := strings.TrimSuffix(s, "\r")
		f.queue("run:" + command + "\r\nshell> ")
	}
}

func TestSerialCommandRequiresExplicitPortAndUartConfirmation(t *testing.T) {
	usage := [][]string{
		{"--confirm-uart"},
		{"--port=fake-port"},
		{"--port=fake-port", "--confirm-uart", "--duration=500ms"},
		{"--port=fake-port", "--confirm-uart", "--duration=11m"},
		{"--port=fake-port", "--confirm-uart", "--after-exit=-1s"},
		{"--port=fake-port", "--confirm-uart", "--after-exit=6m"},
		{"--port=fake-port", "--confirm-uart", "--probe"},
		{"--port=fake-port", "--confirm-uart", "--baud=12345"},
		{"--port=fake-port", "--confirm-uart", "extra"},
		{"--port=fake-port", "--confirm-uart", "--output="},
		{"--port=fake-port", "--confirm-uart", "--unknown"},
	}
	for _, args := range usage {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			opened := 0
			open := func(string, int) (serialPort, error) {
				opened++
				return &fakeSerialPort{}, nil
			}
			var out, stderr bytes.Buffer
			if code := runSerialCommand(context.Background(), args, &out, &stderr, open); code != 2 || out.Len() != 0 || !strings.Contains(stderr.String(), "Usage: dexafix-scale-diag scan") || opened != 0 {
				t.Fatalf("exit = %d, out = %q, stderr = %q, opened = %d", code, &out, &stderr, opened)
			}
		})
	}
	for _, args := range [][]string{{"--help"}, {"-h"}} {
		opened := 0
		var out, stderr bytes.Buffer
		code := runSerialCommand(context.Background(), args, &out, &stderr, func(string, int) (serialPort, error) {
			opened++
			return &fakeSerialPort{}, nil
		})
		if code != 0 || opened != 0 || stderr.Len() != 0 || !strings.Contains(out.String(), "serial --port=PATH --confirm-uart") || !strings.Contains(out.String(), "never connect 5V or RS-232") {
			t.Fatalf("exit = %d, out = %q, stderr = %q, opened = %d", code, &out, &stderr, opened)
		}
	}
}

func TestSerialCommandPlanIsReadOnlyAllowList(t *testing.T) {
	plan := serialCommandPlan(false)
	if len(plan) != len(serialAllowList) || len(plan) == 0 {
		t.Fatalf("plan = %v", plan)
	}
	for i, command := range serialAllowList {
		if plan[i] != command {
			t.Fatalf("plan[%d] = %q, want %q", i, plan[i], command)
		}
	}
	for _, forbidden := range []string{"bt", "dblib", "pressure", "raw_data", "reset_ctx", "spiflash", "update", "wftl", "wifi", "probe"} {
		for _, command := range plan {
			if command == forbidden {
				t.Fatalf("default plan unexpectedly contains %q", forbidden)
			}
		}
	}
	withProbe := serialCommandPlan(true)
	if len(withProbe) != len(plan)+1 || withProbe[len(withProbe)-1] != "probe" || len(serialAllowList) != len(plan) {
		t.Fatalf("probe plan = %v", withProbe)
	}
	for _, baud := range serialSupportedBauds {
		if !serialBaudAllowed(baud) {
			t.Fatalf("baud %d should be allowed", baud)
		}
	}
	if serialBaudAllowed(12345) {
		t.Fatal("baud 12345 should be rejected")
	}
}

func TestSerialPromptDetectionTracksOnlyShellPromptAtLineEnd(t *testing.T) {
	r := &serialReader{maxBytes: 1024}
	r.accept([]byte("boot\r\nshe"))
	if r.promptAtEnd() {
		t.Fatal("partial prompt detected")
	}
	r.accept([]byte("ll> "))
	if !r.promptAtEnd() {
		t.Fatal("prompt with trailing space not detected")
	}
	r.accept([]byte("x"))
	if r.promptAtEnd() {
		t.Fatal("text after prompt still detected as prompt")
	}
	r.accept([]byte("\r\nshell>\t"))
	if !r.promptAtEnd() {
		t.Fatal("prompt with tab not detected")
	}
	r.clearLine()
	if r.promptAtEnd() {
		t.Fatal("cleared line detected")
	}
	r.accept([]byte("junk\rshell>"))
	if !r.promptAtEnd() {
		t.Fatal("prompt after CR not detected")
	}
	r = &serialReader{maxBytes: 1024}
	r.accept([]byte(strings.Repeat("a", serialTailLimit+5)))
	r.accept([]byte("shell>"))
	if r.promptAtEnd() {
		t.Fatal("overflowed line detected as prompt")
	}
	r.accept([]byte("\n"))
	r.accept([]byte("shell>"))
	if !r.promptAtEnd() {
		t.Fatal("prompt after newline not detected")
	}
	r = &serialReader{maxBytes: 1024}
	r.accept(nil)
	if r.total != 0 || r.promptAtEnd() {
		t.Fatalf("empty accept changed state: %+v", r)
	}
}

func TestSerialDiagnoseReadsAllowListThenSendsExitAndCapturesPassively(t *testing.T) {
	setSerialTiming(t, 2*time.Millisecond, 200*time.Millisecond)
	fake := &fakeSerialPort{}
	fake.queue("boot log [SECRET-MARKER]\r\nshell> ")
	fake.onWrite = shellResponder(nil)
	path := filepath.Join(t.TempDir(), "wsm02-uart.log")
	var out, stderr bytes.Buffer
	open := func(portPath string, baud int) (serialPort, error) {
		if portPath != "fake-port" || baud != 1000000 {
			return nil, fmt.Errorf("unexpected open %q %d", portPath, baud)
		}
		return fake, nil
	}
	args := []string{"--port=fake-port", "--confirm-uart", "--diagnose", "--output=" + path, "--duration=1s", "--after-exit=1ms", "--verbose"}
	code := runSerialCommand(context.Background(), args, &out, &stderr, open)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q, out = %q", code, &stderr, &out)
	}
	if !fake.closed {
		t.Fatal("port not closed")
	}
	expectedWrites := make([]string, 0, len(serialAllowList)+1)
	for _, command := range serialAllowList {
		expectedWrites = append(expectedWrites, command+"\r")
	}
	expectedWrites = append(expectedWrites, "exit\r")
	if strings.Join(fake.writes, "|") != strings.Join(expectedWrites, "|") {
		t.Fatalf("writes = %q, want %q", fake.writes, expectedWrites)
	}
	var expected bytes.Buffer
	expected.WriteString("boot log [SECRET-MARKER]\r\nshell> ")
	for _, command := range serialAllowList {
		expected.WriteString("run:" + command + "\r\nshell> ")
	}
	expected.WriteString("exit ack\r\nnetwork attempt\r\n")
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, expected.Bytes()) {
		t.Fatalf("capture = %q, want %q (err %v)", data, expected.Bytes(), err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0600 {
			t.Fatalf("capture permissions = %o, want 600", mode)
		}
	}
	summary := out.String()
	for _, want := range []string{
		"Experimental UART serial diagnostic summary.",
		"Shell prompt detected: yes.",
		"Read-only commands sent: help, ls, debug_mask get, wlog get, wlog dump, bkp dump, boot_trace print, conso_log dump.",
		"Exit command sent to release startup.",
		"Session completed within its bounds.",
		"Raw capture file: " + path,
		"owner-only",
		"not redacted",
	} {
		if !strings.Contains(summary, want) {
			t.Fatalf("summary missing %q: %s", want, summary)
		}
	}
	if strings.Contains(summary, "probe") || strings.Contains(summary, "SECRET-MARKER") || strings.Contains(stderr.String(), "SECRET-MARKER") {
		t.Fatalf("unexpected secret or probe text: out=%s stderr=%s", summary, stderr.String())
	}
	for _, want := range []string{
		"Experimental local UART mode.",
		"3.3V TTL",
		"never connect 5V or RS-232",
		"Raw serial output can contain identifiers or secrets",
		"shell prompt detected",
		"sending help",
		"sending exit",
		"capturing passively after exit",
	} {
		if !strings.Contains(stderr.String(), want) {
			t.Fatalf("stderr missing %q: %s", want, stderr.String())
		}
	}
}

func TestSerialOutputFileIsNeverOverwrittenOrCreatedForAnOpenFailure(t *testing.T) {
	setSerialTiming(t, time.Millisecond, 10*time.Millisecond)
	t.Run("existing file stays intact", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "existing.log")
		if err := os.WriteFile(path, []byte("keep me"), 0600); err != nil {
			t.Fatal(err)
		}
		fake := &fakeSerialPort{}
		var out, stderr bytes.Buffer
		code := runSerialCommand(context.Background(), []string{"--port=fake-port", "--confirm-uart", "--output=" + path, "--duration=1s"}, &out, &stderr, func(string, int) (serialPort, error) { return fake, nil })
		data, err := os.ReadFile(path)
		if code != 1 || err != nil || string(data) != "keep me" || out.Len() != 0 || !strings.Contains(stderr.String(), "Could not create output file") {
			t.Fatalf("exit = %d, data = %q, out = %q, stderr = %q", code, data, &out, &stderr)
		}
		if fake.closed || len(fake.writes) != 0 {
			t.Fatalf("port opened before the capture file was created: closed=%v writes=%q", fake.closed, fake.writes)
		}
	})
	t.Run("missing parent directory", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing", "out.log")
		var out, stderr bytes.Buffer
		code := runSerialCommand(context.Background(), []string{"--port=fake-port", "--confirm-uart", "--output=" + path, "--duration=1s"}, &out, &stderr, func(string, int) (serialPort, error) { return &fakeSerialPort{}, nil })
		if code != 1 || !strings.Contains(stderr.String(), "Could not create output file") {
			t.Fatalf("exit = %d, stderr = %q", code, &stderr)
		}
	})
	t.Run("open failure creates no output", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			err  error
			want string
		}{
			{"unsupported", fmt.Errorf("wrapped: %w", errSerialUnsupported), "Local serial UART is unsupported on this platform."},
			{"generic", errors.New("private-device-detail"), "Could not open serial port. Check --port, permissions and the wiring."},
		} {
			t.Run(tc.name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "out.log")
				var out, stderr bytes.Buffer
				open := func(portPath string, baud int) (serialPort, error) {
					if portPath != "custom-port" || baud != 115200 {
						return nil, fmt.Errorf("unexpected open %q %d", portPath, baud)
					}
					return nil, tc.err
				}
				code := runSerialCommand(context.Background(), []string{"--port=custom-port", "--confirm-uart", "--baud=115200", "--output=" + path, "--duration=1s"}, &out, &stderr, open)
				if code != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), tc.want) || strings.Contains(stderr.String(), "private-device-detail") {
					t.Fatalf("exit = %d, out = %q, stderr = %q", code, &out, &stderr)
				}
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("output file was created: %v", err)
				}
			})
		}
	})
}

func TestSerialProbeIsOptInAndWarnsAboutSecrets(t *testing.T) {
	setSerialTiming(t, time.Millisecond, 50*time.Millisecond)
	fake := &fakeSerialPort{}
	fake.queue("shell> ")
	fake.onWrite = shellResponder(nil)
	var out, stderr bytes.Buffer
	args := []string{"--port=fake-port", "--confirm-uart", "--diagnose", "--probe", "--after-exit=0", "--duration=1s"}
	code := runSerialCommand(context.Background(), args, &out, &stderr, func(string, int) (serialPort, error) { return fake, nil })
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, &stderr)
	}
	last := fake.writes[len(fake.writes)-2:]
	if len(fake.writes) != len(serialAllowList)+2 || last[0] != "probe\r" || last[1] != "exit\r" {
		t.Fatalf("writes = %q", fake.writes)
	}
	summary := out.String()
	for _, want := range []string{
		"Probe was sent; its output may contain the device secret, MAC and MCU ID.",
		"Read-only commands sent: help, ls, debug_mask get, wlog get, wlog dump, bkp dump, boot_trace print, conso_log dump, probe.",
		"Raw capture not saved (use --output PATH to keep it).",
		"Session completed within its bounds.",
	} {
		if !strings.Contains(summary, want) {
			t.Fatalf("summary missing %q: %s", want, summary)
		}
	}
	if !strings.Contains(stderr.String(), "Warning: probe output can include the device secret, MAC and MCU ID.") {
		t.Fatalf("stderr = %q", &stderr)
	}
}

func TestSerialPassiveCaptureWritesNothingAndCompletes(t *testing.T) {
	setSerialTiming(t, 2*time.Millisecond, 20*time.Millisecond)
	fake := &fakeSerialPort{}
	fake.queue("passive log line\r\n")
	opts := serialOptions{duration: 10 * time.Millisecond}
	result := runSerialSession(context.Background(), fake, nil, opts, nil)
	if result.Bytes != len("passive log line\r\n") || result.Truncated || result.LinkLost || result.Interrupted || result.PromptDetected || len(result.Commands) != 0 || result.ExitSent || len(fake.writes) != 0 {
		t.Fatalf("result = %+v, writes = %q", result, fake.writes)
	}
	var summary bytes.Buffer
	if err := writeSerialSummary(&summary, opts, result, 10*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"passive capture summary (no bytes written to the mat)", "Raw capture not saved", "Session completed within its bounds."} {
		if !strings.Contains(summary.String(), want) {
			t.Fatalf("summary missing %q: %s", want, summary.String())
		}
	}
}

func TestSerialPassiveCaptureStopsOnInterruptAndSaysSo(t *testing.T) {
	setSerialTiming(t, 2*time.Millisecond, 20*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fake := &fakeSerialPort{}
	fake.queue("before cancel\r\n")
	fake.onRead = func([]byte) { cancel() }
	var out, stderr bytes.Buffer
	code := runSerialCommand(ctx, []string{"--port=fake-port", "--confirm-uart", "--duration=1s"}, &out, &stderr, func(string, int) (serialPort, error) { return fake, nil })
	if code != 0 || !strings.Contains(out.String(), "Stopped by interrupt (SIGINT)") || len(fake.writes) != 0 || !strings.Contains(stderr.String(), "Passive capture: no bytes are written to the mat.") {
		t.Fatalf("exit = %d, out = %q, stderr = %q, writes = %q", code, &out, &stderr, fake.writes)
	}
}

func TestSerialDiagnoseInterruptStillSendsExit(t *testing.T) {
	setSerialTiming(t, 2*time.Millisecond, 20*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fake := &fakeSerialPort{}
	fake.queue("boot\r\nshell> ")
	fake.onRead = func([]byte) { cancel() }
	result := runSerialSession(ctx, fake, nil, serialOptions{diagnose: true, duration: 100 * time.Millisecond}, nil)
	if !result.PromptDetected || !result.ExitSent || !result.Interrupted || len(result.Commands) != 0 || len(fake.writes) != 1 || fake.writes[0] != "exit\r" {
		t.Fatalf("result = %+v, writes = %q", result, fake.writes)
	}
}

func TestSerialDiagnoseWithoutPromptWritesNothing(t *testing.T) {
	setSerialTiming(t, 2*time.Millisecond, 20*time.Millisecond)
	fake := &fakeSerialPort{}
	fake.queue("boot logs only\r\n")
	opts := serialOptions{diagnose: true, duration: 10 * time.Millisecond}
	result := runSerialSession(context.Background(), fake, nil, opts, nil)
	if result.PromptDetected || len(result.Commands) != 0 || result.ExitSent || result.Bytes != len("boot logs only\r\n") || len(fake.writes) != 0 {
		t.Fatalf("result = %+v, writes = %q", result, fake.writes)
	}
	var summary bytes.Buffer
	if err := writeSerialSummary(&summary, opts, result, 10*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary.String(), "Shell prompt detected: no; no shell commands were sent.") || strings.Contains(summary.String(), "Exit command") {
		t.Fatalf("summary = %s", summary.String())
	}
}

func TestSerialCommandTimeoutSkipsLaterCommandsButSendsExit(t *testing.T) {
	setSerialTiming(t, 2*time.Millisecond, 5*time.Millisecond)
	fake := &fakeSerialPort{}
	fake.queue("shell> ")
	fake.onWrite = func(f *fakeSerialPort, s string) {
		if s == "exit\r" {
			f.queue("exit ack\r\n")
		}
	}
	var out, stderr bytes.Buffer
	args := []string{"--port=fake-port", "--confirm-uart", "--diagnose", "--after-exit=0", "--duration=1s"}
	code := runSerialCommand(context.Background(), args, &out, &stderr, func(string, int) (serialPort, error) { return fake, nil })
	if code != 1 || strings.Join(fake.writes, "|") != "help\r|exit\r" {
		t.Fatalf("exit = %d, writes = %q, stderr = %q", code, fake.writes, &stderr)
	}
	for _, want := range []string{
		"Read-only commands sent: help.",
		"A shell prompt did not return within the command bound; later commands were skipped.",
		"Exit command sent to release startup.",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("summary missing %q: %s", want, out.String())
		}
	}
}

func TestSerialLinkLossIsReportedWithoutClaimingExit(t *testing.T) {
	setSerialTiming(t, 2*time.Millisecond, 20*time.Millisecond)
	t.Run("link closes before prompt", func(t *testing.T) {
		fake := &fakeSerialPort{readErr: io.EOF}
		fake.queue("partial boot")
		opts := serialOptions{diagnose: true, duration: 50 * time.Millisecond}
		result := runSerialSession(context.Background(), fake, nil, opts, nil)
		if !result.LinkLost || result.PromptDetected || result.ExitSent || len(result.Commands) != 0 || len(fake.writes) != 0 {
			t.Fatalf("result = %+v, writes = %q", result, fake.writes)
		}
		var summary bytes.Buffer
		if err := writeSerialSummary(&summary, opts, result, time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(summary.String(), "The serial link closed or failed before the session ended.") || !strings.Contains(summary.String(), "Exit command not sent: the serial link was lost first.") || strings.Contains(summary.String(), "Exit command sent to release startup.") || strings.Contains(summary.String(), "Session completed") {
			t.Fatalf("summary = %s", summary.String())
		}
	})
	t.Run("write fails after prompt", func(t *testing.T) {
		fake := &fakeSerialPort{writeErr: errors.New("write failed")}
		fake.queue("shell> ")
		result := runSerialSession(context.Background(), fake, nil, serialOptions{diagnose: true, duration: 50 * time.Millisecond}, nil)
		if !result.PromptDetected || !result.LinkLost || result.ExitSent || len(result.Commands) != 0 || len(fake.writes) != 1 || fake.writes[0] != "help\r" {
			t.Fatalf("result = %+v, writes = %q", result, fake.writes)
		}
	})
	t.Run("link closes during passive capture after exit", func(t *testing.T) {
		fake := &fakeSerialPort{}
		fake.queue("shell> ")
		fake.onWrite = shellResponder(func(f *fakeSerialPort) {
			f.queue("network line\r\n")
			f.onRead = func([]byte) { f.readErr = io.EOF }
		})
		opts := serialOptions{diagnose: true, duration: 100 * time.Millisecond, afterExit: 50 * time.Millisecond}
		result := runSerialSession(context.Background(), fake, nil, opts, nil)
		if !result.ExitSent || !result.LinkLost || result.WaitTimedOut {
			t.Fatalf("result = %+v", result)
		}
		var summary bytes.Buffer
		if err := writeSerialSummary(&summary, opts, result, time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(summary.String(), "Exit command sent to release startup.") || !strings.Contains(summary.String(), "The serial link closed or failed before the session ended.") {
			t.Fatalf("summary = %s", summary.String())
		}
	})
}

func TestSerialCaptureLimitStopsAndReportsTruncated(t *testing.T) {
	setSerialTiming(t, 2*time.Millisecond, 20*time.Millisecond)
	setSerialLimit(t, 10)
	fake := &fakeSerialPort{}
	fake.queue("0123456789abcdefghij")
	path := filepath.Join(t.TempDir(), "limited.log")
	var out, stderr bytes.Buffer
	code := runSerialCommand(context.Background(), []string{"--port=fake-port", "--confirm-uart", "--output=" + path, "--duration=1s"}, &out, &stderr, func(string, int) (serialPort, error) { return fake, nil })
	data, err := os.ReadFile(path)
	if code != 1 || err != nil || string(data) != "0123456789" {
		t.Fatalf("exit = %d, data = %q, err = %v, out = %q", code, data, err, &out)
	}
	for _, want := range []string{"Capture limit reached (10 bytes); later output was not captured.", "Raw capture file: " + path} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("summary missing %q: %s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "Session completed within its bounds.") {
		t.Fatalf("summary claimed completion: %s", out.String())
	}
}

func TestSerialOutputWriteFailureIsReportedAndStopsCapture(t *testing.T) {
	setSerialTiming(t, 2*time.Millisecond, 20*time.Millisecond)
	fake := &fakeSerialPort{}
	fake.queue("data")
	result := runSerialSession(context.Background(), fake, brokenOutput{}, serialOptions{duration: 50 * time.Millisecond}, nil)
	if result.OutputErr == nil || result.Bytes != len("data") || result.LinkLost || result.Interrupted {
		t.Fatalf("result = %+v", result)
	}
	var summary bytes.Buffer
	if err := writeSerialSummary(&summary, serialOptions{}, result, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary.String(), "The output file could not be written completely; the capture is incomplete.") {
		t.Fatalf("summary = %s", summary.String())
	}
	r := &serialReader{maxBytes: 100}
	r.accept([]byte("abc"))
	if r.total != 3 || r.outputErr != nil {
		t.Fatalf("unexpected reader state: %+v", r)
	}
	r.out = shortWriter{}
	r.accept([]byte("d"))
	if !errors.Is(r.outputErr, io.ErrShortWrite) {
		t.Fatalf("short write error = %v", r.outputErr)
	}
	r = &serialReader{maxBytes: 1}
	r.accept([]byte("xy"))
	r.accept([]byte("z"))
	if r.total != 1 || !r.truncated {
		t.Fatalf("limit state = %+v", r)
	}
}

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	return len(p) - 1, nil
}

func TestSerialSummaryWriteFailureReturnsFailure(t *testing.T) {
	setSerialTiming(t, 2*time.Millisecond, 20*time.Millisecond)
	fake := &fakeSerialPort{}
	fake.queue("shell> ")
	fake.onWrite = shellResponder(nil)
	var stderr bytes.Buffer
	code := runSerialCommand(context.Background(), []string{"--port=fake-port", "--confirm-uart", "--diagnose", "--after-exit=0", "--duration=1s"}, brokenOutput{}, &stderr, func(string, int) (serialPort, error) { return fake, nil })
	if code != 1 || !strings.Contains(stderr.String(), "Could not write serial summary.") {
		t.Fatalf("exit = %d, stderr = %q", code, &stderr)
	}
}

func TestSerialPortFailuresAreReported(t *testing.T) {
	setSerialTiming(t, 2*time.Millisecond, 20*time.Millisecond)
	t.Run("deadline setup fails", func(t *testing.T) {
		fake := &fakeSerialPort{deadlineErr: errors.New("deadline failed")}
		result := runSerialSession(context.Background(), fake, nil, serialOptions{diagnose: true, duration: 20 * time.Millisecond}, nil)
		if !result.LinkLost || result.PromptDetected || len(fake.writes) != 0 {
			t.Fatalf("result = %+v, writes = %q", result, fake.writes)
		}
	})
	t.Run("link closes with prompt in the last bytes", func(t *testing.T) {
		fake := &fakeSerialPort{chunkErr: io.EOF}
		fake.queue("shell> ")
		result := runSerialSession(context.Background(), fake, nil, serialOptions{diagnose: true, duration: 20 * time.Millisecond}, nil)
		if !result.LinkLost || !result.PromptDetected || result.ExitSent || len(result.Commands) != 0 || len(fake.writes) != 0 {
			t.Fatalf("result = %+v, writes = %q", result, fake.writes)
		}
		var summary bytes.Buffer
		if err := writeSerialSummary(&summary, serialOptions{diagnose: true}, result, time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(summary.String(), "Exit command not sent: the serial link was lost first.") || !strings.Contains(summary.String(), "Read-only commands sent: none.") {
			t.Fatalf("summary = %s", summary.String())
		}
	})
	t.Run("short write is a link failure", func(t *testing.T) {
		port := &fakeSerialPort{shortWrite: true}
		if err := sendSerial(port, "help\r"); !errors.Is(err, io.ErrShortWrite) {
			t.Fatalf("sendSerial error = %v", err)
		}
	})
	t.Run("tiny capture limit is raised to one read buffer", func(t *testing.T) {
		setSerialLimit(t, 0)
		fake := &fakeSerialPort{}
		fake.queue("tiny")
		result := runSerialSession(context.Background(), fake, nil, serialOptions{duration: 5 * time.Millisecond}, nil)
		if result.Bytes != len("tiny") || result.Truncated {
			t.Fatalf("result = %+v", result)
		}
	})
}

func TestSerialCommandIsDispatchedByRunCommand(t *testing.T) {
	var out, stderr bytes.Buffer
	code := runCommand(context.Background(), []string{"serial", "--help"}, strings.NewReader(""), &out, &stderr, nil, nil)
	if code != 0 || stderr.Len() != 0 || !strings.Contains(out.String(), "serial --port=PATH --confirm-uart") {
		t.Fatalf("exit = %d, out = %q, stderr = %q", code, &out, &stderr)
	}
}
