package yowbackup

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// export is a backup around the given sections, with the secrets a real one holds.
func export(users, scales, readings string) []byte {
	return []byte(`{"format":"YOW-backup-v1","schemaVersion":1,"exportedAt":"2026-12-20T10:00:00Z",` +
		`"sections":{"settings":[{"key":"display_language","value":"en"}],"users":` + users + `,"scales":` + scales + `,"readings":` + readings +
		`},"accessSettings":[{"key":"admin_password","value":"pbkdf2_sha256$100000$HASHHASH"}]}`)
}

const (
	people = `[{"id":1,"name":" Alex\u0007 ","short_name":"ALX","height_cm":180}]`
	scales = `[{"id":3,"model":"WBS13","mac":"020000000001","secret":"DEVICESECRET"}]`
)

func row(extra string) string {
	return `[{"id":9,"scale_id":3,"user_id":1,"meastime":1700000000,"time_quality":"trusted",` + extra + `}]`
}

const group = `"weight_value":73250,"weight_unit":-3,"measures_json":"[]",` +
	`"group_json":"{\"meastime\":1700000000,\"algo\":5,\"measures\":[{\"type\":1,\"value\":73250,\"unit\":-3},{\"type\":189,\"value\":500,\"unit\":0,\"position\":6}]}"`

func TestABackupIsReadWithoutItsSecretsAndSurvivesTheRoundTrip(t *testing.T) {
	e, err := Parse(export(people, scales, row(group)))
	if err != nil {
		t.Fatal(err)
	}
	r := e.Readings[0]
	if e.Users[0].Name != "Alex" || e.Scales[0].MAC != "020000000001" || len(r.Measures) != 2 || *r.Algo != 5 || *r.Measures[1].Position != 6 || !r.Trusted() {
		t.Fatalf("%+v", e)
	}
	data := e.Encode()
	zipped, err := base64.RawURLEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(zipped))
	if err != nil {
		t.Fatal(err)
	}
	var plain bytes.Buffer
	if _, err := plain.ReadFrom(zr); err != nil {
		t.Fatal(err)
	}
	all, _ := json.Marshal(e)
	for _, secret := range []string{"DEVICESECRET", "HASHHASH", "pbkdf2"} {
		if strings.Contains(plain.String(), secret) || bytes.Contains(all, []byte(secret)) {
			t.Errorf("%q was kept", secret)
		}
	}
	back, err := Decode(data)
	if err != nil || string(back.Readings[0].Group) != string(r.Group) || back.Users[0] != e.Users[0] {
		t.Fatal(err, back)
	}
	// Nothing in it is still a backup.
	if back, err = Decode(Export{}.Encode()); err != nil || len(back.Users)+len(back.Readings) != 0 {
		t.Fatal(err, back)
	}
}

func TestOldRowsWithoutAGroupGetTheirWeight(t *testing.T) {
	for name, c := range map[string]struct {
		row      string
		measures int
	}{
		"weight columns only":     {`"weight_value":73250,"weight_unit":-3,"measures_json":"[]","group_json":null`, 1},
		"weight and measures":     {`"weight_value":73250,"weight_unit":-3,"measures_json":"[{\"type\":1,\"value\":73250,\"unit\":-3}]"`, 1},
		"a heart rate on its own": {`"weight_value":null,"weight_unit":null,"measures_json":"[{\"type\":11,\"value\":61,\"unit\":0}]"`, 1},
	} {
		e, err := Parse(export(people, `[]`, row(c.row)))
		if err != nil || len(e.Readings[0].Measures) != c.measures || !strings.Contains(string(e.Readings[0].Group), `"meastime":1700000000`) {
			t.Errorf("%s: %v %+v", name, err, e.Readings)
		}
	}
	// A backup without the scales section is read too.
	if _, err := Parse([]byte(`{"format":"YOW-backup-v1","schemaVersion":1,"sections":{"users":[],"readings":[]}}`)); err != nil {
		t.Error(err)
	}
}

// many is an array of n rows.
func many(n int, one func(int) string) string {
	all := make([]string, n)
	for i := range all {
		all[i] = one(i)
	}
	return "[" + strings.Join(all, ",") + "]"
}

