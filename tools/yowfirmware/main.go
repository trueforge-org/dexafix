// Command yowfirmware inspects and patches scale firmware images with the recipes DexaFix ships. It
// is a developer tool, not part of the binary:
//
//	go run ./tools/yowfirmware inspect --model M FILE
//	go run ./tools/yowfirmware patch --model M [--recipe REF] --stock FILE --out FILE
//	go run ./tools/yowfirmware check --stock-dir DIR
//	go run ./tools/yowfirmware seal RECIPE --stock-dir DIR
//
// REF is a recipe of the model, <stock version>/<id> (1181/yow127); without it the model's default.
// seal reads the model and the stock version from the folder of the file, pkg/recipes/<model>/<stock
// version>/<id>.json, and the base from that folder; it writes the canonical DexaFix-recipe-v2
// format.
// A stock directory holds the stock images as <sha256>.bin. The tool makes no network connection and
// talks to no scale.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

const usage = `usage:
  yowfirmware inspect --model M FILE
  yowfirmware patch --model M [--recipe REF] --stock FILE --out FILE
  yowfirmware check --stock-dir DIR
  yowfirmware seal RECIPE --stock-dir DIR
`

var exit = os.Exit

func main() { exit(run(os.Args[1:], recipe.Embedded, os.Stdout, os.Stderr)) }

var errUsage = errors.New("usage")

type options struct {
	model, recipe, stock, out, dir string
	files                          []string
}

// parse reads the flags, which may come before and after the file names.
func parse(args []string, stderr io.Writer) (options, error) {
	var o options
	f := flag.NewFlagSet("yowfirmware", flag.ContinueOnError)
	f.SetOutput(stderr)
	f.StringVar(&o.model, "model", "", "the model (WS30, WS50, WBS04, ..., WBS08, or WSM02)")
	f.StringVar(&o.recipe, "recipe", "", "a recipe of the model, <stock version>/<id> (default: its pinned release)")
	f.StringVar(&o.stock, "stock", "", "the stock image")
	f.StringVar(&o.out, "out", "", "the file to write; it must not exist")
	f.StringVar(&o.dir, "stock-dir", "", "a directory with stock images named <sha256>.bin")
	for {
		if err := f.Parse(args); err != nil {
			return o, errUsage
		}
		if f.NArg() == 0 {
			return o, nil
		}
		o.files = append(o.files, f.Arg(0))
		args = f.Args()[1:]
	}
}

// run is main without the process: it returns the exit code.
func run(args []string, load func() (recipe.Set, error), stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	o, err := parse(args[1:], stderr)
	var command func(recipe.Set, options, io.Writer) error
	switch {
	case err != nil:
	case args[0] == "inspect" && o.model != "" && len(o.files) == 1:
		command = inspect
	case args[0] == "patch" && o.model != "" && o.stock != "" && o.out != "" && len(o.files) == 0:
		command = build
	case args[0] == "check" && o.dir != "" && len(o.files) == 0:
		command = check
	case args[0] == "seal" && o.dir != "" && len(o.files) == 1:
		command = seal
	}
	if command == nil {
		fmt.Fprint(stderr, usage)
		return 2
	}
	var set recipe.Set
	if args[0] != "seal" { // a draft is not a recipe yet, so seal reads its folder only
		set, err = load()
	}
	if err == nil {
		err = command(set, o, stdout)
	}
	if err != nil {
		fmt.Fprintln(stderr, "yowfirmware:", err)
		return 1
	}
	return 0
}

func inspect(set recipe.Set, o options, stdout io.Writer) error {
	image, err := os.ReadFile(o.files[0])
	if err != nil {
		return err
	}
	report, err := patch.InspectSet(set, image, o.model)
	if err != nil {
		return err
	}
	e := json.NewEncoder(stdout)
	e.SetIndent("", "  ")
	return e.Encode(report)
}

