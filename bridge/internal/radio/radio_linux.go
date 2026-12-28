//go:build linux && !android

package radio

import (
	"context"

	"github.com/godbus/dbus/v5"

	bridgeble "github.com/trueforge-org/dexafix/pkg/yow/bridge/ble"
	bridgeclassic "github.com/trueforge-org/dexafix/pkg/yow/bridge/classic"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// Names are what the bridge tells the server about the Bluetooth of this system.
func Names() []string { return []string{"BlueZ GATT", "BlueZ RFCOMM"} }

func systemBus(ctx context.Context) (*bus, error) {
	return openBus(ctx, func(opts ...dbus.ConnOption) (*dbus.Conn, error) { return dbus.ConnectSystemBus(opts...) })
}

func lowEnergy(logf func(string, ...any)) scale.Backend {
	return &bridgeble.BlueZ{Logf: logf, Open: func(ctx context.Context) (bridgeble.Bus, error) { return systemBus(ctx) }}
}

func unfiltered() scale.Backend {
	return &bridgeble.BlueZ{All: true, Open: func(ctx context.Context) (bridgeble.Bus, error) { return systemBus(ctx) }}
}

func classicRadio(logf func(string, ...any)) scale.Backend {
	radio := &bridgeclassic.BlueZ{Logf: logf, Dial: func(ctx context.Context) (bridgeclassic.Bus, error) { return systemBus(ctx) }}
	return &bridgeclassic.Backend{Radio: radio, Logf: logf}
}
