package scalebackend

import (
	"os/exec"
	"strings"
	"testing"
)

func TestTheServiceImportsNoProcessLayer(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	deps := strings.Fields(string(out))
	if len(deps) < 20 {
		t.Fatalf("suspiciously few dependencies: %d", len(deps))
	}
	for _, d := range deps {
		for _, f := range []string{"pkg/backend", "pkg/frontend", "pkg/workers", "pkg/app"} {
			if strings.HasSuffix(d, "dexafix/"+f) || strings.Contains(d, "dexafix/"+f+"/") {
				t.Errorf("scalebackend depends on %s", d)
			}
		}
	}
}
