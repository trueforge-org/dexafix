// Command yowfirmware inspects and patches scale firmware images with the recipes DexaFix ships. It
// is a developer tool, not part of the binary:
//
//	go run ./tools/yowfirmware inspect --model M FILE
//	go run ./tools/yowfirmware patch --model M [--recipe ID] --stock FILE --out FILE
//	go run ./tools/yowfirmware check --stock-dir DIR
//	go run ./tools/yowfirmware seal RECIPE --stock-dir DIR
//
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
  yowfirmware patch --model M [--recipe ID] --stock FILE --out FILE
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
	f.StringVar(&o.model, "model", "", "the scale model (WS30, WS50, WBS04, ...)")
	f.StringVar(&o.recipe, "recipe", "", "one of DexaFix's own recipes (default: YOW's release)")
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
	set, err := load()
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
	r, err := set.Recipe(o.model)
	if err != nil {
		return err
	}
	image, err := os.ReadFile(o.files[0])
	if err != nil {
		return err
	}
	report, err := patch.NewChecker(r).Inspect(image)
	if err != nil {
		return err
	}
	e := json.NewEncoder(stdout)
	e.SetIndent("", "  ")
	return e.Encode(report)
}

// apply builds YOW's release, or the image of an own recipe.
func apply(set recipe.Set, model, id string, stock []byte) ([]byte, error) {
	r, err := set.Recipe(model)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return patch.Apply(stock, r)
	}
	own, err := set.Own(model, id)
	if err != nil {
		return nil, err
	}
	return patch.ApplyCustom(stock, r, own)
}

func build(set recipe.Set, o options, stdout io.Writer) error {
	stock, err := os.ReadFile(o.stock)
	if err != nil {
		return err
	}
	image, err := apply(set, o.model, o.recipe, stock)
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

func stockImage(dir string, r recipe.Recipe) ([]byte, error) {
	return os.ReadFile(filepath.Join(dir, r.SourceSHA256+".bin"))
}

// check builds every recipe whose stock image is in the directory.
func check(set recipe.Set, o options, stdout io.Writer) error {
	checked, failed := 0, 0
	one := func(model, id string) {
		p, _ := yowprofile.Lookup(model)
		model = p.Name // our name, also in what is printed
		r, err := set.Recipe(model)
		var stock []byte
		if err == nil {
			stock, err = stockImage(o.dir, r)
			if errors.Is(err, fs.ErrNotExist) {
				fmt.Fprintf(stdout, "skip %s %s: no stock image\n", model, id)
				return
			}
		}
		if err == nil {
			_, err = apply(set, model, id, stock)
		}
		checked++
		if err != nil {
			failed++
			fmt.Fprintf(stdout, "FAIL %s %s: %v\n", model, id, err)
			return
		}
		fmt.Fprintf(stdout, "ok %s %s\n", model, id)
	}
	for _, r := range set.YOW {
		one(r.Model, "")
	}
	for _, c := range set.Custom {
		one(c.Model, c.ID)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d recipes failed", failed, checked)
	}
	if checked == 0 {
		return errors.New("no stock image found")
	}
	return nil
}

// seal fills the hashes and the size of an own recipe and writes it back.
func seal(set recipe.Set, o options, stdout io.Writer) error {
	path := o.files[0]
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	own, err := recipe.ParseDraft(data)
	if err != nil {
		return err
	}
	r, err := set.Recipe(own.Model)
	if err != nil {
		return err
	}
	stock, err := stockImage(o.dir, r)
	if err != nil {
		return err
	}
	if own, err = patch.Seal(stock, r, own); err != nil {
		return err
	}
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	_ = e.Encode(own) // strings and numbers only
	if err = os.WriteFile(path, out.Bytes(), 0o644); err == nil {
		fmt.Fprintf(stdout, "%s: sealed, %d bytes, %s\n", path, own.OutputSize, own.OutputSHA256)
	}
	return err
}
