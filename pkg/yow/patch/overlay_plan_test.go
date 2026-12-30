package patch_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/overlay"
	"github.com/trueforge-org/dexafix/pkg/overlay/x509anchor"
	"github.com/trueforge-org/dexafix/pkg/shared/mtls"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

const plansDir = "../../overlay/catalog/plans"

// caPlan is a shipped plan that replaces the CA of a model, its site and the recipe it names.
type caPlan struct {
	plan   overlay.Plan
	recipe recipe.Entry
	site   struct {
		Pointer     struct{ Offset, Width int }
		Length      struct{ Offset, Width int }
		Certificate struct{ Offset, Length int }
	}
}

// eachCAPlan runs f for every plan of the catalog that replaces a CA.
func eachCAPlan(t *testing.T, f func(*testing.T, caPlan)) {
	t.Helper()
	files, err := filepath.Glob(plansDir + "/*/*/*.json")
	if err != nil {
		t.Fatal(err)
	}
	set, err := recipe.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	models := map[string]bool{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := overlay.ParsePlan(data)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if plan.Adapter != x509anchor.Name {
			continue
		}
		models[plan.Recipe.Model] = true
		t.Run(plan.ID, func(t *testing.T) {
			p := caPlan{plan: plan}
			if err := json.Unmarshal(plan.Config, &p.site); err != nil {
				t.Fatal(err)
			}
			var ok bool
			p.recipe, ok = set.ByOutput(plan.Recipe.OutputSHA256)
			if r := p.recipe; !ok || r.Model != plan.Recipe.Model || r.Recipe.ID != plan.Recipe.ID ||
				r.Recipe.StockVersion != plan.Recipe.StockVersion {
				t.Fatalf("the plan names %+v, the recipe with that output is %s %s", plan.Recipe, r.Model, r.Ref)
			}
			f(t, p)
		})
	}
	for _, m := range []string{"WBS08", "WBS13", "WSM02"} {
		if !models[m] {
			t.Errorf("no plan replaces the CA of a %s", m)
		}
	}
}

func TestTheCAPlansAcceptTheCAThatSecretsInitMakes(t *testing.T) {
	eachCAPlan(t, func(t *testing.T, p caPlan) {
		cert, _ := mtls.NewCompactCA(p.plan.Recipe.Model)
		if err := (x509anchor.Adapter{}).Check(p.plan, overlay.Content{Data: []byte(cert)}); err != nil {
			t.Fatal(err)
		}
		large, _ := mtls.NewCA() // the deployment's own CA is not one that the device can hold
		if err := (x509anchor.Adapter{}).Check(p.plan, overlay.Content{Data: []byte(large)}); err == nil {
			t.Fatal("a CA that does not fit was accepted")
		}
	})
}

func TestNoRecipeWritesWhereItsCAPlanDoes(t *testing.T) {
	eachCAPlan(t, func(t *testing.T, p caPlan) {
		for _, own := range [][2]int{
			{p.site.Pointer.Offset, p.site.Pointer.Width}, {p.site.Length.Offset, p.site.Length.Width},
			{p.site.Certificate.Offset, p.site.Certificate.Length},
		} {
			for _, w := range p.recipe.Recipe.Writes {
				if w.Offset < own[0]+own[1] && own[0] < w.Offset+w.Length {
					t.Errorf("the recipe writes at %#x, inside the site at %#x", w.Offset, own[0])
				}
			}
		}
	})
}

// TestTheRealImagesTakeOurCA runs when DEXAFIX_TEST_FIRMWARE_DIR holds the stock images.
func TestTheRealImagesTakeOurCA(t *testing.T) {
	dir := os.Getenv("DEXAFIX_TEST_FIRMWARE_DIR")
	if dir == "" {
		t.Skip("DEXAFIX_TEST_FIRMWARE_DIR is not set")
	}
	eachCAPlan(t, func(t *testing.T, p caPlan) {
		model := p.plan.Recipe.Model
		stock, err := os.ReadFile(filepath.Join(dir, p.recipe.SourceSHA256+".bin"))
		if err != nil {
			t.Fatal(err)
		}
		image, err := patch.Build(stock, p.recipe)
		if err != nil {
			t.Fatal(err)
		}
		cert, _ := mtls.NewCompactCA(model)
		_, der, err := mtls.PublicKeyPEM(cert)
		if err != nil {
			t.Fatal(err)
		}
		got, err := patch.ApplyOverlays(image, p.plan.Recipe, map[string]overlay.Adapter{x509anchor.Name: x509anchor.Adapter{}},
			[]overlay.Overlay{{Plan: p.plan, Content: overlay.Content{Data: []byte(cert)}}})
		if err != nil {
			t.Fatal(err)
		}
		at := p.site.Certificate.Offset
		if len(got.Image) != len(image) || !bytes.Equal(got.Image[at:at+len(der)], der) {
			t.Fatal("our CA is not in the image")
		}
		// Nothing changes but the certificate, its length and the checksums of the container.
		may := map[int]bool{}
		allow := func(from, n int) {
			for i := range n {
				may[from+i] = true
			}
		}
		allow(at, p.site.Certificate.Length)
		allow(p.site.Length.Offset, p.site.Length.Width)
		sums := []int{0x14, 0x28, 0x3C, 0x80, len(image) - 4}
		if model == "WBS13" {
			sums = []int{16, 84}
		}
		for _, sum := range sums {
			allow(sum, 4)
		}
		for i := range image {
			if image[i] != got.Image[i] && !may[i] {
				t.Fatalf("byte %#x changed", i)
			}
		}
		report, err := patch.Inspect(got.Image, model)
		if err != nil || report.Class != patch.Custom || report.Version != p.recipe.Recipe.Version {
			t.Fatalf("the image does not pass inspection: %+v, %v", report, err)
		}
	})
}
