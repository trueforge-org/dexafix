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
var mountFiles = map[string]bool{"tools/yowsim": true, "cmd": true, "pkg/app": true, "pkg/backend/main": true, "pkg/workers/builtin": true}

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

// The gateway layers have no database, no keys and no decisions: pkg/gateway (generic) and the scale
// gateway and contract packages import no backend, store, database library, frontend or worker, and
// pkg/gateway no YOW code at all (design sections 5, 16.1 and 16.4).
func TestTheGatewayPackagesImportNoBackendStoreOrDatabase(t *testing.T) {
	forbidden := []string{module + "pkg/backend", module + "pkg/store", module + "pkg/frontend", module + "pkg/workers", module + "pkg/app",
		module + "pkg/mailer", "github.com/uptrace/bun", "modernc.org/sqlite", "github.com/jackc/pgx", "github.com/pressly/goose", "database/sql"}
	for _, pkg := range []string{"pkg/gateway", "pkg/yow/scale/gateway", "pkg/yow/scale/api",
		"pkg/yow/bridge/gateway", "pkg/yow/bridge/api"} {
		deps := strings.Fields(list(t, "{{join .Deps \"\\n\"}}", module+pkg))
		if len(deps) < 10 {
			t.Fatalf("%s: suspiciously few dependencies: %v", pkg, deps)
		}
		for _, d := range deps {
			for _, f := range forbidden {
				if d == f || strings.HasPrefix(d, f+"/") {
					t.Errorf("%s depends on %s", pkg, d)
				}
			}
		}
	}
}

func TestTheGenericGatewayKnowsNothingOfYOW(t *testing.T) {
	for _, d := range strings.Fields(list(t, "{{join .Deps \"\\n\"}}", module+"pkg/gateway")) {
		if strings.HasPrefix(d, module+"pkg/yow") {
			t.Errorf("pkg/gateway depends on %s", d)
		}
	}
}

// The capture worker follows the worker rules (design section 16.1): no backend, frontend, store or
// database library. Its checks are pure and may be imported by the backend, which must not import the
// worker itself.
func TestTheCapturePackagesKeepTheirLayers(t *testing.T) {
	forbidden := []string{module + "pkg/backend", module + "pkg/store", module + "pkg/frontend", module + "pkg/app", module + "pkg/mailer",
		"github.com/uptrace/bun", "modernc.org/sqlite", "github.com/jackc/pgx", "github.com/pressly/goose", "database/sql"}
	for pkg, more := range map[string][]string{
		"pkg/yow/scale/capture":      nil,
		"pkg/yow/scale/capturecheck": {module + "pkg/workers", module + "pkg/yow/scale/capture"},
	} {
		deps := strings.Fields(list(t, "{{join .Deps \"\\n\"}}", module+pkg))
		if len(deps) < 10 {
			t.Fatalf("%s: suspiciously few dependencies: %v", pkg, deps)
		}
		for _, d := range deps {
			for _, f := range append(more, forbidden...) {
				if d == f || (f != module+"pkg/yow/scale/capture" && strings.HasPrefix(d, f+"/")) {
					t.Errorf("%s depends on %s", pkg, d)
				}
			}
		}
	}
}

// The WebSocket library is the one new dependency: only the bridge tree and the bridge simulator
// use it (tests may).
func TestOnlyTheBridgeUsesTheWebSocketLibrary(t *testing.T) {
	out := list(t, "{{.ImportPath}} {{join .Imports \",\"}}", module+"...")
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		pkg, imports, _ := strings.Cut(line, " ")
		rel := strings.TrimPrefix(pkg, module)
		if !strings.Contains(","+imports+",", ",github.com/coder/websocket,") {
			continue
		}
		n++
		if !strings.HasPrefix(rel, "pkg/yow/bridge/") && rel != "pkg/yow/yowtest/bridgesim" {
			t.Errorf("%s imports github.com/coder/websocket", pkg)
		}
	}
	if n == 0 {
		t.Fatal("nothing imports the WebSocket library: is the check still right?")
	}
}

// The scale and bridge trees share only common and upstream, and the pure packages use the standard
// library and each other only.
func TestTheScaleAndBridgeTreesAreApartAndTheSharedPackagesPure(t *testing.T) {
	out := list(t, "{{.ImportPath}} {{join .Imports \",\"}}", module+"pkg/yow/...")
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		pkg, imports, _ := strings.Cut(line, " ")
		rel := strings.TrimPrefix(pkg, module+"pkg/yow/")
		for _, imp := range strings.Split(imports, ",") {
			to := strings.TrimPrefix(imp, module+"pkg/yow/")
			if strings.HasPrefix(rel, "scale/") && strings.HasPrefix(to, "bridge/") || strings.HasPrefix(rel, "bridge/") && strings.HasPrefix(to, "scale/") {
				t.Errorf("%s imports %s", pkg, imp)
			}
			first, _, _ := strings.Cut(imp, "/")
			pure := rel == "common" || rel == "upstream" || rel == "bridge/proto" || rel == "scale/proto"
			if pure && strings.Contains(first, ".") && to != "common" && to != "upstream" {
				t.Errorf("the pure package %s imports %s", pkg, imp)
			}
		}
	}
}

// The bridge simulator is independent of the code it tests: of the module it uses the scale
// simulator only.
func TestTheBridgeSimulatorImportsNoYOWProtocolCode(t *testing.T) {
	deps := strings.Fields(list(t, "{{join .Deps \"\\n\"}}", module+"pkg/yow/yowtest/bridgesim"))
	if len(deps) < 10 {
		t.Fatalf("suspiciously few dependencies: %v", deps)
	}
	for _, d := range deps {
		if strings.HasPrefix(d, module) && d != module+"pkg/yow/yowtest/scalesim" {
			t.Errorf("bridgesim depends on %s", d)
		}
	}
}
