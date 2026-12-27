package upstream

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestTheRecipesAreEmbeddedUnchanged(t *testing.T) {
	for _, model := range []string{"WBS02", "WBS03", "WBS04", "WBS05", "WBS05S", "WBS06", "WBS13"} {
		got, ok := Recipe(model)
		onDisk, err := os.ReadFile("data/bridge/src/yow_bridge/firmware/recipes/" + model + ".json")
		if !ok || err != nil || !bytes.Equal(onDisk, got) {
			t.Fatalf("%s: %v %v", model, ok, err)
		}
		var r struct {
			Model string `json:"model"`
		}
		if err := json.Unmarshal(got, &r); err != nil || r.Model != model {
			t.Errorf("%s: model %q, %v", model, r.Model, err)
		}
		// A caller cannot change the embedded data.
		got[0] = 'X'
		if again, _ := Recipe(model); !bytes.Equal(again, onDisk) {
			t.Errorf("%s: Recipe returned shared memory", model)
		}
	}
}

func TestAModelWithoutARecipeHasNone(t *testing.T) {
	for _, model := range []string{"", "WBS99", "wbs02", "WBS02.json", "../recipes/WBS02"} {
		if b, ok := Recipe(model); ok || b != nil {
			t.Errorf("Recipe(%q) = %d bytes, %v", model, len(b), ok)
		}
	}
}
