package radio

import (
	"errors"
	"testing"
)

func TestAnEmptyDeviceIsAFailedConnection(t *testing.T) {
	boom := errors.New("boom")
	for name, c := range map[string]struct {
		got  string
		err  error
		want error
	}{
		"connected":                     {got: "aa"},
		"refused":                       {err: boom, want: boom},
		"an empty device without error": {want: errNotAccepted},
	} {
		if err := accepted(c.got, "aa", c.err); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
}
