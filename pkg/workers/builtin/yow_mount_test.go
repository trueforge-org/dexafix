package builtin

import (
	"testing"

	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
)

func TestTheYOWCaptureProviderIsBuiltIn(t *testing.T) {
	r := newRunner(t)
	if err := Register(r, []string{scaleapi.ProviderCapture}, Options{}); err != nil {
		t.Fatal(err)
	}
	if !handled(r) {
		t.Fatal("the runner has no handlers")
	}
}

func TestTheYOWFirmwareProviderCanBeEnabled(t *testing.T) {
	EnableYOWFirmware()
	t.Cleanup(func() { delete(providers, bridgeapi.ProviderFirmware) })
	r := newRunner(t)
	if err := Register(r, []string{bridgeapi.ProviderFirmware}, Options{}); err != nil {
		t.Fatal(err)
	}
	if !handled(r) {
		t.Fatal("the runner has no handlers")
	}
}

func TestTheYOWPatchProviderIsBuiltIn(t *testing.T) {
	EnableYOWPatch()
	r := newRunner(t)
	if err := Register(r, []string{bridgeapi.ProviderPatch}, Options{}); err != nil {
		t.Fatal(err)
	}
	if !handled(r) {
		t.Fatal("the runner has no handlers")
	}
}
