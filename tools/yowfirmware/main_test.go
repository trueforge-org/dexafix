package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

// A write into the application of the synthetic WBS06 image, unsealed.
const draft = `{"format":"DexaFix-recipe-v1","id":"mine","label":"Mine <1>","description":"","model":"WBS06","base":"yow100",
"writes":[{"offset":164,"length":2,"hex":"aabb"}]}`

type rig struct {
	dir, stock, folder, recipeFile string
	im                             imagesim.Image
	set                            recipe.Set
}

// newRig lays out a tree of recipes on disk with the draft in the folder of its base, and loads the
// recipes of two models.
func newRig(t *testing.T) *rig {
	t.Helper()
	im := imagesim.New("WBS06")
	dir := t.TempDir()
	folder := filepath.Join(dir, "tree", "WBS06", "1000")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	r := &rig{dir: dir, stock: filepath.Join(dir, im.Recipe.SourceSHA256+".bin"), folder: folder,
		recipeFile: filepath.Join(folder, "mine.json"), im: im}
	_, base := im.File()
	write(t, filepath.Join(folder, "yow100.json"), base)
	write(t, r.stock, im.Stock)
	write(t, r.recipeFile, []byte(draft))
	r.load(t, imagesim.Tree(im, imagesim.New("WBS05S")))
	return r
}

func (r *rig) load(t *testing.T, tree fstest.MapFS) {
	t.Helper()
	set, err := recipe.Load(tree, []yowprofile.Firmware{r.im.Pin()})
	if err != nil {
		t.Fatal(err)
	}
	r.set = set
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) run(args ...string) (int, string, string) {
	var out, errs bytes.Buffer
	code := run(args, func() (recipe.Set, error) { return r.set, nil }, &out, &errs)
	return code, out.String(), errs.String()
}

func (r *rig) wants(t *testing.T, code int, text string, args ...string) {
	t.Helper()
	got, out, errs := r.run(args...)
	if got != code || !strings.Contains(out+errs, text) {
		t.Errorf("%v: code %d, want %d with %q\n%s%s", args, got, code, text, out, errs)
	}
}

func TestSealPatchInspectAndCheck(t *testing.T) {
	r := newRig(t)
	// seal reads the folder of the file, never the recipes of the binary.
	r.wants(t, 0, "sealed", "seal", r.recipeFile, "--stock-dir", r.dir)
	data, err := os.ReadFile(r.recipeFile)
	if err != nil {
		t.Fatal(err)
	}
	own, err := recipe.Parse(data)
	if err != nil || own.Format != recipe.FormatRecipeV2 || !strings.Contains(string(data), "Mine <1>") {
		t.Fatal(err, string(data))
	}
	tree := imagesim.Tree(r.im, imagesim.New("WBS05S"))
	path, file := r.im.Derived(own)
	tree[path] = &fstest.MapFile{Data: file}
	r.load(t, tree)

	released, mine := filepath.Join(r.dir, "released"), filepath.Join(r.dir, "mine.bin")
	r.wants(t, 0, "bytes written", "patch", "--model", "WBS06", "--stock", r.stock, "--out", released)
	if got, err := os.ReadFile(released); err != nil || !bytes.Equal(got, r.im.Release) {
		t.Fatal(err)
	}
	r.wants(t, 1, "file exists", "patch", "--model", "WBS06", "--stock", r.stock, "--out", released)
	r.wants(t, 0, "bytes written", "patch", "--model", "WBS06", "--recipe", "1000/mine", "--stock", r.stock, "--out", mine)

	_, out, _ := r.run("inspect", mine, "--model", "WBS06")
	var report struct{ Model, Classification, SHA256 string }
	if err := json.Unmarshal([]byte(out), &report); err != nil || report.Model != "WBS06" || report.Classification != "known_release" || report.SHA256 != own.OutputSHA256 {
		t.Error(out, err)
	}
	// The WBS05S stock image is not there.
	r.wants(t, 0, "skip WBS05S 1000/yow100", "check", "--stock-dir", r.dir)
	r.wants(t, 0, "ok WBS06 1000/mine", "check", "--stock-dir", r.dir)

	// Sealing again, from inside the folder, changes nothing.
	t.Chdir(r.folder)
	r.wants(t, 0, "sealed", "seal", "mine.json", "--stock-dir", r.dir)
}

