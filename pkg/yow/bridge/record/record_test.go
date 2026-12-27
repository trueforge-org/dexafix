package bridgerecord

import (
	"errors"
	"testing"
)

func TestTheErrorsAreDistinctAndKeepTheirTexts(t *testing.T) {
	if errors.Is(ErrNotFound, ErrLeaseHeld) || ErrNotFound.Error() != "yow: not found" || ErrLeaseHeld.Error() != "yow: the bridge is already running elsewhere" {
		t.Error(ErrNotFound, ErrLeaseHeld)
	}
}
