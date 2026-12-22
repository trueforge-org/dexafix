package bridgeproto

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	yowcommon "github.com/trueforge-org/dexafix/pkg/yow/common"
)

// Enrolment is what device.enroll answers with: the checked record (with the secret) and the time
// zone the command carried. It is never sent to a browser.
type Enrolment struct {
	Record   yowcommon.Record
	TimeZone string
}

// reply returns the command and result of a successful reply, looking inside the event that
// operation.get returns.
func (e Event) reply() (string, json.RawMessage) {
	if e.Kind != KindResult {
		return "", nil
	}
	if e.Name != CmdOperationGet {
		return e.Name, e.result
	}
	var inner struct {
		Kind, Name string
		Result     json.RawMessage
	}
	if json.Unmarshal(e.result, &inner) != nil || inner.Kind != KindResult {
		return "", nil
	}
	return inner.Name, inner.Result
}

// Settles reports whether this reply to operation.get ends what was asked about: it failed, or it
// holds the final event of that operation.
func (e Event) Settles(operation string) bool {
	if e.Kind != KindResult {
		return e.Kind == KindError
	}
	var inner struct{ Kind, OperationID string }
	return json.Unmarshal(e.result, &inner) == nil && inner.OperationID == operation &&
		(inner.Kind == KindResult || inner.Kind == KindError)
}

// Enrolment returns the enrolment of a device.enroll result. ok is false for any other event; err
// is set when the record fails the checks of section 7.3 (see yowcommon.ParseRecord).
//
// yow:mirror bridge/src/yow_bridge/application.py#execute
func (e Event) Enrolment(now time.Time) (Enrolment, bool, error) {
	name, result := e.reply()
	if name != CmdEnroll {
		return Enrolment{}, false, nil
	}
	var in struct {
		Device   json.RawMessage `json:"device"`
		TimeZone *string         `json:"timeZone"`
	}
	var record bytes.Buffer
	if json.Unmarshal(result, &in) != nil || json.Compact(&record, in.Device) != nil {
		return Enrolment{}, true, errors.New("The bridge sent no device record")
	}
	rec, err := yowcommon.ParseRecord(record.Bytes(), now)
	if err != nil {
		return Enrolment{}, true, err
	}
	out := Enrolment{Record: rec}
	if in.TimeZone != nil {
		out.TimeZone = *in.TimeZone
	}
	return out, true, nil
}

var secretRE = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)

// Secret returns the secret of a device.reveal_secret result.
func (e Event) Secret() (string, bool) {
	name, result := e.reply()
	var in struct {
		Secret string `json:"secret"`
	}
	if name != CmdRevealSecret || json.Unmarshal(result, &in) != nil || !secretRE.MatchString(in.Secret) {
		return "", false
	}
	return in.Secret, true
}