func TestSealRefusesWhatItsFolderDoesNotAllow(t *testing.T) {
	r := newRig(t)
	at := func(path ...string) string {
		file := filepath.Join(append([]string{r.dir, "tree"}, path...)...)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		return file
	}
	seal := func(want, file, content string) {
		t.Helper()
		write(t, file, []byte(content))
		r.wants(t, 1, want, "seal", file, "--stock-dir", r.dir)
	}
	seal("not the folder of a model", at("WS30", "1000", "mine.json"), draft)
	seal("not the folder of a model", at("x", "1000", "mine.json"), draft)
	seal("folder of a stock version", at("WBS06", "new", "mine.json"), draft)
	seal("another model", at("WBS13", "1000", "mine.json"), draft)
	seal("named after", at("WBS06", "1000", "other.json"), draft)
	if err := os.Remove(filepath.Join(r.folder, "other.json")); err != nil {
		t.Fatal(err)
	}
	seal("no complete recipe", r.recipeFile, strings.Replace(draft, "yow100", "yow5", 1))
	write(t, r.recipeFile, []byte(draft))
	r.wants(t, 1, "no such file", "seal", r.recipeFile, "--stock-dir", filepath.Join(r.dir, "missing"))
	// Another recipe of the folder gives the same image.
	r.wants(t, 0, "sealed", "seal", r.recipeFile, "--stock-dir", r.dir)
	data, err := os.ReadFile(r.recipeFile)
	if err != nil {
		t.Fatal(err)
	}
	seal("the image of mine.json", at("WBS06", "1000", "twin.json"), strings.Replace(string(data), `"id": "mine"`, `"id": "twin"`, 1))
}

func TestFailuresAreReported(t *testing.T) {
	r := newRig(t)
	missing, out := filepath.Join(r.dir, "missing"), filepath.Join(r.dir, "out")
	r.wants(t, 1, "Unsupported", "inspect", "--model", "WBS99", r.stock)
	r.wants(t, 1, "no such file", "inspect", "--model", "WBS06", missing)
	r.wants(t, 1, "size outside", "inspect", "--model", "WBS06", r.recipeFile)
	r.wants(t, 1, "no such file", "patch", "--model", "WBS06", "--stock", missing, "--out", out)
	r.wants(t, 1, "Unsupported", "patch", "--model", "WBS99", "--stock", r.stock, "--out", out)
	r.wants(t, 1, "Unsupported", "patch", "--model", "WBS06", "--recipe", "1000/no", "--stock", r.stock, "--out", out)
	if _, err := os.Stat(out); err == nil {
		t.Error("an image was written after a failure")
	}
	r.wants(t, 1, "hash/length", "patch", "--model", "WBS06", "--stock", r.recipeFile, "--out", out)
	r.wants(t, 1, "no such file", "seal", missing, "--stock-dir", r.dir)
	r.wants(t, 1, "Invalid recipe", "seal", r.stock, "--stock-dir", r.dir)
	r.wants(t, 1, "no stock image", "check", "--stock-dir", missing)

	// A damaged stock image.
	write(t, r.stock, []byte("damaged"))
	r.wants(t, 1, "FAIL WBS06 1000/yow100", "check", "--stock-dir", r.dir)
	r.wants(t, 1, "1 of 1 recipes failed", "check", "--stock-dir", r.dir)
	r.wants(t, 1, "hash/length", "seal", r.recipeFile, "--stock-dir", r.dir)
	if err := os.Remove(r.stock); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(r.stock, 0o700); err != nil {
		t.Fatal(err)
	}
	r.wants(t, 1, "is a directory", "check", "--stock-dir", r.dir)

	var errs bytes.Buffer
	broken := func() (recipe.Set, error) { return recipe.Set{}, errors.New("broken recipes") }
	if code := run([]string{"check", "--stock-dir", r.dir}, broken, &errs, &errs); code != 1 || !strings.Contains(errs.String(), "broken recipes") {
		t.Error(code, errs.String())
	}
}

