package radio

import (
	"errors"
	"fmt"
)

var errNotAccepted = errors.New("The device did not accept the connection. Keep it in setup mode and try again. " +
	"If it keeps failing, this computer may remember an old pairing: remove the device in the computer's Bluetooth settings, " +
	"turn Bluetooth off and on, and scan again.")

// accepted checks what the library says of a new connection. On macOS (TinyGo v0.17.0) a connection
// that fails before its timeout gives an empty device and no error, and using that device is a nil
// pointer. A real one has the address that was asked for. reason is what the system said when it
// ended the link, nil when it said nothing.
func accepted[A comparable](got, want A, err, reason error) error {
	switch {
	case err != nil || got == want:
		return err
	case reason != nil:
		return fmt.Errorf("%w (%v)", errNotAccepted, reason)
	}
	return errNotAccepted
}
