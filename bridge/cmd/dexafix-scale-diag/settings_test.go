package main

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale/tcpscale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/sleep"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/matwppsim"
)

func simulatedMat(t *testing.T, o matwppsim.Options) *tcpscale.Backend {
	t.Helper()
	mat, err := matwppsim.New(o)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- mat.Serve(ln) }()
	t.Cleanup(func() {
		_ = ln.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return tcpscale.New(ln.Addr().String())
}

func settings(t *testing.T, backend *tcpscale.Backend, extra ...string) (int, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	args := append([]string{"settings", "--target=prompt", "--allow-os-pairing", "--duration=1s"}, extra...)
	code := runCommand(context.Background(), args, strings.NewReader("1\n"), &out, &stderr, backend, nil)
	return code, out.String() + stderr.String()
}

func TestSettingsShowsWhatTheMatStoresAndChecksIt(t *testing.T) {
	backend := simulatedMat(t, matwppsim.Options{Firmware: 129})
	ctx := context.Background()
	session := sleep.New(sleep.Options{})
	if err := backend.Scan(ctx, func(c scale.Candidate) {
		transport, err := backend.Connect(ctx, c.DeviceID, session.Receive, session.Disconnected)
		if err != nil {
			t.Fatal(err)
		}
		session.Attach(transport)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Probe(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := session.SetServer(ctx, "mat.example.com", "https"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.SetWifi(ctx, "HomeNet", "password123"); err != nil {
		t.Fatal(err)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}

	code, text := settings(t, backend, "--expect-server=https://mat.example.com", "--expect-ssid=HomeNet")
	if code != 0 || strings.Count(text, "  OK") != 2 || !strings.Contains(text, "-48 dBm") || strings.Contains(text, "password123") {
		t.Fatalf("matching settings: %d\n%s", code, text)
	}
	code, text = settings(t, backend, "--expect-server=https://other.example.com")
	if code != 1 || !strings.Contains(text, `WRONG, expected "https://other.example.com"`) {
		t.Fatalf("another server: %d\n%s", code, text)
	}
}

func TestSettingsOfAMatThatCannotShowThem(t *testing.T) {
	for _, test := range []struct {
		name    string
		options matwppsim.Options
		want    string
	}{
		{"stock firmware", matwppsim.Options{}, "none, this is stock firmware"},
		{"account key stored", matwppsim.Options{Firmware: 129, Linked: true}, "asks for authentication"},
	} {
		t.Run(test.name, func(t *testing.T) {
			code, text := settings(t, simulatedMat(t, test.options))
			if code != 1 || !strings.Contains(text, test.want) {
				t.Fatalf("%d\n%s", code, text)
			}
		})
	}
	if code, _ := settings(t, simulatedMat(t, matwppsim.Options{}), "--full"); code != 2 {
		t.Fatal("--full must be refused")
	}
}
