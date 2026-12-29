package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/upstream"
)

var next = strings.Repeat("a", 40)

// pinned returns the files of a made-up pinned commit: every mirrored file, with recipes that agree
// with the pins.
func pinned(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, f := range upstream.Files {
		files[f] = "content of " + f + "\n"
	}
	for _, f := range yowprofile.Firmwares() {
		p, _ := yowprofile.Lookup(f.Model)
		b, err := json.Marshal(map[string]any{
			"model": p.YOWKey, "stockVersion": f.Stock.Version, "version": f.Patched.Version,
			"sourceSize": f.Stock.Size, "sourceSha256": f.Stock.SHA256,
			"outputSize": f.Patched.Size, "outputSha256": f.Patched.SHA256,
			"url": f.StockURL, "bootloader": p.Bootloader, "hostLimit": p.HostnameLimit,
			"writes": []any{},
		})
		if err != nil {
			t.Fatal(err)
		}
		files[recipes+p.YOWKey+".json"] = string(b)
	}
	return files
}

// archive is a tar.gz as GitHub serves it.
func archive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	tw := tar.NewWriter(zw)
	add := func(h *tar.Header, content string) {
		h.Size, h.Mode, h.ModTime = int64(len(content)), 0o644, time.Date(2030, 1, 2, 3, 0, 0, 0, time.UTC)
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, content); err != nil {
			t.Fatal(err)
		}
	}
	add(&tar.Header{Name: "top", Typeflag: tar.TypeReg}, "no folder")
	add(&tar.Header{Name: "repo-x/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}, "")
	for name, content := range files {
		add(&tar.Header{Name: "repo-x/" + name, Typeflag: tar.TypeReg}, content)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func serve(t *testing.T, bodies map[string][]byte) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := bodies[strings.TrimPrefix(r.URL.Path, "/")]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(s.Close)
	return s.URL + "/"
}

func write(t *testing.T, root, name, content string) {
	t.Helper()
	full := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, root, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// copyOf is where the copy of a recipe lies.
func copyOf(key string, stock, version int) string {
	return fmt.Sprintf("pkg/recipes/%s/%d/yow%d.json", key, stock, version)
}

// repository makes a DexaFix checkout with the files yowsync knows, as of the pinned commit.
func repository(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for f, to := range copies {
		write(t, root, to, files[f])
	}
	for _, f := range yowprofile.Firmwares() {
		p, _ := yowprofile.Lookup(f.Model)
		write(t, root, copyOf(p.YOWKey, f.Stock.Version, f.Patched.Version), files[recipes+p.YOWKey+".json"])
	}
	write(t, root, upstreamGo, `Commit = "`+upstream.Commit+`"`)
	write(t, root, upstreamMD, "- **Pinned commit:** `"+upstream.Commit+"` (`main`, 2026-01-01). The constant\n")
	write(t, root, workflow, "      YOW_COMMIT: "+upstream.Commit+"\n")
	return root
}

func sh(t *testing.T, base, repo string, args ...string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := run(append([]string{"-repo", repo}, args...), base, &out, &out)
	return code, out.String()
}

func contains(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\n%s", w, out)
		}
	}
}

func TestASyncReportsTheChangesAndTakesOverTheCopies(t *testing.T) {
	old := pinned(t)
	old["server/ts/models.ts"] = "export const SCALE_MODELS = [\n  1,\n];\n"
	old["server/ts/scale_api.ts"] = "const integer = (v) => v;\nfunction newSession(a) {\n  a;\n}\n" +
		"function fixture() {\n}\nasync function event() {\n  x;\n}\n"
	old["server/ts/gone.ts"] = "x"
	cur := maps.Clone(old)
	cur["server/ts/models.ts"] = "export const SCALE_MODELS = [\n  1,\n  2,\n];\n"
	cur["server/ts/scale_api.ts"] = "const integer = (v) => v;\nfunction newSession(a) {\n  b;\n}\n" +
		"async function event() {\n  x;\n}\n// more\n"
	cur["LICENSE"] = "new licence\n"
	cur["contracts/time/v1/vectors.json"] = "[]\n"
	delete(cur, "server/ts/metrics.ts")
	delete(cur, "server/ts/gone.ts")
	delete(cur, recipes+"WBS13.json")
	cur[recipes+"WBS06.json"] = strings.Replace(cur[recipes+"WBS06.json"], `"hostLimit":`, `"hostLimit":1`, 1)
	cur[recipes+"WBS99.json"] = "{}"
	cur["firmware/new\x1b[2J/a"] = "x"
	cur["README.md"] = "x"
	repo := repository(t, old)
	base := serve(t, map[string][]byte{upstream.Commit: archive(t, old), next: archive(t, cur)})

	code, out := sh(t, base, repo, "-commit", next, "-dry-run")
	if code != 0 {
		t.Fatal(out)
	}
	contains(t, out, "Would be written (dry run):", upstreamGo, "docs/developer/25-yow-reuse.md")
	if read(t, repo, copies["LICENSE"]) != old["LICENSE"] || !strings.Contains(read(t, repo, upstreamGo), upstream.Commit) {
		t.Fatal("a dry run wrote")
	}

	code, out = sh(t, base, repo, "-commit", next)
	if code != 0 {
		t.Fatal(out)
	}
	contains(t, out,
		"server/ts/models.ts +1 -0", "#SCALE_MODELS: changed +1 -0 (yowprofile.Profiles)",
		"#newSession: changed +1 -1 (scaleproto.SessionRefusal)",
		"#integer: unchanged", "#event: unchanged", "#fixture: gone",
		"#zoneTriplet: not found by yowsync",
		"server/ts/metrics.ts REMOVED",
		"#outputSha256: revisit",
		"new     "+recipes+"WBS99.json", `"firmware/new\x1b[2J/a"`,
		"removed server/ts/gone.ts", "removed "+recipes+"WBS13.json",
		"(1 added or removed elsewhere)",
		copyOf("WBS06", 1181, 127)+" changed under the same version and is replaced",
		"Record by hand in "+upstreamMD,
		"WBS13: recipe missing or unreadable", "WBS06 hostLimit: pinned",
		"WARNING: the licence changed",
	)
	if strings.Contains(out, "\x1b") || strings.Contains(out, "differs from") {
		t.Error(out)
	}
	for name, want := range map[string]string{
		"pkg/yow/upstream/data/LICENSE":                        "new licence\n",
		"pkg/yow/upstream/data/contracts/time/v1/vectors.json": "[]\n",
		upstreamGo: `Commit = "` + next + `"`,
		workflow:   "      YOW_COMMIT: " + next + "\n",
		upstreamMD: "- **Pinned commit:** `" + next + "` (committed 2030-01-02). The constant\n",
	} {
		if got := read(t, repo, name); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	// A recipe that changed is taken over; one that is gone keeps the old copy.
	for name, want := range map[string]string{
		copyOf("WBS06", 1181, 127): cur[recipes+"WBS06.json"],
		copyOf("WBS13", 1311, 103): old[recipes+"WBS13.json"],
	} {
		if got := read(t, repo, name); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestTheSameCommitWritesNothingAndReportsACopyThatDrifted(t *testing.T) {
	old := pinned(t)
	repo := repository(t, old)
	base := serve(t, map[string][]byte{upstream.Commit: archive(t, old)})
	code, out := sh(t, base, repo, "-commit", upstream.Commit)
	if code != 0 {
		t.Fatal(out)
	}
	contains(t, out, "Mirrored files that changed:\n  none", "Written:\n  none", "differ from pkg/yow/profile:\n  none")
	write(t, repo, copies["LICENSE"], "edited")
	code, out = sh(t, base, repo, "-commit", upstream.Commit)
	if code != 0 || read(t, repo, copies["LICENSE"]) != old["LICENSE"] {
		t.Fatal(out)
	}
	contains(t, out, "WARNING: "+copies["LICENSE"]+" differs")
}

func TestASyncStopsOnARepositoryItDoesNotUnderstand(t *testing.T) {
	old := pinned(t)
	base := serve(t, map[string][]byte{upstream.Commit: archive(t, old), next: archive(t, old)})
	for name, c := range map[string]struct {
		spoil func(t *testing.T, repo string) error
		want  string
	}{
		"a copy is missing": {func(_ *testing.T, r string) error { return os.Remove(filepath.Join(r, copies["LICENSE"])) }, "-repo"},
		"a file is a link": {func(_ *testing.T, r string) error {
			p := filepath.Join(r, workflow)
			if err := os.Remove(p); err != nil {
				return err
			}
			return os.Symlink(filepath.Join(r, upstreamGo), p)
		}, "not a regular file"},
		"the commit is not named": {func(_ *testing.T, r string) error {
			return os.WriteFile(filepath.Join(r, workflow), []byte("nothing"), 0o644)
		}, "does not name the pinned commit"},
		"a file cannot be written": {func(t *testing.T, r string) error {
			// Far above what the test log of "go test" grows to, which the limit applies to as well.
			const limit = 1 << 20
			big := append([]byte(upstream.Commit), make([]byte, 2*limit)...)
			if err := os.WriteFile(filepath.Join(r, workflow), big, 0o644); err != nil {
				return err
			}
			limitFileSize(t, limit)
			return nil
		}, "file too large"},
	} {
		t.Run(name, func(t *testing.T) {
			repo := repository(t, old)
			if err := c.spoil(t, repo); err != nil {
				t.Fatal(err)
			}
			code, out := sh(t, base, repo, "-commit", next)
			if code != 1 {
				t.Fatal(code, out)
			}
			contains(t, out, c.want)
		})
	}
}

// limitFileSize makes every write of a longer file fail, for root too.
func limitFileSize(t *testing.T, n uint64) {
	t.Helper()
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		t.Fatal(err)
	}
	signal.Ignore(syscall.SIGXFSZ)
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: n, Max: old.Max}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old)
		signal.Reset(syscall.SIGXFSZ)
	})
}

