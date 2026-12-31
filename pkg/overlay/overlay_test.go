package overlay

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
)

type writeAdapter struct{}

func (writeAdapter) Check(_ Plan, c Content) error {
	if len(c.Data) == 0 {
		return errors.New("empty content")
	}
	return nil
}

type writeChange struct {
	at   int
	data []byte
	fail bool
}

func (c writeChange) Spans() []Span { return []Span{{Start: c.at, End: c.at + len(c.data)}} }
func (c writeChange) Apply(b []byte) error {
	if c.fail {
		return errors.New("apply failed")
	}
	copy(b[c.at:], c.data)
	return nil
}
func (c writeChange) Verify(b []byte) error {
	if !bytes.Equal(b[c.at:c.at+len(c.data)], c.data) {
		return errors.New("not written")
	}
	return nil
}

func (writeAdapter) Resolve(p Plan, c Content, _ []byte) (Change, error) {
	var at int
	if err := json.Unmarshal(p.Config, &at); err != nil {
		return nil, err
	}
	if at < 0 || at+len(c.Data) > 8 {
		return nil, errors.New("bad position")
	}
	return writeChange{at: at, data: c.Data}, nil
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func recipe(b []byte) RecipeRef {
	return RecipeRef{Model: "WBS13", StockVersion: 1311, ID: "df", OutputSHA256: sum(b)}
}

func plan(t *testing.T, r RecipeRef, at int) Plan {
	t.Helper()
	cfg, _ := json.Marshal(at)
	return Plan{Format: FormatPlan, ID: "test", Version: 1, Adapter: "write", Recipe: r, Config: cfg}
}

func TestResolveLeavesTheRecipeAloneWithoutContent(t *testing.T) {
	image := []byte("abcdefgh")
	got, err := Resolve(image, recipe(image), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Image, image) || got.Overlays != nil {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestResolveAppliesSelectedOverlaysAndRecordsTheirInputs(t *testing.T) {
	image := []byte("abcdefgh")
	r := recipe(image)
	got, err := Resolve(image, r, map[string]Adapter{"write": writeAdapter{}}, []Overlay{
		{Plan: plan(t, r, 0), Content: Content{Data: []byte("AB")}},
		{Plan: plan(t, r, 4), Content: Content{Data: []byte("EF")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Image) != "ABcdEFgh" || string(image) != "abcdefgh" || got.SHA256 != sum(got.Image) {
		t.Fatalf("input %q, output %q, hash %q", image, got.Image, got.SHA256)
	}
	if len(got.Overlays) != 2 || got.Overlays[0].Content == "" {
		t.Fatalf("provenance missing: %+v", got.Overlays)
	}
}

func TestResolveRefusesContentForAnotherRecipeAndUnknownAdapters(t *testing.T) {
	image := []byte("abcdefgh")
	r := recipe(image)
	other := plan(t, r, 0)
	other.Recipe.ID = "another"
	for name, selected := range map[string][]Overlay{
		"another recipe": {{Plan: other, Content: Content{Data: []byte("AB")}}},
		"unknown adapter": func() []Overlay {
			p := plan(t, r, 0)
			p.Adapter = "missing"
			return []Overlay{{Plan: p}}
		}(),
		"wrong image": func() []Overlay {
			p := plan(t, r, 0)
			p.Recipe.OutputSHA256 = sum([]byte("other"))
			return []Overlay{{Plan: p}}
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Resolve(image, r, map[string]Adapter{"write": writeAdapter{}}, selected); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestResolveRefusesOverlappingRanges(t *testing.T) {
	image := []byte("abcdefgh")
	r := recipe(image)
	_, err := Resolve(image, r, map[string]Adapter{"write": writeAdapter{}}, []Overlay{
		{Plan: plan(t, r, 1), Content: Content{Data: []byte("XX")}},
		{Plan: plan(t, r, 2), Content: Content{Data: []byte("YY")}},
	})
	if err == nil {
		t.Fatal("overlap accepted")
	}
}

func TestResolveRefusesUnusableChanges(t *testing.T) {
	image := []byte("abcdefgh")
	r := recipe(image)
	for name, selected := range map[string][]Overlay{
		"empty content": {{Plan: plan(t, r, 0)}},
		"outside":       {{Plan: plan(t, r, 7), Content: Content{Data: []byte("XY")}}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Resolve(image, r, map[string]Adapter{"write": writeAdapter{}}, selected); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestParsePlanIsStrict(t *testing.T) {
	r := recipe([]byte("abcdefgh"))
	good, _ := json.Marshal(plan(t, r, 0))
	if _, err := ParsePlan(good); err != nil {
		t.Fatal(err)
	}
	withExtra := append([]byte(`{"extra":1,`), good[1:]...)
	for name, data := range map[string][]byte{"extra field": withExtra, "trailing": append(good, '}')} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParsePlan(data); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}
