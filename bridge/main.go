// Command dexafix-bridge is DexaFix's bridge: a small window on the computer next to a scale, which
// talks to the scale over Bluetooth and to the DexaFix server over one WebSocket. Paste the
// invitation of the scale's set-up page into it; the set-up itself stays in the browser.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/trueforge-org/dexafix/bridge/internal/app"
	"github.com/trueforge-org/dexafix/bridge/internal/power"
	"github.com/trueforge-org/dexafix/bridge/internal/radio"
	"github.com/trueforge-org/dexafix/bridge/internal/ui"
)

// version is set when the program is built: -ldflags "-X main.version=v1.2.3".
var version = "dev"

func main() {
	stateDir := flag.String("state-dir", defaultStateDir(), "where the pairing and the journal are kept")
	show := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *show {
		fmt.Println(version)
		return
	}

	changed := make(chan struct{}, 1)
	// The log has no secrets. Without a console (Windows) it is only in the window.
	logger := log.New(os.Stderr, "", log.LstdFlags)
	if err := app.KeepCrashLog(*stateDir); err != nil {
		logger.Print("A crash will leave no crash.log: ", err)
	}
	// The Bluetooth layer logs into the window too: a program started without a terminal has no other
	// place. It logs only once the app runs commands, so bridge is set by then.
	var bridge *app.App
	bridge = app.New(app.Options{
		StateDir: *stateDir, Version: version,
		Backend:   radio.Factory(func(format string, args ...any) { bridge.Logf(format, args...) }),
		Backends:  radio.Names(),
		KeepAwake: power.KeepAwake,
		Print:     func(line string) { logger.Print(line) },
		Changed: func() {
			select {
			case changed <- struct{}{}:
			default:
			}
		},
	})

	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	// A hang-up can close what the log is written to: that must not end the program either.
	signal.Ignore(syscall.SIGPIPE)
	go func() {
		for range signals {
			if bridge.Close() { // refused during a firmware update
				bridge.Shutdown()
				os.Exit(0)
			}
		}
	}()

	go bridge.Start()
	ui.Run(bridge, version, changed)
}

// defaultStateDir is the program's folder among the user's settings.
func defaultStateDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		log.Print("No settings folder, keeping the pairing here: ", err)
		dir = "."
	}
	return filepath.Join(dir, "dexafix-bridge")
}