func TestADownloadThatIsNoGoodStopsTheSync(t *testing.T) {
	old := pinned(t)
	good := archive(t, old)
	short := maps.Clone(old)
	delete(short, "LICENSE")
	gz := func(b []byte) []byte {
		var out bytes.Buffer
		zw := gzip.NewWriter(&out)
		_, _ = zw.Write(b)
		_ = zw.Close()
		return out.Bytes()
	}
	var whole bytes.Buffer
	tw := tar.NewWriter(&whole)
	_ = tw.WriteHeader(&tar.Header{Name: "r/a", Typeflag: tar.TypeReg, Size: 1000})
	_, _ = tw.Write(make([]byte, 1000))
	_ = tw.Close()
	for name, c := range map[string]struct {
		bodies map[string][]byte
		want   string
	}{
		"the pinned commit is not found": {nil, "404"},
		"the new commit is not found":    {map[string][]byte{upstream.Commit: good}, "404"},
		"it is not compressed":           {map[string][]byte{upstream.Commit: []byte("plain text, not compressed")}, "gzip"},
		"it is not an archive":           {map[string][]byte{upstream.Commit: gz(bytes.Repeat([]byte("x"), 1024))}, "invalid tar header"},
		"it stops inside a file":         {map[string][]byte{upstream.Commit: gz(whole.Bytes()[:600])}, "unexpected EOF"},
		"a file is too large": {map[string][]byte{upstream.Commit: archive(t, map[string]string{"big": string(make([]byte, maxFile+1))})},
			"too large"},
		"the pinned commit lacks a file": {map[string][]byte{upstream.Commit: archive(t, short), next: good}, "LICENSE is not in the pinned commit"},
	} {
		t.Run(name, func(t *testing.T) {
			code, out := sh(t, serve(t, c.bodies), t.TempDir(), "-commit", next)
			if code != 1 {
				t.Fatal(code, out)
			}
			contains(t, out, c.want)
		})
	}
	t.Run("there is no server", func(t *testing.T) {
		if code, out := sh(t, "http://127.0.0.1:0/", t.TempDir(), "-commit", next); code != 1 {
			t.Fatal(code, out)
		}
	})
}

