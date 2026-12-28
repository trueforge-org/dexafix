// Package radio gives the bridge the Bluetooth of the system it runs on. The order of the steps is
// in pkg/yow/bridge/ble and, for Bluetooth Classic, pkg/yow/bridge/classic; here are only the calls
// of each system's library: BlueZ over D-Bus on Linux, WinRT and CoreBluetooth through
// tinygo.org/x/bluetooth on Windows and macOS, and for Bluetooth Classic Winsock on Windows and
// IOBluetooth on macOS.
package radio

import (
	"context"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// Factory returns the backend for a new scan of a model (YOW's key). Bluetooth Classic, which the
// WS-30 and WS-50 need, is there on Linux, Windows and macOS.
func Factory(logf func(format string, args ...any)) func(model string) scale.Backend {
	return func(model string) scale.Backend {
		if p, ok := yowprofile.Lookup(model); ok && p.Classic() {
			return classicRadio(logf)
		}
		return lowEnergy(logf)
	}
}

// DiagnosticBackend is the Bluetooth LE backend for local diagnostics: its scan reports every device,
// not only what may be a scale, and it can connect to any of them. The bridge does not use it.
func DiagnosticBackend() scale.Backend { return unfiltered() }

var errClassic = &scale.Error{Kind: scale.ValueError,
	Message: "This bridge reaches Bluetooth LE scales only. A WS-30 or WS-50 needs YOW's bridge on macOS or Linux."}

type noClassic struct{}

func (noClassic) Scan(context.Context, func(scale.Candidate)) error { return errClassic }

func (noClassic) Connect(context.Context, string, func([]byte), func()) (scale.Transport, error) {
	return nil, errClassic
}
