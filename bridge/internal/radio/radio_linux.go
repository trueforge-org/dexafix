//go:build linux && !android

package radio

import (
	"context"

	"github.com/godbus/dbus/v5"

	bridgeble "github.com/trueforge-org/dexafix/pkg/yow/bridge/ble"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// Names are what the bridge tells the server about the Bluetooth of this system.
func Names() []string { return []string{"BlueZ GATT"} }

func lowEnergy(logf func(string, ...any)) scale.Backend {
	return &bridgeble.BlueZ{Logf: logf, Open: func(ctx context.Context) (bridgeble.Bus, error) {
		return openBus(ctx, func(opts ...dbus.ConnOption) (*dbus.Conn, error) { return dbus.ConnectSystemBus(opts...) })
	}}
}
