//go:build darwin && !ios

package radio

import "context"

// Names are what the bridge tells the server about the Bluetooth of this system.
func Names() []string { return []string{"CoreBluetooth", "IOBluetooth"} }

const windows = false

// CoreBluetooth gives the longest write, not the MTU: the ATT header is 3 bytes more.
const mtuHeader = 3

// Pair is never asked for: CoreBluetooth pairs by itself when a protected characteristic is used.
func (p *peripheral) Pair(context.Context) error { return nil }
