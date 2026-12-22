package builtin

import (
	"testing"

	scaleapi "github.com/trueforge-org/dexafix/pkg/yow/scale/api"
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
