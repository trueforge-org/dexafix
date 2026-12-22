package yow

import (
	"os/exec"
	"strings"
	"testing"
)

const module = "github.com/trueforge-org/dexafix/"

// mountFiles is the allow-list of packages outside pkg/yow that may import it: the mount files of
// design section 16.3, and the manual simulator command tools/yowsim (design section 23). Add a
// package here with its mount file.
var mountFiles = map[string]bool{"tools/yowsim": true}

func list(t *testing.T, format string, args ...string) string {
	t.Helper()
	out, err := exec.Command("go", append([]string{"list", "-f", format}, args...)...).Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	return string(out)
}

// Nothing outside pkg/yow imports it, except the packages of the mount files (and their tests).
func TestOnlyTheMountsImportYOW(t *testing.T) {
	out := list(t, "{{.ImportPath}} {{join .Imports \",\"}}", module+"...")
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		pkg, imports, _ := strings.Cut(line, " ")
		n++
		if strings.HasPrefix(pkg, module+"pkg/yow") || mountFiles[strings.TrimPrefix(pkg, module)] {
			continue
		}
		for _, imp := range strings.Split(imports, ",") {
			if strings.HasPrefix(imp, module+"pkg/yow") {
				t.Errorf("%s imports %s", pkg, imp)
			}
		}
	}
	if n < 20 {
		t.Fatalf("suspiciously few packages: %d", n)
	}
}

// The store package depends on none of the process layers.
func TestTheYOWStoreImportsNoProcessLayer(t *testing.T) {
	deps := strings.Fields(list(t, "{{join .Deps \"\\n\"}}", module+"pkg/yow/store"))
	if len(deps) < 10 {
		t.Fatalf("suspiciously few dependencies: %v", deps)
	}
	for _, d := range deps {
		for _, f := range []string{"pkg/backend", "pkg/frontend", "pkg/workers", "pkg/app"} {
			if d == module+f || strings.HasPrefix(d, module+f+"/") {
				t.Errorf("pkg/yow/store depends on %s", d)
			}
		}
	}
}

// The simulators in pkg/yow/yowtest are test support: no production package imports them. Only
// other yowtest packages and tools/yowsim do; _test.go files are not part of "Imports" and may.
func TestNoProductionCodeImportsTheYOWSimulators(t *testing.T) {
	out := list(t, "{{.ImportPath}} {{join .Imports \",\"}}", module+"...")
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		pkg, imports, _ := strings.Cut(line, " ")
		n++
		if strings.HasPrefix(pkg, module+"pkg/yow/yowtest") || pkg == module+"tools/yowsim" {
			continue
		}
		for _, imp := range strings.Split(imports, ",") {
			if strings.HasPrefix(imp, module+"pkg/yow/yowtest") {
				t.Errorf("%s imports the simulator %s", pkg, imp)
			}
		}
	}
	if n < 20 {
		t.Fatalf("suspiciously few packages: %d", n)
	}
}

// The simulators stay independent of the code they test (design section 23, rule 1).
func TestTheScaleSimulatorImportsNoYOWProtocolCode(t *testing.T) {
	deps := strings.Fields(list(t, "{{join .Deps \"\\n\"}}", module+"pkg/yow/yowtest/scalesim"))
	if len(deps) < 10 {
		t.Fatalf("suspiciously few dependencies: %v", deps)
	}
	for _, d := range deps {
		if strings.HasPrefix(d, module) {
			t.Errorf("scalesim depends on %s", d)
		}
	}
}
