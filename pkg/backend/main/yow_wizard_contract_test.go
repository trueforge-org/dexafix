package mainbackend

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestTheBackendAcceptsCommandsFromTheWizard(t *testing.T) {
	// The frontend's Node harness records these requests from the real wizard script.
	// Replay the raw JSON so the test cannot hide unknown or missing envelope members.
	data, err := os.ReadFile("../../frontend/testdata/wizard_commands.json")
	if err != nil {
		t.Fatal(err)
	}
	var commands []json.RawMessage
	if err := json.Unmarshal(data, &commands); err != nil {
		t.Fatal(err)
	}
	if len(commands) == 0 {
		t.Fatal("the wizard command fixture is empty")
	}
	generated := make(map[string]bool)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for i, raw := range commands {
		var entry struct {
			Name       string `json:"name"`
			Parameters struct {
				Model  string `json:"model"`
				Recipe string `json:"recipe"`
			} `json:"parameters"`
		}
		name := fmt.Sprintf("%02d", i+1)
		if json.Unmarshal(raw, &entry) == nil {
			name += " " + entry.Name
			if entry.Name == "firmware.generate" {
				generated[entry.Parameters.Model] = true
				name += " " + entry.Parameters.Model
				if entry.Parameters.Recipe != "" {
					name += " recipe " + entry.Parameters.Recipe
				}
			}
		}
		t.Run(name, func(t *testing.T) {
			if _, err := yowBrowserCommand(raw, models.User{Timezone: "UTC"}, now); err != nil {
				t.Fatalf("Invalid bridge command: %v", err)
			}
		})
	}
	for _, model := range []string{"WBS13", "WSM02"} {
		if !generated[model] {
			t.Errorf("the wizard command fixture lacks firmware.generate for %s", model)
		}
	}
}