func TestADeclarationThatIsNotClosedRunsToTheEnd(t *testing.T) {
	if got := string(declaration([]byte("function f() {\n  x"), "f")); got != "function f() {\n  x" {
		t.Fatalf("%q", got)
	}
	// A method is found by its name, and a call of it is not taken for it.
	src := "class A {\n  f();\n  private f(a: number): void {\n    a;\n  }\n}\n"
	if got := string(declaration([]byte(src), "f")); got != "  private f(a: number): void {\n    a;\n  }" {
		t.Fatalf("%q", got)
	}
}

func TestWrongArgumentsGiveTheUsageAndMainExitsWithTheCodeOfRun(t *testing.T) {
	for _, args := range [][]string{{"-nope"}, {}, {"-commit", "main"}, {"-commit", next, "extra"}} {
		var out bytes.Buffer
		if code := run(args, "", &out, &out); code != 2 || out.Len() == 0 {
			t.Errorf("%v: %d %q", args, code, out.String())
		}
	}
	oldExit, oldArgs := exit, os.Args
	t.Cleanup(func() { exit, os.Args = oldExit, oldArgs })
	got := -1
	exit = func(code int) { got = code }
	os.Args = []string{"yowsync"}
	main()
	if got != 2 {
		t.Errorf("exit code %d", got)
	}
}

