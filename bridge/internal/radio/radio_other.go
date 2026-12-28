//go:build !linux && !windows && !(darwin && !ios)

package radio

import (
	"context"
	"errors"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// Names are what the bridge tells the server about the Bluetooth of this system.
func Names() []string { return []string{} }

var errNone = errors.New("Bluetooth is supported on macOS, Linux and Windows")

type unsupported struct{}

func (unsupported) Scan(context.Context, func(scale.Candidate)) error { return errNone }
func (unsupported) Connect(context.Context, string, func([]byte), func()) (scale.Transport, error) {
	return nil, errNone
}

func lowEnergy(func(string, ...any)) scale.Backend { return unsupported{} }

func unfiltered() scale.Backend { return unsupported{} }

func classicRadio(func(string, ...any)) scale.Backend { return noClassic{} }
