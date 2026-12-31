package radio

import "errors"

var errNotAccepted = errors.New("The device did not accept the connection. Keep it in setup mode and try again.")

// accepted checks what the library says of a new connection. On macOS (TinyGo v0.17.0) a connection
// that fails before its timeout gives an empty device and no error, and using that device is a nil
// pointer. A real one has the address that was asked for.
func accepted[A comparable](got, want A, err error) error {
	if err == nil && got != want {
		return errNotAccepted
	}
	return err
}
