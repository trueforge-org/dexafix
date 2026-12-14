package apiclient

import (
	"encoding/json"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// The Withings details switch crosses the wire as one flag: both halves must be set.
func TestTheSessionUserCarriesTheWithingsDetails(t *testing.T) {
	for name, tc := range map[string]struct {
		allowed, on, want bool
	}{"neither": {false, false, false}, "allowed only": {true, false, false}, "on without permission": {false, true, false}, "both": {true, true, true}} {
		u := models.User{WithingsVerboseAllowed: tc.allowed, WithingsVerbose: tc.on}
		raw, err := json.Marshal(NewSessionUser(u))
		if err != nil {
			t.Fatal(err)
		}
		var su SessionUser
		if err := json.Unmarshal(raw, &su); err != nil {
			t.Fatal(err)
		}
		got := su.Model()
		if su.WithingsDetails != tc.want || got.WithingsVerboseAllowed != tc.want || got.WithingsVerbose != tc.want {
			t.Errorf("%s: %+v, want %v", name, got, tc.want)
		}
	}
}
