package yow

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/trueforge-org/dexafix/"

// The two trees these rules hold for: pkg/yow (the bridge, the firmware profiles and what is copied
// from YOW) and pkg/withings (the Withings scale protocol and what serves it).
var trees = []string{module + "pkg/yow", module + "pkg/withings"}

// inTree reports whether a package is in one of the trees.
func inTree(pkg string) bool {
	for _, t := range trees {
		if pkg == t || strings.HasPrefix(pkg, t+"/") {
			return true
		}
	}
	return false
}

// isSimulator reports whether a package is one of the simulators.
func isSimulator(pkg string) bool {
	return strings.HasPrefix(pkg, module+"pkg/yow/yowtest") || pkg == module+"pkg/withings/scalesim" || pkg == module+"pkg/withings/wsm02/sim"
}

// mountFiles is the allow-list of packages outside the two trees that may import them: the mount files of
// design section 16.3, the manual simulator command tools/yowsim (design section 23) and the
// developer tools tools/yowsync (16.5) and tools/yowfirmware
// (the patcher's command line) and tools/yowbridge (the bridge without a window). Add a package here with its mount file.
var mountFiles = map[string]bool{"tools/yowsim": true, "tools/yowsync": true, "tools/yowfirmware": true, "tools/yowbridge": true, "cmd": true, "pkg/app": true, "pkg/backend/main": true, "pkg/workers/builtin": true}

func list(t *testing.T, format string, args ...string) string {
	t.Helper()
	out, err := exec.Command("go", append([]string{"list", "-f", format}, args...)...).Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	return string(out)
}

// Nothing outside the trees imports them, except the packages of the mount files (and their tests).
func TestOnlyTheMountsImportYOWAndWithings(t *testing.T) {
	out := list(t, "{{.ImportPath}} {{join .Imports \",\"}}", module+"...")
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		pkg, imports, _ := strings.Cut(line, " ")
		n++
		if inTree(pkg) || mountFiles[strings.TrimPrefix(pkg, module)] {
			continue
		}
		for _, imp := range strings.Split(imports, ",") {
			if inTree(imp) {
				t.Errorf("%s imports %s", pkg, imp)
			}
		}
	}
	if n < 20 {
		t.Fatalf("suspiciously few packages: %d", n)
	}
}

// The store packages depend on none of the process layers.
func TestTheYOWStoreImportsNoProcessLayer(t *testing.T) {
	for _, store := range []string{"pkg/withings/store", "pkg/withings/wsm02/store"} {
		deps := strings.Fields(list(t, "{{join .Deps \"\\n\"}}", module+store))
		if len(deps) < 10 {
			t.Fatalf("%s: suspiciously few dependencies: %v", store, deps)
		}
		for _, d := range deps {
			for _, f := range []string{"pkg/backend", "pkg/frontend", "pkg/workers", "pkg/app"} {
				if d == module+f || strings.HasPrefix(d, module+f+"/") {
					t.Errorf("%s depends on %s", store, d)
				}
			}
		}
	}
}

