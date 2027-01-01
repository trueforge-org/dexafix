package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/sleep"
)

// settingsExpect is what set-up should have written. An empty field is shown and not checked.
type settingsExpect struct {
	server string // scheme and host, such as https://mat.example.com
	ssid   string
}

// runSettings reads what a Sleep mat reports of its stored settings. It writes nothing to the mat.
// It returns 1 when a setting differs from what was expected or could not be read.
func runSettings(ctx context.Context, backend scale.Backend, id string, out, stderr io.Writer, expect settingsExpect) int {
	session := sleep.New(sleep.Options{})
	transport, err := backend.Connect(ctx, id, session.Receive, session.Disconnected)
	if err != nil {
		// An error of the system can hold an address.
		fmt.Fprintln(stderr, "Could not connect to the mat.")
		return 1
	}
	session.Attach(transport)
	defer func() { _ = session.Close() }()

	identity, err := session.Probe(ctx)
	if errors.Is(err, sleep.ErrLinkedToWithings) {
		fmt.Fprintln(out, "The mat asks for authentication (0x0128): it has stored an account key.")
		fmt.Fprintln(out, "In this state it does not show its settings. Nothing else was read.")
		return 1
	}
	if err != nil {
		return settingsFailure(stderr, "read the identity", err)
	}

	code := 0
	verdict := func(got, want string) string {
		switch want {
		case "":
			return ""
		case got:
			return "  OK"
		}
		code = 1
		return fmt.Sprintf("  WRONG, expected %q", want)
	}
	fmt.Fprintf(out, "Firmware:      %d\n", identity.FirmwareVersion)
	fmt.Fprintf(out, "Bootloader:    %d\n", identity.BootloaderVersion)
	if identity.FactoryState != nil {
		fmt.Fprintf(out, "Factory state: %d\n", *identity.FactoryState)
	}

	server, err := session.ReadServer(ctx)
	switch {
	case errors.Is(err, sleep.ErrServerUnsupported):
		code = 1
		fmt.Fprintln(out, "Server:        none, this is stock firmware  WRONG")
	case err != nil:
		return settingsFailure(stderr, "read the server", err)
	default:
		got := "not set"
		if server.Host != nil {
			got = server.Transport + "://" + *server.Host
		}
		fmt.Fprintf(out, "Server:        %q%s\n", got, verdict(got, expect.server))
	}

	wifi, err := session.WifiScan(ctx)
	if err != nil {
		return settingsFailure(stderr, "read the Wi-Fi settings", err)
	}
	fmt.Fprintf(out, "Saved Wi-Fi:   %q%s\n", wifi.CurrentSSID, verdict(wifi.CurrentSSID, expect.ssid))
	signal := "not seen by the mat"
	for _, network := range wifi.Networks {
		if wifi.CurrentSSID != "" && network.SSID == wifi.CurrentSSID {
			signal = fmt.Sprintf("%d dBm, %s", network.RSSI, network.Security)
			break
		}
	}
	fmt.Fprintf(out, "Wi-Fi signal:  %s\n", signal)
	fmt.Fprintln(out, "Cannot be read back: Wi-Fi password, account key, user id.")
	return code
}

func settingsFailure(stderr io.Writer, step string, err error) int {
	// Only texts of our own: an error of the system can hold an address.
	var known *scale.Error
	if errors.As(err, &known) {
		fmt.Fprintf(stderr, "Could not %s: %s.\n", step, known.Message)
	} else {
		fmt.Fprintf(stderr, "Could not %s.\n", step)
	}
	return 1
}
