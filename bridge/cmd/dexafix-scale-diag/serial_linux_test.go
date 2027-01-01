//go:build linux

package main

import "testing"

func TestSerialLinuxBaudMappingCoversSupportedRates(t *testing.T) {
	for _, baud := range serialSupportedBauds {
		if _, ok := linuxBaud(baud); !ok {
			t.Errorf("linuxBaud(%d) unexpectedly unsupported", baud)
		}
	}
	if _, ok := linuxBaud(12345); ok {
		t.Error("linuxBaud(12345) unexpectedly supported")
	}
}
