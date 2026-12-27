package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

// A write into the application of the synthetic WBS06 image, unsealed.
const draft = `{"format":"DexaFix-recipe-v1","id":"mine","label":"Mine <1>","description":"","model":"WBS06","base":"yow",
"writes":[{"offset":164,"length":2,"hex":"aabb"}]}`

type rig struct {
	dir, stock, recipeFile string
	im                     imagesim.Image
	set                    recipe.Set
}

func newRig(t *testing.T) *rig {
	t.Helper()
	im := imagesim.New("WBS06")
	dir := t.TempDir()
	r := &rig{dir: dir, stock: filepath.Join(dir, im.Recipe.SourceSHA256+".bin"), recipeFile: filepath.Join(dir, "mine.json"),
		im: im, set: recipe.Set{YOW: []recipe.Recipe{im.Recipe, imagesim.New("WBS05S").Recipe}}}
	write(t, r.stock, im.Stock)
	write(t, r.recipeFile, []byte(draft))
	return r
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
	r.wants(t, 0, "sealed", "seal", r.recipeFile, "--stock-dir", r.dir)
	data, err := os.ReadFile(r.recipeFile)
	if err != nil {
		t.Fatal(err)
	}
	own, err := recipe.ParseCustom(data)
	if err != nil || !strings.Contains(string(data), "Mine <1>") {
		t.Fatal(err, string(data))
	}
	r.set.Custom = []recipe.Custom{own}

	released, mine := filepath.Join(r.dir, "released"), filepath.Join(r.dir, "mine.bin")
	r.wants(t, 0, "bytes written", "patch", "--model", "WBS06", "--stock", r.stock, "--out", released)
	if got, err := os.ReadFile(released); err != nil || !bytes.Equal(got, r.im.Release) {
		t.Fatal(err)
	}
	r.wants(t, 1, "file exists", "patch", "--model", "WBS06", "--stock", r.stock, "--out", released)
	r.wants(t, 0, "bytes written", "patch", "--model", "WBS06", "--recipe", "mine", "--stock", r.stock, "--out", mine)

	_, out, _ := r.run("inspect", mine, "--model", "WBS06")
	var report struct{ Model, Classification, SHA256 string }
	if err := json.Unmarshal([]byte(out), &report); err != nil || report.Model != "WBS06" || report.Classification != "custom" || report.SHA256 != own.OutputSHA256 {
		t.Error(out, err)
	}
	// The WBS05S stock image is not there.
	r.wants(t, 0, "skip WBS05S", "check", "--stock-dir", r.dir)
	r.wants(t, 0, "ok WBS06 mine", "check", "--stock-dir", r.dir)
}

func TestFailuresAreReported(t *testing.T) {
	r := newRig(t)
	missing, out := filepath.Join(r.dir, "missing"), filepath.Join(r.dir, "out")
	r.wants(t, 1, "Unsupported", "inspect", "--model", "WBS99", r.stock)
	r.wants(t, 1, "no such file", "inspect", "--model", "WBS06", missing)
	r.wants(t, 1, "size outside", "inspect", "--model", "WBS06", r.recipeFile)
	r.wants(t, 1, "no such file", "patch", "--model", "WBS06", "--stock", missing, "--out", out)
	r.wants(t, 1, "Unsupported", "patch", "--model", "WBS99", "--stock", r.stock, "--out", out)
	r.wants(t, 1, "Unsupported", "patch", "--model", "WBS06", "--recipe", "no", "--stock", r.stock, "--out", out)
	if _, err := os.Stat(out); err == nil {
		t.Error("an image was written after a failure")
	}
	r.wants(t, 1, "no such file", "seal", missing, "--stock-dir", r.dir)
	r.wants(t, 1, "Invalid recipe", "seal", r.stock, "--stock-dir", r.dir)
	r.wants(t, 1, "no such file", "seal", r.recipeFile, "--stock-dir", missing)
	r.wants(t, 1, "no stock image", "check", "--stock-dir", missing)

	empty := *r
	empty.set = recipe.Set{}
	empty.wants(t, 1, "Unsupported", "seal", r.recipeFile, "--stock-dir", r.dir)

	// An own recipe that no longer fits, one for a model without a recipe, and a damaged stock image.
	r.set.Custom = []recipe.Custom{{ID: "old", Model: "WBS06", Base: "stock"}, {ID: "lost", Model: "WBS13"}}
	r.wants(t, 1, "FAIL WBS06 old", "check", "--stock-dir", r.dir)
	r.wants(t, 1, "FAIL WBS13 lost", "check", "--stock-dir", r.dir)
	r.set.Custom = nil
	write(t, r.stock, []byte("damaged"))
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
