package catalog

import (
	"strings"
	"testing"
	"testing/fstest"
)

func planJSON(id, output string) string {
	return `{"format":"DexaFix-overlay-plan-v1","id":"` + id + `","version":1,"adapter":"x509-anchor-v1",` +
		`"recipe":{"model":"WBS13","stockVersion":1311,"id":"df","outputSha256":"` + output + `"},"config":{"a":1}}`
}

const hash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestEmbeddedCatalogIsValid(t *testing.T) {
	c, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if c.Len() != len(c.Plans()) {
		t.Fatalf("catalog length %d differs from its plans", c.Len())
	}
}

func TestLoadParsesEveryPlanInOrder(t *testing.T) {
	fsys := fstest.MapFS{
		"plans/b.json":     {Data: []byte(planJSON("b", hash))},
		"plans/a.json":     {Data: []byte(planJSON("a", strings.Repeat("f", 64)))},
		"plans/README":     {Data: []byte("not a plan")},
		"plans/sub/c.json": {Data: []byte(planJSON("c", hash))},
	}
	c, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	plans := c.Plans()
	if len(plans) != 3 || plans[0].ID != "a" || plans[1].ID != "b" || plans[2].ID != "c" || c.Len() != 3 {
		t.Fatalf("plans: %+v", plans)
	}
	if p, ok := c.Get("b"); !ok || p.Version != 1 {
		t.Fatalf("get: %+v %v", p, ok)
	}
	if _, ok := c.Get("missing"); ok {
		t.Fatal("found a missing plan")
	}
	// The returned slice is a copy.
	plans[0].ID = "changed"
	if p, _ := c.Get("a"); p.ID != "a" {
		t.Fatal("the catalog was changed through the copy")
	}
}

func TestLoadIsStrict(t *testing.T) {
	good := planJSON("a", hash)
	for name, fsys := range map[string]fstest.MapFS{
		"malformed":     {"p.json": {Data: []byte("{")}},
		"unknown field": {"p.json": {Data: []byte(strings.Replace(good, `"config"`, `"extra":1,"config"`, 1))}},
		"trailing data": {"p.json": {Data: []byte(good + "{}")}},
		"unsafe id":     {"p.json": {Data: []byte(planJSON("../a", hash))}},
		"bad hash":      {"p.json": {Data: []byte(planJSON("a", strings.Repeat("G", 64)))}},
		"upper hash":    {"p.json": {Data: []byte(planJSON("a", strings.Repeat("A", 64)))}},
		"duplicate id":  {"a.json": {Data: []byte(planJSON("a", hash))}, "b.json": {Data: []byte(planJSON("a", strings.Repeat("f", 64)))}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(fsys); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}