// The simulators (pkg/yow/yowtest and pkg/withings/scalesim) are test support: no production
// package imports them. Only other simulators and tools/yowsim do; _test.go files are not part of "Imports" and may.
func TestNoProductionCodeImportsTheYOWSimulators(t *testing.T) {
	out := list(t, "{{.ImportPath}} {{join .Imports \",\"}}", module+"...")
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		pkg, imports, _ := strings.Cut(line, " ")
		n++
		if isSimulator(pkg) || pkg == module+"tools/yowsim" {
			continue
		}
		for _, imp := range strings.Split(imports, ",") {
			if isSimulator(imp) {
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
	for _, pkg := range []string{"pkg/withings/scalesim", "pkg/yow/yowtest/wppsim", "pkg/yow/yowtest/matwppsim", "pkg/withings/wsm02/sim"} {
		deps := strings.Fields(list(t, "{{join .Deps \"\\n\"}}", module+pkg))
		if len(deps) < 10 {
			t.Fatalf("%s: suspiciously few dependencies: %v", pkg, deps)
		}
		for _, d := range deps {
			if strings.HasPrefix(d, module) {
				t.Errorf("%s depends on %s", pkg, d)
			}
		}
	}
}

// The gateway layers have no database, no keys and no decisions: pkg/gateway (generic) and the scale
// gateway and contract packages import no backend, store, database library, frontend or worker, and
// pkg/gateway no YOW or Withings scale code at all (design sections 5, 16.1 and 16.4).
func TestTheGatewayPackagesImportNoBackendStoreOrDatabase(t *testing.T) {
	forbidden := []string{module + "pkg/backend", module + "pkg/store", module + "pkg/frontend", module + "pkg/workers", module + "pkg/app",
		module + "pkg/mailer", "github.com/uptrace/bun", "modernc.org/sqlite", "github.com/jackc/pgx", "github.com/pressly/goose", "database/sql"}
	for _, pkg := range []string{"pkg/gateway", "pkg/withings/gateway", "pkg/withings/api", "pkg/withings/wsm02/gateway", "pkg/withings/wsm02/api", "pkg/yow/bridge/api"} {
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
		if inTree(d) {
			t.Errorf("pkg/gateway depends on %s", d)
		}
		if d == module+"pkg/shared/socketproxy" {
			t.Errorf("pkg/gateway depends on %s: it has no WebSocket upgrade any more", d)
		}
	}
}

// The capture and firmware workers follow the worker rules (design section 16.1): no backend, frontend, store or
// database library, and so do the agent and the client of the bridge program. Its checks are pure and may be imported by the backend, which must not import the
// worker itself.
func TestTheCapturePackagesKeepTheirLayers(t *testing.T) {
	forbidden := []string{module + "pkg/backend", module + "pkg/store", module + "pkg/frontend", module + "pkg/app", module + "pkg/mailer",
		"github.com/uptrace/bun", "modernc.org/sqlite", "github.com/jackc/pgx", "github.com/pressly/goose", "database/sql"}
	for pkg, more := range map[string][]string{
		"pkg/withings/capture":      nil,
		"pkg/yow/bridge/firmware":   nil,
		"pkg/yow/patchworker":       nil,
		"pkg/yow/bridge/agent":      {module + "pkg/workers"},
		"pkg/yow/bridge/client":     {module + "pkg/workers"},
		"pkg/withings/capturecheck": {module + "pkg/workers", module + "pkg/withings/capture"},
	} {
		deps := strings.Fields(list(t, "{{join .Deps \"\\n\"}}", module+pkg))
		if len(deps) < 10 {
			t.Fatalf("%s: suspiciously few dependencies: %v", pkg, deps)
		}
		for _, d := range deps {
			for _, f := range append(more, forbidden...) {
				if d == f || (f != module+"pkg/withings/capture" && strings.HasPrefix(d, f+"/")) {
					t.Errorf("%s depends on %s", pkg, d)
				}
			}
		}
	}
}

// The WebSocket library is the one new dependency: only the bridge's socket on the server side, the
// bridge program's client, the bridge simulator and the main backend's Sleep mat live view use it
// (tests may). The YOW gateway's bridge door is gone, so no other package of the trees may import
// it.
func TestOnlyTheBridgeUsesTheWebSocketLibrary(t *testing.T) {
	allowed := map[string]bool{
		"pkg/yow/bridge/backend":    true,
		"pkg/yow/bridge/client":     true,
		"pkg/yow/yowtest/bridgesim": true,
		"pkg/backend/main":          true,
	}
	out := list(t, "{{.ImportPath}} {{join .Imports \",\"}}", module+"...")
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		pkg, imports, _ := strings.Cut(line, " ")
		rel := strings.TrimPrefix(pkg, module)
		if !strings.Contains(","+imports+",", ",github.com/coder/websocket,") {
			continue
		}
		n++
		if !allowed[rel] {
			t.Errorf("%s imports github.com/coder/websocket", pkg)
		}
	}
	if n == 0 {
		t.Fatal("nothing imports the WebSocket library: is the check still right?")
	}
}

// pkg/yow never imports pkg/withings (the bridge simulator, test support, uses the scale simulator),
// and pkg/withings never imports the bridge: of pkg/yow/bridge it takes the records only, which its
// store keeps.
func TestTheYOWAndWithingsTreesAreApart(t *testing.T) {
	out := list(t, "{{.ImportPath}} {{join .Imports \",\"}}", module+"pkg/yow/...", module+"pkg/withings/...")
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		pkg, imports, _ := strings.Cut(line, " ")
		rel := strings.TrimPrefix(pkg, module+"pkg/")
		n++
		for _, imp := range strings.Split(imports, ",") {
			to := strings.TrimPrefix(imp, module+"pkg/")
			if strings.HasPrefix(rel, "yow/") && strings.HasPrefix(to, "withings/") && !(rel == "yow/yowtest/bridgesim" && to == "withings/scalesim") {
				t.Errorf("%s imports %s", pkg, imp)
			}
			if strings.HasPrefix(rel, "withings/") && strings.HasPrefix(to, "yow/bridge/") && to != "yow/bridge/record" {
				t.Errorf("%s imports %s", pkg, imp)
			}
		}
	}
	if n < 15 {
		t.Fatalf("suspiciously few packages: %d", n)
	}
}

