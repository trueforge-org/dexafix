package bridgeproto

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// The sleep mat is not a wire model: no command that goes to a scale may name it.
func TestNoScaleCommandAcceptsTheSleepMatAsAModel(t *testing.T) {
	sha := "d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3"
	for name, params := range map[string]map[string]any{
		CmdScanStart:     {"model": "WSM02"},
		CmdArtifactBegin: {"model": "WSM02", "size": 1000, "sha256": sha, "filename": "f.bin"},
	} {
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateParameters(name, raw); err == nil {
			t.Errorf("%s accepts WSM02", name)
		}
	}
}

// The server answers firmware.generate itself, for the mat as for a scale.
func TestTheFirmwareOfASleepMatCanBeAskedFor(t *testing.T) {
	for _, params := range []string{`{"model":"WSM02"}`, `{"model":"WSM02","recipe":"6201/ot105"}`} {
		c, err := ParseBrowserCommand([]byte(`{"id":"c1","operationId":"o1","name":"firmware.generate","parameters":` + params + `}`))
		if err != nil || !strings.Contains(string(c.Parameters), `"model":"WSM02"`) {
			t.Errorf("%s: %+v %v", params, c, err)
		}
	}
	for _, params := range []string{`{}`, `{"model":"WBS99"}`, `{"model":"wsm02"}`, `{"model":"WSM02","recipe":"ot105"}`} {
		if err := ValidateParameters(CmdFirmwareGenerate, []byte(params)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", params, err)
		}
	}
}

func sleepRecord() SleepRecord {
	return SleepRecord{Format: SleepRecordFormat, Model: SleepModel, Name: "Sleep", MAC: "24E42F5A0001",
		HardwareVersion: 0xffffff, BootloaderVersion: 6, FirmwareVersion: 129, GATTLayout: LayoutShared,
		SessionSecret: "0123456789abcdef", CapturedAt: 1_700_000_000}
}

func TestASleepRecordIsChecked(t *testing.T) {
	now := time.Unix(1_700_000_100, 0)
	good := sleepRecord()
	if got, err := ParseSleepRecord(marshal(good), now); err != nil || got != good {
		t.Fatalf("%+v %v", got, err)
	}
	for part, change := range map[string]func(*SleepRecord){
		"Unsupported":  func(r *SleepRecord) { r.Model = "WBS06" },
		"firmware":     func(r *SleepRecord) { r.FirmwareVersion = 9999 },
		"MAC":          func(r *SleepRecord) { r.MAC = "24:e4" },
		"secret":       func(r *SleepRecord) { r.SessionSecret = "x" },
		"GATT":         func(r *SleepRecord) { r.GATTLayout = "other" },
		"bootloader":   func(r *SleepRecord) { r.BootloaderVersion = 0 },
		"capture time": func(r *SleepRecord) { r.CapturedAt = now.Unix() + 1000 },
	} {
		bad := good
		change(&bad)
		if _, err := ParseSleepRecord(marshal(bad), now); err == nil || !strings.Contains(err.Error(), part) {
			t.Errorf("%s: %v", part, err)
		}
	}
	for _, raw := range []string{`[`, `{"extra":1}`, `{"name":"` + strings.Repeat("x", 5000) + `"}`} {
		if _, err := ParseSleepRecord([]byte(raw), now); err == nil {
			t.Errorf("%.20s accepted", raw)
		}
	}
}

func TestOnlyASleepEnrolmentIsTaken(t *testing.T) {
	now := time.Unix(1_700_000_100, 0)
	event := func(name, result string) Event {
		return Event{Kind: KindResult, Name: name, result: json.RawMessage(result)}
	}
	if _, ok, _ := event(CmdEnroll, `{}`).SleepEnrolment(now); ok {
		t.Fatal("a scale's enrolment")
	}
	good := `{"device":` + string(marshal(sleepRecord())) + `,"timeZone":"UTC"}`
	if got, ok, err := event(CmdSleepEnroll, good).SleepEnrolment(now); !ok || err != nil || got.TimeZone != "UTC" {
		t.Fatalf("%+v %v %v", got, ok, err)
	}
	for _, result := range []string{`[]`, `{"device":{}}`} {
		if _, ok, err := event(CmdSleepEnroll, result).SleepEnrolment(now); !ok || err == nil {
			t.Fatalf("%s: %v %v", result, ok, err)
		}
	}
}

func TestABrowserCannotSendWhatOnlyTheServerDoes(t *testing.T) {
	command := func(name, params string) error {
		_, err := ParseBrowserCommand([]byte(`{"id":"a","operationId":"b","name":"` + name + `","parameters":` + params + `}`))
		return err
	}
	if err := command(CmdSleepSetAccount, `{"userId":1,"secret":"0123456789abcdef0123456789abcdef"}`); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if err := command(CmdSleepProbe, `{}`); err != nil {
		t.Fatal(err)
	}
	if !Private(CmdSleepEnroll) || !IsCommand(CmdSleepProbe) || !IsSleepCommand(CmdSleepProbe) || IsSleepCommand(CmdProbe) || len(SleepCommands()) != 13 {
		t.Fatal("the sleep commands")
	}
}

func TestOfASleepResultOnlyTheAllowedMembersPass(t *testing.T) {
	for _, name := range SleepCommands() {
		e := Event{Kind: KindResult, Name: name, result: json.RawMessage(`{"password":"p","session_secret":"s","device":{"session_secret":"s"}}`)}
		if len(e.RawResult()) == 0 {
			t.Fatal("missing raw result")
		}
		out, _ := e.Browser()
		if strings.Contains(string(out.Result), `"s"`) || strings.Contains(string(out.Result), `"p"`) {
			t.Errorf("%s: %s", name, out.Result)
		}
	}
	if _, ok := (Event{Kind: KindProgress, Name: CmdSleepInstall, progress: json.RawMessage(`{}`)}).Operation(); !ok {
		t.Fatal("the install is followed by every panel")
	}
}
