package scaleproto

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

func TestWBS08MeasureLimit(t *testing.T) {
	for _, n := range []int{32, 33, 96, 97} {
		entries := strings.TrimSuffix(strings.Repeat(`{"type":11,"value":1,"unit":0},`, n), ",")
		f := goodForm(fmt.Sprintf(`{"measuregrps":[{"meastime":1766000000,"measures":[%s]}]}`, entries))
		_, err := ParseMeasureLimit(f, now, 96)
		if (err == nil) != (n <= 96) {
			t.Errorf("%d: %v", n, err)
		}
		_, err = ParseMeasure(f, now)
		if (err == nil) != (n <= 32) {
			t.Errorf("default %d: %v", n, err)
		}
	}
}

func TestParseStoreValidatesResult(t *testing.T) {
	good := func(payload string) Form {
		return formOf("userid", "17", "meastime", "1766000000", "devtype", "1", "category", "1", "measures", payload)
	}
	payload := `{"measures":[{"type":130,"value":1,"unit":0,"algo":3,"algo_params":{"a":[1]},"position":3}]}`
	got, err := ParseStore(good(payload), now)
	if err != nil || got.UserID != 17 || !got.Trusted || len(got.Measures) != 1 || string(got.Raw) != payload {
		t.Fatalf("%+v %v", got, err)
	}
	for _, payload := range []string{`{}`, `{"measures":[]}`, `{"measures":[{"type":0,"value":1,"unit":0}]}`, `{"measures":[{"type":1,"value":1,"unit":0,"algo":-1}]}`, `{"measures":[{"type":1,"value":1,"unit":0,"algo_params":` + strings.Repeat("[", 18) + strings.Repeat("]", 18) + `} ]}`} {
		if _, err := ParseStore(good(payload), now); err == nil {
			t.Errorf("accepted %s", payload)
		}
	}
	for _, f := range []Form{formOf(), formOf("userid", "0", "meastime", "1", "devtype", "1", "category", "1", "measures", payload), formOf("userid", "17", "meastime", "-1", "devtype", "1", "category", "1", "measures", payload)} {
		if _, err := ParseStore(f, now); err == nil {
			t.Error("accepted bad form")
		}
	}
}

func FuzzParseStore(f *testing.F) {
	f.Add("17", "1766000000", "1", "1", "0", `{"measures":[{"type":130,"value":1,"unit":0}]}`)
	f.Add("0", "-1", "2", "1", "x", `{"measures":[{"type":1,"value":1,"unit":0}]}`)
	f.Fuzz(func(t *testing.T, user, timestamp, devtype, category, attrib, payload string) {
		form := formOf("userid", user, "meastime", timestamp, "devtype", devtype, "category", category, "attribstatus", attrib, "measures", payload)
		r, err := ParseStore(form, now)
		if err != nil {
			if Reason(err) == "" {
				t.Fatal("error without reason")
			}
			return
		}
		if r.UserID < 1 || r.UserID > maxInt32 || r.MeasTime < 0 || r.MeasTime > maxUint32 || len(r.Measures) < 1 || len(r.Measures) > MaxMeasures || !json.Valid(r.Raw) {
			t.Fatalf("invalid result: %+v", r)
		}
		for _, m := range r.Measures {
			switch m.Type {
			case 11, 130, 135, 136, 137, 138:
			default:
				t.Fatalf("unsupported type: %d", m.Type)
			}
			if m.Unit < -12 || m.Unit > 12 || m.Value < -(1<<31) || m.Value >= 1<<31 {
				t.Fatalf("invalid measure: %+v", m)
			}
		}
	})
}

func TestFeatureIDsHelper(t *testing.T) {
	for _, c := range []struct {
		name string
		u    RosterUser
		want []int
	}{
		{"ecg", RosterUser{CS: "2,1,20"}, []int{devicemodel.FeatureECG}},
		{"pacemaker", RosterUser{Pacemaker: true}, []int{devicemodel.FeaturePacemaker}},
		{"athlete", RosterUser{BodyType: BodyAthlete}, []int{devicemodel.FeatureAthlete}},
		{"nerve 19", RosterUser{CS: "2,19"}, []int{devicemodel.FeatureNerveResponse}},
		{"nerve 23", RosterUser{CS: "2,23"}, []int{devicemodel.FeatureNerveResponse}},
		{"nerve both", RosterUser{CS: "2,19,23"}, []int{devicemodel.FeatureNerveResponse}},
		{"all in order", RosterUser{CS: "2,1,20,19", Pacemaker: true, BodyType: BodyAthlete},
			[]int{devicemodel.FeatureECG, devicemodel.FeaturePacemaker, devicemodel.FeatureAthlete, devicemodel.FeatureNerveResponse}},
		{"none", RosterUser{CS: "2,1,3"}, nil},
	} {
		if got := FeatureIDs(c.u); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestWBS08FeatureReplyAndScreenChoice(t *testing.T) {
	m := model(t, "WBS08")
	check(t, "features", FeatureReply(m, []RosterUser{{ID: 17, CS: "2,20,19,23", BodyType: BodyAthlete, Pacemaker: true}, {ID: 18}}), 200, `{"status":0,"body":{"device_features":[],"user_features":[{"userid":17,"featureids":[{"id":4,"active":true},{"id":50,"active":true},{"id":67,"active":true},{"id":30,"active":true}]},{"userid":18,"featureids":[]}]}}`+"\n")
	check(t, "old model", FeatureReply(model(t, "WBS13"), nil), 200, `{"status":0,"body":{"device_features":[],"user_features":[]}}`+"\n")
	e, err := NewRosterEntry(m, RosterUser{ID: 17, AgeYears: 30, HeightCM: 180, ReferenceKg: 80, CS: "2,1,20"}, now)
	if err != nil || e.CS != "2,1,20" {
		t.Fatalf("%+v %v", e, err)
	}
	check(t, "store", StoreReply(m, 123), 200, `{"status":0,"body":{"measuregrps":[{"grpid":123}]}}`+"\n")
}
