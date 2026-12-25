//go:build windows

package radio

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/saltosystems/winrt-go"
	winbluetooth "github.com/saltosystems/winrt-go/windows/devices/bluetooth"
	"github.com/saltosystems/winrt-go/windows/devices/enumeration"
	"github.com/saltosystems/winrt-go/windows/foundation"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// Names are what the bridge tells the server about the Bluetooth of this system.
func Names() []string { return []string{"WinRT GATT"} }

const windows = true

// WinRT gives the MTU itself.
const mtuHeader = 0

// await waits for a WinRT operation and returns its result.
func await(ctx context.Context, op *foundation.IAsyncOperation, signature string) (unsafe.Pointer, error) {
	completed := make(chan foundation.AsyncStatus, 1)
	iid := winrt.ParameterizedInstanceGUID(foundation.GUIDAsyncOperationCompletedHandler, signature)
	handler := foundation.NewAsyncOperationCompletedHandler(ole.NewGUID(iid),
		func(_ *foundation.AsyncOperationCompletedHandler, _ *foundation.IAsyncOperation, status foundation.AsyncStatus) {
			completed <- status
		})
	if err := op.SetCompleted(handler); err != nil {
		handler.Release()
		return nil, err
	}
	select {
	case status := <-completed:
		handler.Release()
		if status != foundation.AsyncStatusCompleted {
			return nil, fmt.Errorf("Windows Bluetooth operation failed with status %d", status)
		}
		return op.GetResults()
	case <-ctx.Done():
		// The handler is left to the operation, which may still call it.
		return nil, ctx.Err()
	}
}

// Pair pairs with the scale, confirming the ceremony that needs no code.
func (p *peripheral) Pair(ctx context.Context) error {
	var address uint64
	for i, b := range p.address.MAC {
		address += uint64(b) << (8 * i)
	}
	op, err := winbluetooth.BluetoothLEDeviceFromBluetoothAddressAsync(address)
	if err != nil {
		return err
	}
	defer op.Release()
	res, err := await(ctx, op, winbluetooth.SignatureBluetoothLEDevice)
	if err != nil {
		return err
	}
	if res == nil {
		return errors.New("Windows does not know this device")
	}
	device := (*winbluetooth.BluetoothLEDevice)(res)
	defer device.Release()
	info, err := device.GetDeviceInformation()
	if err != nil {
		return err
	}
	defer info.Release()
	pairing, err := info.GetPairing()
	if err != nil {
		return err
	}
	defer pairing.Release()
	if paired, err := pairing.GetIsPaired(); err != nil || paired {
		return err
	}
	custom, err := pairing.GetCustom()
	if err != nil {
		return err
	}
	defer custom.Release()
	// TypedEventHandler<DeviceInformationCustomPairing, DevicePairingRequestedEventArgs>
	iid := winrt.ParameterizedInstanceGUID(foundation.GUIDTypedEventHandler,
		enumeration.SignatureDeviceInformationCustomPairing, enumeration.SignatureDevicePairingRequestedEventArgs)
	requested := foundation.NewTypedEventHandler(ole.NewGUID(iid), func(_ *foundation.TypedEventHandler, _, args unsafe.Pointer) {
		_ = (*enumeration.DevicePairingRequestedEventArgs)(args).Accept()
	})
	defer requested.Release()
	token, err := custom.AddPairingRequested(requested)
	if err != nil {
		return err
	}
	defer func() { _ = custom.RemovePairingRequested(token) }()
	pairOp, err := custom.PairAsync(enumeration.DevicePairingKindsConfirmOnly)
	if err != nil {
		return err
	}
	defer pairOp.Release()
	res, err = await(ctx, pairOp, enumeration.SignatureDevicePairingResult)
	if err != nil {
		return err
	}
	result := (*enumeration.DevicePairingResult)(res)
	defer result.Release()
	status, err := result.GetStatus()
	if err != nil {
		return err
	}
	if status != enumeration.DevicePairingResultStatusPaired && status != enumeration.DevicePairingResultStatusAlreadyPaired {
		return fmt.Errorf("Windows refused to pair (status %d)", status)
	}
	return nil
}

func classicRadio(func(string, ...any)) scale.Backend { return noClassic{} }
