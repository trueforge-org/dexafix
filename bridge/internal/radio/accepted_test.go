package radio

import (
	"errors"
	"strings"
	"testing"
)

func TestAnEmptyDeviceIsAFailedConnection(t *testing.T) {
	boom := errors.New("boom")
	for name, c := range map[string]struct {
		got         string
		err, reason error
		want        error
		says        string
	}{
		"connected":                     {got: "aa", reason: boom},
		"refused":                       {err: boom, want: boom, says: "boom"},
		"an empty device without error": {want: errNotAccepted, says: "remove the device in the computer's Bluetooth settings"},
		"with the system's reason":      {reason: boom, want: errNotAccepted, says: "(boom)"},
	} {
		err := accepted(c.got, "aa", c.err, c.reason)
		if !errors.Is(err, c.want) || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
}
