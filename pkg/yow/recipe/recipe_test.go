package recipe

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

const hash = "0000000000000000000000000000000000000000000000000000000000000000"

const goodYOW = `{"format":"YOW-recipe-v1","model":"WBS06","version":1,"sourceSize":1,"outputSize":2,"maxSize":3,
"expansionAt":4,"sourceSha256":"` + hash + `","outputSha256":"` + hash + `","resources":[{}],"writes":[{}]}`

const goodCustom = `{"format":"DexaFix-recipe-v1","id":"one","label":"One","description":"d","model":"WBS03","base":"yow",
"writes":[{"offset":10,"length":2,"hex":"0011","beforeSha256":"` + hash + `"},{"offset":12,"length":1,"hex":"22","beforeSha256":"` + hash + `"}],
"outputSize":100,"outputSha256":"` + hash + `"}`

func TestEveryYOWRecipeLoadsAndAgreesWithThePins(t *testing.T) {
	set, err := Embedded()
	if err != nil || len(set.YOW) != 7 || len(set.Custom) != 0 {
		t.Fatalf("%d YOW recipes, %d own: %v", len(set.YOW), len(set.Custom), err)
	}
	for _, pin := range yowprofile.Firmwares() {
		r, err := set.Recipe(pin.Model)
		if err != nil {
			t.Fatal(pin.Model, err)
		}
		if r.SourceSHA256 != pin.Stock.SHA256 || r.SourceSize != pin.Stock.Size || r.StockVersion != uint32(pin.Stock.Version) ||
			r.OutputSHA256 != pin.Patched.SHA256 || r.OutputSize != pin.Patched.Size || r.Version != uint32(pin.Patched.Version) || r.URL != pin.StockURL {
			t.Errorf("%s differs from the pins", pin.Model)
		}
		want := StatusReleased
		if pin.Model == "WBS05" {
			want = "candidate"
		}
		out, err := set.Expected(pin.Model, "")
		if err != nil || out != (Output{Model: pin.Model, Size: pin.Patched.Size, SHA256: pin.Patched.SHA256, ReleaseStatus: want}) {
			t.Errorf("%s: %+v %v", pin.Model, out, err)
		}
	}
	a, err := YOW("WS30")
	b, err2 := YOW("WBS03")
	if err != nil || err2 != nil || a.Model != "WBS03" || b.OutputSHA256 != a.OutputSHA256 {
		t.Error(err, err2)
	}
	if _, err := YOW("WBS99"); !errors.Is(err, ErrUnknown) {
		t.Error(err)
	}
	for _, name := range []string{"WBS08", "WBS12"} {
		if _, err := YOW(name); !errors.Is(err, ErrUnknown) {
			t.Errorf("YOW(%s) = %v", name, err)
		}
		if _, err := set.Recipe(name); !errors.Is(err, ErrUnknown) {
			t.Errorf("Recipe(%s) = %v", name, err)
		}
	}
	if _, err := parseFor([]byte(goodYOW), "WBS13"); err == nil {
		t.Error("a recipe of another model was accepted")
	}
}

