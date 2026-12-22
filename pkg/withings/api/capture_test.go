package scaleapi

import "testing"

func TestEveryModelButTheBodyCardioReportsTheBodyFirmware(t *testing.T) {
	for model, want := range map[string]int{"WBS04": 2231, "WBS06": 1181, "WS30": 1181, "WS50": 1181} {
		if got := CaptureFirmware(model); got != want {
			t.Errorf("%s: %d, want %d", model, got, want)
		}
	}
}
