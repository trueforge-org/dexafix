//go:build !windows && !(linux && !android) && !(darwin && !ios)

package power

import "errors"

// KeepAwake is only known for Linux, Windows and macOS.
func KeepAwake() (release func(), err error) {
	return nil, errors.New("not supported on this system")
}