func TestYOWRecipesAreReadStrictly(t *testing.T) {
	if _, err := Parse([]byte(goodYOW)); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string][2]string{
		"an unknown field":   {`"version":1`, `"version":1,"surprise":1`},
		"another format":     {"YOW-recipe-v1", "YOW-recipe-v2"},
		"an unknown model":   {"WBS06", "WBS99"},
		"our name as model":  {"WBS06", "WS30"},
		"no version":         {`"version":1`, `"version":0`},
		"no stock size":      {`"sourceSize":1`, `"sourceSize":0`},
		"no output size":     {`"outputSize":2`, `"outputSize":0`},
		"no maximum size":    {`"maxSize":3`, `"maxSize":0`},
		"no expansion place": {`"expansionAt":4`, `"expansionAt":3`},
		"no stock hash":      {`"sourceSha256":"` + hash, `"sourceSha256":"x`},
		"no output hash":     {`"outputSha256":"` + hash, `"outputSha256":"x`},
		"no resources":       {`"resources":[{}]`, `"resources":[]`},
		"no writes":          {`"writes":[{}]`, `"writes":[]`},
		"a second value":     {`"writes":[{}]}`, `"writes":[{}]} {}`},
		"trailing garbage":   {`"writes":[{}]}`, `"writes":[{}]} x`},
		"not JSON":           {`{"format"`, `"format"`},
	} {
		if _, err := Parse([]byte(strings.Replace(goodYOW, change[0], change[1], 1))); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestOwnRecipesAreReadStrictly(t *testing.T) {
	if _, err := ParseCustom([]byte(goodCustom)); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string][2]string{
		"an unknown field":     {`"id"`, `"expansionSize":1,"id"`},
		"another format":       {"DexaFix-recipe-v1", "YOW-recipe-v1"},
		"a bad id":             {`"one"`, `"../one"`},
		"no label":             {`"One"`, `""`},
		"an unknown model":     {"WBS03", "WBS99"},
		"an unknown base":      {`"yow"`, `"x"`},
		"a negative size":      {`"outputSize":100`, `"outputSize":-1`},
		"a bad output hash":    {`"outputSha256":"` + hash, `"outputSha256":"x`},
		"odd hex":              {`"0011"`, `"001"`},
		"another length":       {`"length":2`, `"length":3`},
		"an empty write":       {`"length":2,"hex":"0011"`, `"length":0,"hex":""`},
		"writes that overlap":  {`"offset":12`, `"offset":11`},
		"a huge offset":        {`"offset":12`, `"offset":2000000000`},
		"a bad before-hash":    {`"beforeSha256":"` + hash, `"beforeSha256":"x`},
		"an unsealed write":    {`,"beforeSha256":"` + hash + `"`, ``},
		"no output size yet":   {`"outputSize":100`, `"outputSize":0`},
		"no output hash yet":   {`"outputSha256":"` + hash + `"`, `"outputSha256":""`},
		"no writes at all":     {`"writes":[`, `"writes":[],"writes":[`},
		"a second JSON object": {`"outputSize":100`, `"outputSize":100}{"a":1`},
	} {
		data := strings.Replace(goodCustom, change[0], change[1], 1)
		if name == "no writes at all" {
			data = goodCustom[:strings.Index(goodCustom, `"writes"`)] + `"writes":[]}`
		}
		if _, err := ParseCustom([]byte(data)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	draft := strings.Replace(goodCustom, `"outputSize":100,"outputSha256":"`+hash+`"`, `"outputSize":0`, 1)
	if _, err := ParseDraft([]byte(draft)); err != nil {
		t.Errorf("an unsealed draft: %v", err)
	}
}

// brokenDir fails to list.
type brokenDir struct{ fstest.MapFS }

func (brokenDir) ReadDir(string) ([]fs.DirEntry, error) { return nil, errors.New("broken") }

func TestASetWithOwnRecipes(t *testing.T) {
	files := fstest.MapFS{"c/one.json": {Data: []byte(goodCustom)}, "c/README.md": {}}
	set, err := load(files, "c", YOW)
	if err != nil || len(set.Custom) != 1 {
		t.Fatal(set.Custom, err)
	}
	for _, model := range []string{"WS30", "WBS03"} {
		out, err := set.Expected(model, "one")
		if err != nil || out != (Output{Model: "WS30", ID: "one", Size: 100, SHA256: hash, ReleaseStatus: StatusCustom}) {
			t.Error(out, err)
		}
	}
	for _, q := range [][2]string{{"WS50", "one"}, {"WS30", "two"}, {"WBS99", "one"}, {"WBS99", ""}} {
		if _, err := set.Expected(q[0], q[1]); !errors.Is(err, ErrUnknown) {
			t.Error(q, err)
		}
	}
	if _, err := set.Own("WBS99", "one"); !errors.Is(err, ErrUnknown) {
		t.Error(err)
	}
	if _, err := set.Recipe("WBS99"); !errors.Is(err, ErrUnknown) {
		t.Error(err)
	}
	if _, err := (Set{}).Expected("WS30", ""); !errors.Is(err, ErrUnknown) {
		t.Error(err)
	}
}

func TestASetThatCannotBeLoaded(t *testing.T) {
	failing := func(string) (Recipe, error) { return Recipe{}, errors.New("no") }
	for name, f := range map[string]func() (Set, error){
		"a YOW recipe that fails": func() (Set, error) { return load(fstest.MapFS{}, "c", failing) },
		"no directory":            func() (Set, error) { return load(brokenDir{}, "c", YOW) },
		"a file that cannot be read": func() (Set, error) {
			return load(fstest.MapFS{"c/x.json/y": {}}, "c", YOW)
		},
		"a bad recipe": func() (Set, error) { return load(fstest.MapFS{"c/x.json": {Data: []byte("{}")}}, "c", YOW) },
		"a file named otherwise": func() (Set, error) {
			return load(fstest.MapFS{"c/two.json": {Data: []byte(goodCustom)}}, "c", YOW)
		},
	} {
		if _, err := f(); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}
