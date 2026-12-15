package models

import (
	"reflect"
	"strings"
	"testing"
)

func TestAlgoVersionUnpacksTheFourBytes(t *testing.T) {
	zero, big := int64(0), int64(1)<<32
	for _, c := range []struct {
		algo int64
		want string
	}{
		{218300672, "13.3.1.0"}, {218300416, "13.3.0.0"}, {17171200, "1.6.3.0"}, {16909313, "1.2.4.1"},
		{60202, "0.0.235.42"}, {3, "0.0.0.3"}, {0, ""}, {-5, ""}, {0xFFFFFFFF, "255.255.255.255"}, {big, ""},
	} {
		if got := AlgoVersion(c.algo); got != c.want {
			t.Errorf("AlgoVersion(%d) = %q, want %q", c.algo, got, c.want)
		}
	}
	if got := (ValueMeta{}).AlgoVersion(); got != "" {
		t.Errorf("no algo = %q", got)
	}
	if got := (ValueMeta{Algo: &zero}).AlgoVersion(); got != "" {
		t.Errorf("algo 0 = %q", got)
	}
	v := int64(218300672)
	if got := (ValueMeta{Algo: &v}).AlgoVersion(); got != "13.3.1.0" {
		t.Errorf("algo = %q", got)
	}
}

const bodyScanGroup = `{"grpid":1,"attrib":8,"date":1,"category":1,"deviceid":"d1","hash_deviceid":"h1",
	"model":"Body Scan","modelid":22,"timezone":"Europe/Amsterdam","comment":null,"measures":[
	{"value":75617,"type":1,"unit":-3,"algo":218300672,"fm":131},
	{"value":3680,"type":173,"unit":-3,"position":2,"algo":218300672,"fm":131},
	{"value":3000,"type":173,"unit":-3,"position":7},
	{"value":62,"type":11,"unit":0,"algo":17171200,"fm":3,"algo_params":{ "1": 0 },"apppfmid":9,"appliver":3201},
	{"value":178,"type":6,"unit":-1},
	{"value":5,"type":999,"unit":0,"algo_params":null,"fm":4}]}`

func TestParseWithingsGroupKeepsTheMetadataOfEachValueUnderItsKey(t *testing.T) {
	info, err := ParseWithingsGroup([]byte(bodyScanGroup))
	if err != nil {
		t.Fatal(err)
	}
	i := func(v int) *int { return &v }
	l := func(v int64) *int64 { return &v }
	want := WithingsGroupInfo{
		Attrib: 8, Timezone: "Europe/Amsterdam",
		Device: &DeviceRef{ID: "h1", Model: "Body Scan", ModelID: i(22)},
		Meta: map[string]ValueMeta{
			"weight_kg":                  {Algo: l(218300672), FM: i(131)},
			"fat_free_mass_right_arm_kg": {Algo: l(218300672), FM: i(131), Position: i(2)},
			"fat_free_mass_segment_p7":   {Position: i(7)},
			"heart_pulse_bpm":            {Algo: l(17171200), FM: i(3), AlgoParams: []byte(`{"1":0}`), AppPlatform: i(9), AppVersion: i(3201)},
			"withings_type_999":          {FM: i(4)},
		},
	}
	if !reflect.DeepEqual(info, want) {
		t.Fatalf("got %+v\nwant %+v", info, want)
	}
}

func TestParseWithingsGroupWithoutMetadataGivesNone(t *testing.T) {
	for name, in := range map[string]string{
		"no device":          `{"attrib":0,"model":null,"modelid":null,"deviceid":null,"hash_deviceid":null,"measures":[{"value":1,"type":1,"unit":0}]}`,
		"a negative type":    `{"measures":[{"value":1,"type":-1,"unit":0,"fm":3}]}`,
		"an empty group":     `{}`,
		"oversized settings": `{"measures":[{"value":1,"type":1,"unit":0,"algo_params":"` + strings.Repeat("x", 300) + `"}]}`,
		"broken settings":    `{"measures":[{"value":1,"type":1,"unit":0,"algo_params":nul}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			info, err := ParseWithingsGroup([]byte(in))
			if name == "broken settings" {
				if err == nil {
					t.Fatal("broken JSON must fail")
				}
				return
			}
			if err != nil || info.Device != nil || info.Meta != nil {
				t.Fatalf("info = %+v, %v", info, err)
			}
		})
	}
}

func TestParseWithingsGroupFallsBackToTheDeviceIDAndRefusesWrongTypes(t *testing.T) {
	info, err := ParseWithingsGroup([]byte(`{"deviceid":"d9","model":"Body+"}`))
	if err != nil || info.Device == nil || info.Device.ID != "d9" || info.Device.Model != "Body+" || info.Device.ModelID != nil {
		t.Fatalf("info = %+v, %v", info, err)
	}
	if _, err := ParseWithingsGroup([]byte(`{"model":7}`)); err == nil {
		t.Fatal("a model that is a number must fail")
	}
}