func build(set recipe.Set, o options, stdout io.Writer) error {
	stock, err := os.ReadFile(o.stock)
	if err != nil {
		return err
	}
	e, err := set.Get(o.model, o.recipe)
	if err != nil {
		return err
	}
	image, err := patch.Build(stock, e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(o.out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(image)
	if err = errors.Join(err, f.Close()); err == nil {
		fmt.Fprintf(stdout, "%s: %d bytes written\n", o.out, len(image))
	}
	return err
}

func stockImage(dir, sha256 string) ([]byte, error) {
	return os.ReadFile(filepath.Join(dir, sha256+".bin"))
}

// check builds every recipe whose stock image is in the directory.
func check(set recipe.Set, o options, stdout io.Writer) error {
	checked, failed := 0, 0
	for _, e := range set.All() {
		stock, err := stockImage(o.dir, e.SourceSHA256)
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(stdout, "skip %s %s: no stock image\n", e.Model, e.Ref)
			continue
		}
		if err == nil {
			_, err = patch.Build(stock, e)
		}
		checked++
		if err != nil {
			failed++
			fmt.Fprintf(stdout, "FAIL %s %s: %v\n", e.Model, e.Ref, err)
			continue
		}
		fmt.Fprintf(stdout, "ok %s %s\n", e.Model, e.Ref)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d recipes failed", failed, checked)
	}
	if checked == 0 {
		return errors.New("no stock image found")
	}
	return nil
}

// seal fills the hashes and the size of a derived recipe and writes it back in the canonical
// DexaFix recipe format. The folder of the file says the model and the stock version, and holds
// the base.
func seal(_ recipe.Set, o options, stdout io.Writer) error {
	path, _ := filepath.Abs(o.files[0]) // without a working directory the read below fails
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	derived, err := recipe.ParseDraft(data)
	if err != nil {
		return err
	}
	folder := filepath.Dir(path)
	model := filepath.Base(filepath.Dir(folder))
	p, ok := yowprofile.Lookup(model)
	if !ok || p.YOWKey != model {
		return fmt.Errorf("%s is not the folder of a model", model)
	}
	version, err := recipe.StockVersion(filepath.Base(folder))
	if err != nil {
		return err
	}
	if m, _ := yowprofile.Lookup(derived.Model); m.Name != p.Name {
		return errors.New("the recipe is for another model than its folder")
	}
	if derived.ID+".json" != filepath.Base(path) {
		return errors.New("the file is not named after the recipe's id")
	}
	files := os.DirFS(folder)
	base, err := recipe.Base(files, model, version, derived.Base)
	if err != nil {
		return err
	}
	stock, err := stockImage(o.dir, base.SourceSHA256)
	if err != nil {
		return err
	}
	if derived, err = patch.Seal(stock, base, derived); err != nil {
		return err
	}
	if err = unlike(files, derived); err != nil {
		return err
	}
	derived.Format = recipe.FormatRecipeV2
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	_ = e.Encode(derived) // strings and numbers only
	if err = os.WriteFile(path, out.Bytes(), 0o644); err == nil {
		fmt.Fprintf(stdout, "%s: sealed, %d bytes, %s\n", path, derived.OutputSize, derived.OutputSHA256)
	}
	return err
}

// unlike refuses a derived recipe that gives the image of another recipe of its folder.
func unlike(folder fs.FS, derived recipe.Recipe) error {
	names, _ := fs.Glob(folder, "*.json") // the pattern is sound
	for _, name := range names {
		if name == derived.ID+".json" {
			continue
		}
		data, _ := fs.ReadFile(folder, name) // Base read them all
		var other struct {
			OutputSHA256 string `json:"outputSha256"`
		}
		if json.Unmarshal(data, &other) == nil && other.OutputSHA256 == derived.OutputSHA256 {
			return fmt.Errorf("the recipe gives the image of %s", name)
		}
	}
	return nil
}
