package scalesim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Step kinds.
const (
	StepLogin    = "login"     // /once, /session new and the calls the model makes after it
	StepUpload   = "upload"    // one /measure batchstore with a weigh-in
	StepDrop     = "drop"      // the connection dies: no session delete, the session is abandoned
	StepResend   = "resend"    // the last upload again, byte for byte
	StepBadClock = "bad-clock" // an upload whose measurement time is before 2000-01-01
	StepUnknown  = "unknown"   // a call to a path/action the server is not expected to serve
)

// Step is one line of a scenario.
type Step struct {
	Kind string `json:"kind"`
	// User is the userid sent with an upload; Users sends several (an unsure scale), RosterUser
	// sends the first user of the roster the server gave at login; none of them sends no userid.
	User       int     `json:"user,omitempty"`
	Users      []int   `json:"users,omitempty"`
	RosterUser bool    `json:"rosterUser,omitempty"`
	WeightKg   float64 `json:"weightKg,omitempty"` // default 73.25
	// Impedance adds the impedance types 177, 178 and 189, the phases 201 to 203 and the status 207
	// to the weigh-in (WBS13); WBS08 always sends its synthetic 83-value fixture.
	Impedance bool `json:"impedance,omitempty"`
	// Expect is the HTTP status the server should answer (default 200); it is also the status
	// field of the reply.
	Expect int `json:"expect,omitempty"`
	// WrongSecret makes a login hash with a different secret.
	WrongSecret bool `json:"wrongSecret,omitempty"`
	// Path and Action are the request of an unknown step (default /v2/unknown, action future).
	Path   string `json:"path,omitempty"`
	Action string `json:"action,omitempty"`
}

// Scenario is a scripted run, as data.
type Scenario struct {
	Name  string `json:"name,omitempty"`
	Steps []Step `json:"steps"`
}

// DefaultScenario is what Session plays: log in, upload one weigh-in without a userid.
func DefaultScenario() Scenario {
	return Scenario{Name: "default", Steps: []Step{{Kind: StepLogin}, {Kind: StepUpload}}}
}

// ParseScenario reads a scenario from JSON and checks it.
func ParseScenario(data []byte) (Scenario, error) {
	var sc Scenario
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sc); err != nil {
		return Scenario{}, fmt.Errorf("scalesim: scenario: %w", err)
	}
	if err := sc.Validate(); err != nil {
		return Scenario{}, err
	}
	return sc, nil
}

// Validate checks the kinds and the values of the steps.
func (sc Scenario) Validate() error {
	if len(sc.Steps) == 0 {
		return fmt.Errorf("scalesim: scenario without steps")
	}
	for i, st := range sc.Steps {
		switch st.Kind {
		case StepLogin, StepDrop, StepResend:
		case StepUnknown:
			if st.Path != "" && (!strings.HasPrefix(st.Path, "/") || strings.ContainsAny(st.Path, " \t\r\n")) {
				return fmt.Errorf("scalesim: step %d: path %q must start with / and have no spaces or control characters", i+1, st.Path)
			}
		case StepUpload, StepBadClock:
			if st.WeightKg < 0 || st.WeightKg > 500 {
				return fmt.Errorf("scalesim: step %d: weight %v out of range", i+1, st.WeightKg)
			}
		default:
			return fmt.Errorf("scalesim: step %d: unknown kind %q", i+1, st.Kind)
		}
		if st.Expect != 0 && (st.Expect < 200 || st.Expect > 599) {
			return fmt.Errorf("scalesim: step %d: expect %d is not an HTTP status", i+1, st.Expect)
		}
	}
	return nil
}

func (st Step) want() int {
	if st.Expect != 0 {
		return st.Expect
	}
	if st.Kind == StepUnknown {
		return 404
	}
	return 200
}
