package cmd

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/overlay"
	"github.com/trueforge-org/dexafix/pkg/overlay/x509anchor"
	"github.com/trueforge-org/dexafix/pkg/shared/mtls"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

// initCA is a plan that replaces a CA, with the file that secrets init made for that CA.
type initCA struct {
	overlay.Overlay
	folder string // of devices/
	at     int
	length int
}

// initCAs runs secrets init and gives the plans of every recipe with the CA files it wrote.
func initCAs(t *testing.T) map[string][]initCA {
	t.Helper()
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("../pkg/overlay/catalog/plans/*/*/*.json")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]initCA{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := overlay.ParsePlan(data)
		if err != nil {
			t.Fatal(err)
		}
		if plan.Adapter != x509anchor.Name {
			continue
		}
		c := initCA{folder: strings.ToLower(plan.Recipe.Model)}
		if strings.HasSuffix(plan.ID, "-ca-wup01") {
			c.folder = "wup01"
		}
		var site struct{ Certificate struct{ Offset, Length int } }
		if err := json.Unmarshal(plan.Config, &site); err != nil {
			t.Fatal(err)
		}
		c.at, c.length = site.Certificate.Offset, site.Certificate.Length
		c.Plan = plan
		c.Content.Data = []byte(readFile(t, filepath.Join(d["host"], dirDevices, c.folder), fileDeviceCA))
		out[plan.Recipe.OutputSHA256] = append(out[plan.Recipe.OutputSHA256], c)
	}
	return out
}

func TestTheOverlayPlansTakeTheCAFilesOfSecretsInit(t *testing.T) {
	seen := map[string]int{}
	for _, cas := range initCAs(t) {
		for _, c := range cas {
			seen[c.folder]++
			if err := (x509anchor.Adapter{}).Check(c.Plan, c.Content); err != nil {
				t.Errorf("%s with devices/%s/ca.pem: %v", c.Plan.ID, c.folder, err)
			}
		}
	}
	for folder, want := range map[string]int{"wbs08": 1, "wbs13": 1, "wsm02": 2, "wup01": 2} {
		if seen[folder] != want {
			t.Errorf("%d plans take devices/%s/ca.pem, want %d", seen[folder], folder, want)
		}
	}
}

// TestEachCAOfARealImageIsReplacedOnItsOwn runs when DEXAFIX_TEST_FIRMWARE_DIR holds the stock images.
// It switches every combination of the plans of a recipe on: a CA whose plan is on becomes the one of
// secrets init, and one whose plan is off stays Withings'.
func TestEachCAOfARealImageIsReplacedOnItsOwn(t *testing.T) {
	dir := os.Getenv("DEXAFIX_TEST_FIRMWARE_DIR")
	if dir == "" {
		t.Skip("DEXAFIX_TEST_FIRMWARE_DIR is not set")
	}
	set, err := recipe.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	adapters := map[string]overlay.Adapter{x509anchor.Name: x509anchor.Adapter{}}
	for output, cas := range initCAs(t) {
		e, ok := set.ByOutput(output)
		if !ok {
			t.Fatalf("no recipe gives %s", output)
		}
		stock, err := os.ReadFile(filepath.Join(dir, e.SourceSHA256+".bin"))
		if err != nil {
			t.Fatal(err)
		}
		image, err := patch.Build(stock, e)
		if err != nil {
			t.Fatal(err)
		}
		for on := range 1 << len(cas) {
			t.Run(fmt.Sprintf("%s %s %0*b", e.Model, e.Ref, len(cas), on), func(t *testing.T) {
				var selected []overlay.Overlay
				for i, c := range cas {
					if on&(1<<i) != 0 {
						selected = append(selected, c.Overlay)
					}
				}
				got, err := patch.ApplyOverlays(image, cas[0].Plan.Recipe, adapters, selected)
				if err != nil {
					t.Fatal(err)
				}
				if on == 0 && !bytes.Equal(got.Image, image) {
					t.Fatal("the image changed with every plan off")
				}
				for i, c := range cas {
					cert, err := x509.ParseCertificate(certificateAt(got.Image[c.at : c.at+c.length]))
					if err != nil {
						t.Fatal(err)
					}
					_, ours, err := mtls.PublicKeyPEM(string(c.Content.Data))
					if err != nil {
						t.Fatal(err)
					}
					if isOurs := bytes.Equal(cert.Raw, ours); isOurs != (on&(1<<i) != 0) {
						t.Errorf("%s: the CA in the image is ours: %v", c.Plan.ID, isOurs)
					}
					if !strings.EqualFold(cert.Subject.CommonName, c.folder) {
						t.Errorf("%s: the CA is named %s", c.Plan.ID, cert.Subject.CommonName)
					}
				}
				if _, err := patch.Inspect(got.Image, e.Model); err != nil {
					t.Fatalf("the image does not pass inspection: %v", err)
				}
			})
		}
	}
}

// certificateAt cuts what is left of a longer certificate after a shorter one.
func certificateAt(b []byte) []byte { return b[:3+int(b[2])] }