func TestAHostileBackupIsRefused(t *testing.T) {
	person := func(i int) string { b, _ := json.Marshal(User{ID: int64(i + 1)}); return string(b) }
	scale := func(i int) string { b, _ := json.Marshal(Scale{ID: int64(i + 1)}); return string(b) }
	measures := func(list string) string {
		b, _ := json.Marshal(list)
		return `"measures_json":` + string(b)
	}
	groupOf := func(text string) string {
		b, _ := json.Marshal(text)
		return `"measures_json":"[]","group_json":` + string(b)
	}
	deep := strings.Repeat("[", 20) + strings.Repeat("]", 20)
	deepObject := strings.Repeat(`{"a":`, 20) + "1" + strings.Repeat("}", 20)
	long := strings.Repeat("x", 200)
	one := `{"type":1,"value":1,"unit":0}`
	for name, c := range map[string]struct {
		file []byte
		want error
	}{
		"too large":              {make([]byte, MaxBytes+1), errTooBig},
		"not JSON":               {[]byte("nope"), errFormat},
		"another format":         {[]byte(`{"format":"x","schemaVersion":1}`), errFormat},
		"a newer version":        {[]byte(`{"format":"YOW-backup-v1","schemaVersion":2}`), errFormat},
		"no sections":            {[]byte(`{"format":"YOW-backup-v1","schemaVersion":1}`), errFormat},
		"users are no array":     {export(`{}`, `[]`, `[]`), errFormat},
		"scales are no array":    {export(`[]`, `1`, `[]`), errFormat},
		"readings are no array":  {export(`[]`, `[]`, `null`), errFormat},
		"a person is no object":  {export(`[1]`, `[]`, `[]`), errPerson},
		"a scale is no object":   {export(`[]`, `[1]`, `[]`), errScale},
		"a reading is no object": {export(`[]`, `[]`, `[1]`), errReading},
		"too many people":        {export(many(MaxPeople+1, person), `[]`, `[]`), errRows},
		"too many scales":        {export(`[]`, many(MaxScales+1, scale), `[]`), errRows},
		"too many readings":      {export(`[]`, `[]`, many(MaxRows+1, func(int) string { return "{}" })), errRows},
		"a person without id":    {export(`[{"name":"a"}]`, `[]`, `[]`), errPerson},
		"a long name":            {export(`[{"id":1,"name":"`+long+`"}]`, `[]`, `[]`), errPerson},
		"the same person twice":  {export(`[{"id":1},{"id":1}]`, `[]`, `[]`), errRepeated},
		"a scale without id":     {export(`[]`, `[{}]`, `[]`), errScale},
		"a long model":           {export(`[]`, `[{"id":1,"model":"`+long+`"}]`, `[]`), errScale},
		"the same scale twice":   {export(`[]`, `[{"id":1},{"id":1}]`, `[]`), errRepeated},
		"an unknown person":      {export(`[]`, `[]`, row(group)), errReading},
		"a time out of range":    {export(people, `[]`, `[{"meastime":-1}]`), errReading},
		"long measures":          {export(people, `[]`, row(measures(strings.Repeat(" ", maxGroup+1)))), errReading},
		"measures no JSON":       {export(people, `[]`, row(measures("x"))), errReading},
		"measures too deep":      {export(people, `[]`, row(measures(deep))), errReading},
		"measures of text":       {export(people, `[]`, row(measures(`[{"type":"1"}]`))), errReading},
		"no measures at all":     {export(people, `[]`, row(measures("[]"))), errReading},
		"a long group":           {export(people, `[]`, row(groupOf(strings.Repeat(" ", maxGroup+1)))), errReading},
		"a group no JSON":        {export(people, `[]`, row(groupOf("x"))), errReading},
		"a null group":           {export(people, `[]`, row(groupOf("null"))), errReading},
		"a deep group":           {export(people, `[]`, row(groupOf(deepObject))), errReading},
		"a group of text":        {export(people, `[]`, row(groupOf(`{"measures":"x"}`))), errReading},
		"too many measures":      {export(people, `[]`, row(measures(many(MaxMeasures+1, func(int) string { return one })))), errReading},
		"a bad algorithm":        {export(people, `[]`, row(groupOf(`{"algo":-1,"measures":[`+one+`]}`))), errReading},
		"a bad type":             {export(people, `[]`, row(measures(`[{"type":0,"value":1,"unit":0}]`))), errReading},
		"a bad value":            {export(people, `[]`, row(measures(`[{"type":1,"value":9999999999,"unit":0}]`))), errReading},
		"a bad unit":             {export(people, `[]`, row(measures(`[{"type":1,"value":1,"unit":13}]`))), errReading},
		"a bad position":         {export(people, `[]`, row(measures(`[{"type":1,"value":1,"unit":0,"position":-1}]`))), errReading},
	} {
		if _, err := Parse(c.file); !errors.Is(err, c.want) || err.Error() == "" {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestTheDataOfAPreviewIsCheckedLikeAFile(t *testing.T) {
	zipped := func(b []byte) string {
		var out bytes.Buffer
		zw := gzip.NewWriter(&out)
		zw.Write(b)
		zw.Close()
		return base64.RawURLEncoding.EncodeToString(out.Bytes())
	}
	whole, _ := base64.RawURLEncoding.DecodeString(zipped([]byte("hello")))
	for name, c := range map[string]struct {
		data string
		want error
	}{
		"not base64": {"!!", errPayload},
		"not gzip":   {"aGVsbG8", errPayload},
		"cut off":    {base64.RawURLEncoding.EncodeToString(whole[:len(whole)-4]), errPayload},
		"a bomb":     {zipped(make([]byte, MaxBytes+100)), errTooBig},
		"no backup":  {zipped([]byte("{}")), errFormat},
	} {
		if _, err := Decode(c.data); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A newer YourOwnWeigh marks readings as imported, gives people a body type, and its access settings
// hold accounts and the sign-in provider's secret in plain text.
func TestANewerBackupIsAcceptedAndItsAccountsAreDropped(t *testing.T) {
	secrets := []string{"DEVICESECRET", "owner@example.com", "pbkdf2_sha256$100000$ACCOUNTHASH", "OIDCCLIENTSECRET"}
	file := []byte(`{"format":"YOW-backup-v1","schemaVersion":1,"sections":{` +
		`"settings":[{"key":"oidc_client_secret","value":"OIDCCLIENTSECRET"}],` +
		`"users":[{"id":1,"name":"Alex","short_name":"ALX","body_type":1,"password_hash":"pbkdf2_sha256$100000$ACCOUNTHASH"}],` +
		`"scales":[{"id":3,"model":"WBS13","mac":"020000000001","secret":"DEVICESECRET"}],` +
		`"readings":[{"id":1,"scale_id":null,"user_id":1,"attribution":"import","meastime":1700000000,"time_quality":"trusted",` + group + `}]},` +
		`"accessSettings":[{"key":"accounts","value":"[{\"email\":\"owner@example.com\",\"password\":\"pbkdf2_sha256$100000$ACCOUNTHASH\"}]"},` +
		`{"key":"oidc_client_secret","value":"OIDCCLIENTSECRET"}]}`)
	e, err := Parse(file)
	if err != nil || len(e.Users) != 1 || len(e.Readings) != 1 || e.Readings[0].ScaleID != nil {
		t.Fatal(err, e)
	}
	zipped, _ := base64.RawURLEncoding.DecodeString(e.Encode())
	zr, err := gzip.NewReader(bytes.NewReader(zipped))
	if err != nil {
		t.Fatal(err)
	}
	var kept bytes.Buffer
	if _, err := kept.ReadFrom(zr); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(&kept, "%+v", e)
	for _, r := range e.Readings {
		kept.Write(r.Group)
	}
	for _, secret := range secrets {
		if strings.Contains(kept.String(), secret) {
			t.Errorf("%q was kept", secret)
		}
	}
	// A refusal says nothing of what was in the file.
	_, err = Parse(bytes.Replace(file, []byte(`"user_id":1`), []byte(`"user_id":"OIDCCLIENTSECRET"`), 1))
	if err == nil || strings.Contains(err.Error(), "OIDC") {
		t.Error(err)
	}
}

// A person's body type is kept through the preview; anything but the two known ones is none.
func TestThePersonsBodyTypeIsRead(t *testing.T) {
	for given, want := range map[string]BodyType{`"athlete"`: "athlete", `"standard"`: "standard", `null`: "", `"giant"`: "", `1`: ""} {
		e, err := Parse([]byte(`{"format":"YOW-backup-v1","schemaVersion":1,"sections":{"users":[{"id":1,"body_type":` + given + `}],"readings":[]}}`))
		if err != nil || e.Users[0].BodyType != want {
			t.Error(given, e.Users, err)
			continue
		}
		if back, err := Decode(e.Encode()); err != nil || back.Users[0].BodyType != want {
			t.Error("after a preview", given, back.Users, err)
		}
	}
}