// The pure packages use the standard library and each other only, and those of pkg/yow none of
// pkg/withings.
func TestThePurePackagesStayPure(t *testing.T) {
	yow := []string{"yow/upstream", "yow/profile", "yow/bridge/proto", "yow/bridge/record", "yow/bridge/scale"}
	allowed := map[string][]string{
		"yow/upstream": nil, "yow/profile": nil, "yow/bridge/record": nil,
		"yow/bridge/proto": yow,
		"yow/bridge/scale": {"yow/profile"},
		"yow/bridge/sleep": {"yow/bridge/scale"},
		// The order of the Bluetooth steps; the libraries of each system are in bridge/.
		"yow/bridge/ble":     {"yow/bridge/scale"},
		"yow/bridge/classic": {"yow/bridge/scale", "yow/bridge/ble"},
		// The test transport is the only one of the scale core's users that is pure.
		"yow/bridge/scale/tcpscale": {"yow/bridge/scale"},
		"yow/bridge/api":            {"yow/profile"},
		"recipes":                   nil,
		"yow/recipe":                {"recipes", "yow/profile"},
		"overlay":                   nil,
		"overlay/x509anchor":        {"overlay"},
		"yow/patch":                 {"yow/profile", "yow/recipe", "overlay"},
		"withings/model":            {"yow/profile"},
		"withings/proto":            {"withings/model", "yow/profile", "yow/upstream"},
		// The sleep mat's live UDP frames and command headers: standard library only.
		"withings/wsm02/live": nil,
		// The armed mats of the live stream: it sends through a function it is given.
		"withings/wsm02/livehub": {"withings/wsm02/live"},
		"withings/wsm02/proto":   {"withings/proto"},
		// The sleep mat's firmware extras: the standard library and the live package only.
		"withings/wsm02/extras": {"withings/wsm02/live"},
		// The server-side authority of firmware updates over HTTP: standard library and extras.
		"withings/wsm02/ota": {"withings/wsm02/extras"},
		// Sleep mat extras decisions: pure, using the extras codecs and night analysis.
		"sleepnight":                   nil,
		"withings/wsm02/extrasbackend": {"withings/wsm02/extras", "withings/wsm02/live", "withings/wsm02/proto", "sleepnight"},
	}
	for rel, may := range allowed {
		out := list(t, "{{join .Imports \"\\n\"}}", module+"pkg/"+rel)
		for _, imp := range strings.Fields(out) {
			first, _, _ := strings.Cut(imp, "/")
			if strings.Contains(first, ".") && !slices.Contains(may, strings.TrimPrefix(imp, module+"pkg/")) {
				t.Errorf("the pure package pkg/%s imports %s", rel, imp)
			}
		}
	}
}

// The recipe tree is read through pkg/yow/recipe, which checks it; only the developer tools and tests
// may read it otherwise.
func TestOnlyTheRecipeLoaderImportsTheRecipeTree(t *testing.T) {
	out := list(t, "{{.ImportPath}} {{join .Imports \",\"}}", module+"...")
	var got []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		pkg, imports, _ := strings.Cut(line, " ")
		rel := strings.TrimPrefix(pkg, module)
		if !strings.HasPrefix(rel, "tools/") && slices.Contains(strings.Split(imports, ","), module+"pkg/recipes") {
			got = append(got, rel)
		}
	}
	if want := []string{"pkg/yow/recipe"}; !slices.Equal(got, want) {
		t.Errorf("pkg/recipes is imported by %v, want %v", got, want)
	}
}

// The scale and sleep cores do no I/O of their own: they are also meant to run in a browser.
func TestTheScaleCoreDoesNoIO(t *testing.T) {
	for _, pkg := range []string{"pkg/yow/bridge/scale", "pkg/yow/bridge/sleep"} {
		out := list(t, "{{join .Imports \"\\n\"}}", module+pkg)
		for _, imp := range strings.Fields(out) {
			if imp == "os" || imp == "net" || imp == "syscall" || strings.HasPrefix(imp, "net/") || strings.HasPrefix(imp, "os/") {
				t.Errorf("%s imports %s", pkg, imp)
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
		if strings.HasPrefix(d, module) && d != module+"pkg/withings/scalesim" {
			t.Errorf("bridgesim depends on %s", d)
		}
	}
}

// Firmware images are parsed by the patch worker, tools/yowfirmware and the bridge's agent (which
// checks an image before it goes to a scale, as YOW's bridge does) only, never by a process that
// holds the database, the keys or the pages (they use pkg/yow/recipe for what to expect).
func TestTheBackendAndTheFrontendNeverDependOnThePatcher(t *testing.T) {
	for _, pattern := range []string{"pkg/backend/...", "pkg/frontend"} {
		deps := strings.Fields(list(t, "{{join .Deps \"\\n\"}}", module+pattern))
		if len(deps) < 10 {
			t.Fatalf("%s: suspiciously few dependencies: %v", pattern, deps)
		}
		if slices.Contains(deps, module+"pkg/yow/patch") {
			t.Errorf("%s depends on pkg/yow/patch", pattern)
		}
	}
}

func TestOnlyTheListedPackagesImportThePatcher(t *testing.T) {
	out := list(t, "{{.ImportPath}} {{join .Imports \",\"}}", module+"...")
	var got []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		pkg, imports, _ := strings.Cut(line, " ")
		if slices.Contains(strings.Split(imports, ","), module+"pkg/yow/patch") {
			got = append(got, strings.TrimPrefix(pkg, module))
		}
	}
	slices.Sort(got)
	if want := []string{"pkg/yow/bridge/agent", "pkg/yow/patchworker", "tools/yowfirmware"}; !slices.Equal(got, want) {
		t.Errorf("pkg/yow/patch is imported by %v, want %v", got, want)
	}
}
