package builtin

import (
	"testing"

	scaleapi "github.com/trueforge-org/dexafix/pkg/yow/scale/api"
)

func TestTheYOWCaptureProviderCanBeEnabled(t *testing.T) {
	EnableYOWCapture()
	t.Cleanup(func() { delete(providers, scaleapi.ProviderCapture) })
	r := newRunner(t)
	if err := Register(r, []string{scaleapi.ProviderCapture}, Options{}); err != nil {
		t.Fatal(err)
	}
	if !handled(r) {
		t.Fatal("the runner has no handlers")
	}
}