func TestWrongArgumentsGiveTheUsageAndMainExitsWithTheCodeOfRun(t *testing.T) {
	r := newRig(t)
	for _, args := range [][]string{
		nil, {"x"}, {"inspect"}, {"inspect", "file"}, {"inspect", "--model", "WBS06"}, {"patch", "--model", "WBS06"},
		{"check"}, {"check", "--stock-dir", "d", "file"}, {"seal", "--stock-dir", "d"}, {"check", "--nonsense"},
	} {
		r.wants(t, 2, "", args...)
	}
	oldExit, oldArgs := exit, os.Args
	t.Cleanup(func() { exit, os.Args = oldExit, oldArgs })
	got := -1
	exit = func(code int) { got = code }
	os.Args = []string{"yowfirmware"}
	main()
	if got != 2 {
		t.Errorf("exit code %d", got)
	}
}

func TestInspectReachesWBS08WithoutARecipe(t *testing.T) {
	r := newRig(t)
	path := filepath.Join(r.dir, "wbs08.bin")
	write(t, path, make([]byte, 0x100))
	r.wants(t, 1, "Invalid WBS08 container header", "inspect", "--model", "WBS08", path)
}

func TestTheSleepMatIsInspectedPatchedAndChecked(t *testing.T) {
	r := newRig(t)
	target, fallback := imagesim.NewSleep(129), imagesim.NewSleep(105)
	set, err := recipe.Load(imagesim.Tree(r.im, target, fallback), []yowprofile.Firmware{r.im.Pin(), target.Pin()})
	if err != nil {
		t.Fatal(err)
	}
	r.set = set
	stock := filepath.Join(r.dir, target.Recipe.SourceSHA256+".bin")
	write(t, stock, target.Stock)
	for name, want := range map[string]struct {
		args []string
		im   imagesim.Image
	}{
		"target":   {nil, target},
		"fallback": {[]string{"--recipe", "1000/ot105"}, fallback},
	} {
		out := filepath.Join(r.dir, name+".bin")
		r.wants(t, 0, "bytes written", append([]string{"patch", "--model", "WSM02", "--stock", stock, "--out", out}, want.args...)...)
		if got, err := os.ReadFile(out); err != nil || !bytes.Equal(got, want.im.Release) {
			t.Fatal(name, err)
		}
		_, text, _ := r.run("inspect", out, "--model", "WSM02")
		var report struct{ Model, Classification, SHA256 string }
		if err := json.Unmarshal([]byte(text), &report); err != nil || report.Model != "WSM02" || report.Classification != "known_release" ||
			report.SHA256 != want.im.Recipe.OutputSHA256 {
			t.Error(name, text, err)
		}
	}
	r.wants(t, 0, "ok WSM02 1000/ot129", "check", "--stock-dir", r.dir)
	r.wants(t, 0, "ok WSM02 1000/ot105", "check", "--stock-dir", r.dir)
	out := filepath.Join(r.dir, "none")
	r.wants(t, 1, "Unsupported", "patch", "--model", "WSM02", "--recipe", "1000/ot999", "--stock", stock, "--out", out)
	r.wants(t, 1, "Unsupported", "patch", "--model", "WSM02", "--recipe", "mine", "--stock", stock, "--out", out)
	r.wants(t, 1, "Unsupported", "patch", "--model", "WBS06", "--recipe", "1000/ot105", "--stock", r.stock, "--out", out)
	// A scale's image is not a mat's, nor the reverse.
	r.wants(t, 1, "yowfirmware:", "inspect", "--model", "WSM02", r.stock)
	r.wants(t, 1, "yowfirmware:", "inspect", "--model", "WBS06", stock)
	write(t, stock, []byte("damaged"))
	r.wants(t, 1, "FAIL WSM02 1000/ot129", "check", "--stock-dir", r.dir)
}