// recipeOf is a recipe of the fixture with other numbers.
func recipeOf(content string, stock, version int) string {
	var r map[string]any
	_ = json.Unmarshal([]byte(content), &r)
	r["stockVersion"], r["version"] = stock, version
	b, _ := json.Marshal(r)
	return string(b)
}

func TestANewReleaseOrStockVersionAddsAFile(t *testing.T) {
	old := pinned(t)
	cur := maps.Clone(old)
	cur[recipes+"WBS06.json"] = recipeOf(old[recipes+"WBS06.json"], 1181, 128)
	cur[recipes+"WBS13.json"] = recipeOf(old[recipes+"WBS13.json"], 1400, 103)
	repo := repository(t, old)
	row := "| `" + copyOf("WBS06", 1181, 127) + "` | `" + upstream.Commit + "` |\n"
	md := read(t, repo, upstreamMD) + "| File | YOW commit |\n| --- | --- |\n" + row + "\nAfter.\n"
	write(t, repo, upstreamMD, md)
	base := serve(t, map[string][]byte{upstream.Commit: archive(t, old), next: archive(t, cur)})

	code, out := sh(t, base, repo, "-commit", next, "-dry-run")
	if code != 0 {
		t.Fatal(out)
	}
	contains(t, out, copyOf("WBS13", 1400, 103)+" is new")
	if _, err := os.Stat(filepath.Join(repo, "pkg/recipes/WBS13/1400")); !os.IsNotExist(err) {
		t.Fatal("a dry run made a folder", err)
	}
	code, out = sh(t, base, repo, "-commit", next)
	if code != 0 {
		t.Fatal(out)
	}
	contains(t, out, copyOf("WBS06", 1181, 128)+" is new; "+copyOf("WBS06", 1181, 127)+" stays: keep or delete it by hand")
	if strings.Contains(out, "Record by hand") {
		t.Error(out)
	}
	for name, want := range map[string]string{
		copyOf("WBS06", 1181, 127): old[recipes+"WBS06.json"], copyOf("WBS06", 1181, 128): cur[recipes+"WBS06.json"],
		copyOf("WBS13", 1311, 103): old[recipes+"WBS13.json"], copyOf("WBS13", 1400, 103): cur[recipes+"WBS13.json"],
		// The rows keep the commit each file came from; new ones follow them.
		upstreamMD: "- **Pinned commit:** `" + next + "` (committed 2030-01-02). The constant\n| File | YOW commit |\n| --- | --- |\n" + row +
			"| `" + copyOf("WBS06", 1181, 128) + "` | `" + next + "` |\n| `" + copyOf("WBS13", 1400, 103) + "` | `" + next + "` |\n\nAfter.\n",
	} {
		if got := read(t, repo, name); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestARowOfTheTableIsReplaced(t *testing.T) {
	row := func(name, commit string) string { return "| `" + name + "` | `" + commit + "` |\n" }
	a, b := copyOf("WBS06", 1181, 127), copyOf("WBS13", 1311, 103)
	got, ok := record([]byte(row(a, upstream.Commit)+row(b, upstream.Commit)), a, next)
	if !ok || string(got) != row(a, next)+row(b, upstream.Commit) {
		t.Fatalf("%v %q", ok, got)
	}
}

func TestARecipeThatCannotBeTakenOverIsReported(t *testing.T) {
	old := pinned(t)
	cur := maps.Clone(old)
	cur[recipes+"WBS06.json"] = recipeOf(old[recipes+"WBS06.json"], 70000, 127)
	cur[recipes+"WBS13.json"] = "{"
	cur[recipes+"WBS05.json"] = strings.Replace(old[recipes+"WBS05.json"], `"WBS05"`, `"../../x"`, 1)
	cur[recipes+"WBS04.json"] = recipeOf(old[recipes+"WBS04.json"], 2231, 0)
	repo := repository(t, old)
	base := serve(t, map[string][]byte{upstream.Commit: archive(t, old), next: archive(t, cur)})
	code, out := sh(t, base, repo, "-commit", next)
	if code != 0 {
		t.Fatal(out)
	}
	for _, key := range []string{"WBS06", "WBS13", "WBS05", "WBS04"} {
		contains(t, out, "NOT taken over: "+recipes+key+".json")
	}
	if _, err := os.Stat(filepath.Join(repo, "pkg/recipes/WBS06/70000")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestACopyOfARecipeThatDriftedIsRestored(t *testing.T) {
	old := pinned(t)
	repo := repository(t, old)
	name := copyOf("WBS06", 1181, 127)
	write(t, repo, name, "edited")
	base := serve(t, map[string][]byte{upstream.Commit: archive(t, old)})
	code, out := sh(t, base, repo, "-commit", upstream.Commit)
	if code != 0 || read(t, repo, name) != old[recipes+"WBS06.json"] {
		t.Fatal(out)
	}
	contains(t, out, "WARNING: "+name+" differs", name+" is restored")
}

// A link or a file where a folder belongs must not lead a write elsewhere.
func TestARecipeIsOnlyWrittenIntoPlainFolders(t *testing.T) {
	old := pinned(t)
	cur := maps.Clone(old)
	cur[recipes+"WBS06.json"] = recipeOf(old[recipes+"WBS06.json"], 1200, 127)
	base := serve(t, map[string][]byte{upstream.Commit: archive(t, old), next: archive(t, cur)})
	for name, c := range map[string]struct {
		spoil func(folder string) error
		want  string
	}{
		"a link": {func(folder string) error { return os.Symlink(t.TempDir(), folder) }, "is not a folder"},
		"a file": {func(folder string) error { return os.WriteFile(folder, nil, 0o644) }, "is not a folder"},
		"a folder where the file goes": {func(folder string) error {
			return os.MkdirAll(filepath.Join(folder, "yow127.json"), 0o755)
		}, "not a regular file"},
	} {
		t.Run(name, func(t *testing.T) {
			repo := repository(t, old)
			if err := c.spoil(filepath.Join(repo, "pkg/recipes/WBS06/1200")); err != nil {
				t.Fatal(err)
			}
			code, out := sh(t, base, repo, "-commit", next)
			if code != 1 {
				t.Fatal(code, out)
			}
			contains(t, out, c.want)
		})
	}
}

func TestASyncNeedsThePinnedRecipes(t *testing.T) {
	old := pinned(t)
	t.Run("the copy is missing", func(t *testing.T) {
		repo := repository(t, old)
		if err := os.Remove(filepath.Join(repo, copyOf("WBS06", 1181, 127))); err != nil {
			t.Fatal(err)
		}
		base := serve(t, map[string][]byte{upstream.Commit: archive(t, old)})
		code, out := sh(t, base, repo, "-commit", upstream.Commit)
		if code != 1 {
			t.Fatal(code, out)
		}
		contains(t, out, "-repo")
	})
	t.Run("the recipe of the pinned commit cannot be read", func(t *testing.T) {
		bad := maps.Clone(old)
		bad[recipes+"WBS06.json"] = "{"
		base := serve(t, map[string][]byte{upstream.Commit: archive(t, bad)})
		code, out := sh(t, base, repository(t, old), "-commit", upstream.Commit)
		if code != 1 {
			t.Fatal(code, out)
		}
		contains(t, out, "at the pinned commit")
	})
}
