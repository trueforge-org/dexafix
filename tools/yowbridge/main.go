// Command yowbridge runs DexaFix's bridge without a window and without Bluetooth: the client and the
// agent of pkg/yow/bridge on a simulated scale over TCP (yowsim wpp). It is a developer tool, the
// counterpart of YOW's "python -m yow_bridge":
//
//	go run ./tools/yowbridge --scale 127.0.0.1:9000 --state-dir /tmp/bridge < invitation.json
//
// The invitation of the Firmware Bridge page, one line of JSON, is read from standard input.
// --resume reconnects with the stored pairing instead. An interrupt stops it, except during a
// firmware transfer.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	bridgeagent "github.com/trueforge-org/dexafix/pkg/yow/bridge/agent"
	bridgeclient "github.com/trueforge-org/dexafix/pkg/yow/bridge/client"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale/tcpscale"
)

const userAgent = "DexaFix-bridge/dev"

// exit is replaced by the test of main.
var exit = os.Exit

func main() {
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	// A hang-up can close what the log is written to: that must not end the program either.
	signal.Ignore(syscall.SIGPIPE)
	exit(run(os.Args[1:], os.Stdin, os.Stderr, signals))
}

// run is main without the process: it returns the exit code.
func run(args []string, stdin io.Reader, stderr io.Writer, signals <-chan os.Signal) int {
	logger := log.New(stderr, "", log.LstdFlags)
	flags := flag.NewFlagSet("yowbridge", flag.ContinueOnError)
	flags.SetOutput(stderr)
	home, _ := os.UserHomeDir() // "": relative to here
	address := flags.String("scale", "", "host:port of the simulated scale (yowsim wpp)")
	stateDir := flags.String("state-dir", filepath.Join(home, ".local", "share", "dexafix-bridge"), "where the pairing and the journal are kept")
	resume := flags.Bool("resume", false, "reconnect with the stored pairing")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *address == "" || flags.NArg() != 0 {
		logger.Print("--scale host:port is required, and there are no arguments")
		return 2
	}
	var client *bridgeclient.Client
	pairing, err := pair(*stateDir, *resume, stdin, stderr)
	if err == nil {
		client, err = bridgeclient.New(bridgeclient.Options{
			Agent:   bridgeagent.Config{StateDir: *stateDir, Backend: func(string) scale.Backend { return tcpscale.New(*address) }},
			Pairing: pairing, UserAgent: userAgent, Logf: logger.Printf,
		})
	}
	if err != nil {
		logger.Printf("Could not start: %v", err)
		return 1
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		// Why the server gave up is in the log; as YOW's bridge, the program then ends normally.
		_ = client.Run(context.Background())
	}()
	for {
		select {
		case <-done:
			return 0
		case <-signals:
			client.Stop() // refused during a firmware transfer
		}
	}
}

// pair returns the stored pairing, or pairs with the invitation on stdin and stores that.
func pair(dir string, resume bool, stdin io.Reader, stderr io.Writer) (bridgeclient.Pairing, error) {
	if resume {
		return bridgeclient.Load(dir)
	}
	fmt.Fprintln(stderr, "Paste the connection invitation from the Firmware Bridge page:")
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && line != "") {
		return bridgeclient.Pairing{}, err
	}
	invitation, err := bridgeclient.ParseInvitation([]byte(line))
	if err != nil {
		return bridgeclient.Pairing{}, err
	}
	pairing, err := bridgeclient.Exchange(context.Background(), nil, invitation, userAgent)
	if err != nil {
		return pairing, err
	}
	return pairing, bridgeclient.Save(dir, pairing)
}
