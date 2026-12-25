//go:build darwin && !ios

package radio

import (
	"context"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// Names are what the bridge tells the server about the Bluetooth of this system.
func Names() []string { return []string{"CoreBluetooth"} }

const windows = false

// CoreBluetooth gives the longest write, not the MTU: the ATT header is 3 bytes more.
const mtuHeader = 3

// Pair is never asked for: CoreBluetooth pairs by itself when a protected characteristic is used.
func (p *peripheral) Pair(context.Context) error { return nil }

func classicRadio(func(string, ...any)) scale.Backend { return noClassic{} }
