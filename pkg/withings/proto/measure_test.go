package scaleproto

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

var now = time.Unix(1766000000, 0)

func formOf(kv ...string) Form {
	var parts []string
	for i := 0; i < len(kv); i += 2 {
		parts = append(parts, kv[i]+"="+urlEscape(kv[i+1]))
	}
	f, _ := ParseForm("", []byte(strings.Join(parts, "&")))
	return f
}

func urlEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

const sample = `{"measuregrps":[
 {"meastime":1766000000,"algo":218300672,"measures":[{"type":1,"value":73250,"unit":-3},{"type":8,"value":1850,"unit":-2,"position":6},{"type":189,"value":500,"unit":0,"position":6}]},
 {"meastime":1766000000,"measures":[{"type":11,"value":72,"unit":0}]}]}`

func goodForm(groups string, extra ...string) Form {
	kv := []string{"macaddress", "00:24:e4:aa:bb:cc", "devtype", "1", "category", "1", "attribstatus", "0", "measuregrps", groups}
	return formOf(append(kv, extra...)...)
}

func TestParseMeasureOfTheDesignSample(t *testing.T) {
	b, err := ParseMeasure(goodForm(sample, "userid", "17"), now)
	if err != nil {
		t.Fatal(err)
	}
	if b.MAC != "0024E4AABBCC" || b.DevType != 1 || b.Category != 1 || b.AttribStatus != 0 || !reflect.DeepEqual(b.Candidates, []int64{17}) || len(b.Groups) != 2 {
		t.Fatalf("%+v", b)
	}
	g := b.Groups[0]
	pos := 6
	algo := int64(218300672)
	if g.Index != 0 || g.MeasTime != 1766000000 || !g.Trusted || *g.Algo != algo || g.Weight == nil || g.Weight.Value != 73250 || g.Weight.Unit != -3 {
		t.Fatalf("%+v", g)
	}
	if !reflect.DeepEqual(g.Measures[1], Measure{Type: 8, Value: 1850, Unit: -2, Position: &pos}) || !reflect.DeepEqual(g.Types(), []int{1, 8, 189}) {
		t.Fatalf("%+v", g.Measures)
	}
	if string(g.Raw) != `{"algo":218300672,"meastime":1766000000,"measures":[{"type":1,"unit":-3,"value":73250},{"position":6,"type":8,"unit":-2,"value":1850},{"position":6,"type":189,"unit":0,"value":500}]}` {
		t.Errorf("raw %s", g.Raw)
	}
	h := b.Groups[1]
	if h.Weight != nil || h.Algo != nil || !reflect.DeepEqual(h.Types(), []int{11}) {
		t.Fatalf("%+v", h)
	}
}

func TestParseMeasureNormalisesNumbersAndKeepsExtraFields(t *testing.T) {
	groups := `{"measuregrps":[{"meastime":"1766000000","vendor":{"a":[1,2.5]},"measures":[{"type":"1","value":"+73250","unit":"-3","note":"x"},{"type":1,"value":9,"unit":0}]}]}`
	b, err := ParseMeasure(goodForm(groups, "userid", "1", "userid", "2"), now)
	if err != nil {
		t.Fatal(err)
	}
	g := b.Groups[0]
	if g.MeasTime != 1766000000 || g.Weight.Value != 73250 || len(b.Candidates) != 2 {
		t.Fatalf("%+v", g)
	}
	if string(g.Raw) != `{"meastime":1766000000,"measures":[{"note":"x","type":1,"unit":-3,"value":73250},{"type":1,"unit":0,"value":9}],"vendor":{"a":[1,2.5]}}` {
		t.Errorf("raw %s", g.Raw)
	}
	// numbers written as 5.0 or 1e2 are integers to JavaScript
	groups = `{"measuregrps":[{"meastime":1.766e9,"measures":[{"type":1.0,"value":7.3250e4,"unit":-3.0}]}]}`
	if b, err := ParseMeasure(goodForm(groups), now); err != nil || b.Groups[0].Weight.Value != 73250 {
		t.Errorf("%+v %v", b, err)
	}
}

func TestTheTimeOfAGroupIsTrustedFrom2000UntilOneDayAhead(t *testing.T) {
	for meastime, trusted := range map[int64]bool{
		0: false, 946684799: false, 946684800: true, 1766000000: true, 1766000000 + 86400: true, 1766000000 + 86401: false, 0xffffffff: false,
	} {
		groups := fmt.Sprintf(`{"measuregrps":[{"meastime":%d,"measures":[{"type":1,"value":1,"unit":0}]}]}`, meastime)
		b, err := ParseMeasure(goodForm(groups), now)
		if err != nil || b.Groups[0].Trusted != trusted {
			t.Errorf("%d: %v %v", meastime, b.Groups, err)
		}
	}
}

func refusal(t *testing.T, f Form) string {
	t.Helper()
	_, err := ParseMeasure(f, now)
	if err == nil {
		t.Fatal("accepted")
	}
	if !strings.HasPrefix(err.Error(), "measure groups: ") {
		t.Errorf("error text %q", err)
	}
	return Reason(err)
}

func one(measure string) string {
	return `{"measuregrps":[{"meastime":1766000000,"measures":[` + measure + `]}]}`
}

func TestParseMeasureRefusesWithYOWsReasons(t *testing.T) {
	w := `{"type":1,"value":100,"unit":0}`
	big := strings.Repeat(`{"type":2,"value":1,"unit":0},`, 32)
	deep := `{"measuregrps":[{"meastime":1766000000,"measures":[` + w + `],"x":` + strings.Repeat("[", 14) + strings.Repeat("]", 14) + `}]}`
	tooDeep := `{"measuregrps":[{"meastime":1766000000,"measures":[` + w + `],"x":` + strings.Repeat("[", 15) + strings.Repeat("]", 15) + `}]}`
	for name, c := range map[string]struct {
		form   Form
		reason string
	}{
		"no MAC":                    {formOf("measuregrps", sample, "devtype", "1", "category", "1"), "ValueError"},
		"bad MAC":                   {formOf("macaddress", "12345", "measuregrps", sample, "devtype", "1", "category", "1"), "ValueError"},
		"attribstatus text":         {formOf("macaddress", "00:24:e4:aa:bb:cc", "attribstatus", "x", "measuregrps", sample, "devtype", "1", "category", "1"), "ValueError"},
		"attribstatus empty":        {formOf("macaddress", "00:24:e4:aa:bb:cc", "attribstatus", "", "measuregrps", sample, "devtype", "1", "category", "1"), "ValueError"},
		"attribstatus too big":      {formOf("macaddress", "00:24:e4:aa:bb:cc", "attribstatus", "2147483648", "measuregrps", sample, "devtype", "1", "category", "1"), "invalid attribution status"},
		"attribstatus too small":    {formOf("macaddress", "00:24:e4:aa:bb:cc", "attribstatus", "-2147483649", "measuregrps", sample, "devtype", "1", "category", "1"), "invalid attribution status"},
		"devtype text":              {formOf("macaddress", "00:24:e4:aa:bb:cc", "devtype", "x", "category", "1", "measuregrps", sample), "ValueError"},
		"category text":             {formOf("macaddress", "00:24:e4:aa:bb:cc", "devtype", "1", "category", "", "measuregrps", sample), "ValueError"},
		"userid text":               {goodForm(sample, "userid", "x"), "ValueError"},
		"userid zero":               {goodForm(sample, "userid", "0"), "invalid candidate IDs"},
		"userid negative":           {goodForm(sample, "userid", "-3"), "invalid candidate IDs"},
		"userid too big":            {goodForm(sample, "userid", "2147483648"), "invalid candidate IDs"},
		"nine userids":              {goodForm(sample, "userid", "1", "userid", "2", "userid", "3", "userid", "4", "userid", "5", "userid", "6", "userid", "7", "userid", "8", "userid", "9"), "invalid candidate IDs"},
		"no measuregrps":            {formOf("macaddress", "00:24:e4:aa:bb:cc", "devtype", "1", "category", "1"), "ValueError"},
		"not JSON":                  {goodForm(`{"measuregrps":`), "ValueError"},
		"JSON null":                 {goodForm(`null`), "ValueError"},
		"JSON array":                {goodForm(`[]`), "invalid measure groups"},
		"JSON string":               {goodForm(`"x"`), "invalid measure groups"},
		"no groups member":          {goodForm(`{}`), "invalid measure groups"},
		"groups not a list":         {goodForm(`{"measuregrps":{}}`), "invalid measure groups"},
		"no groups":                 {goodForm(`{"measuregrps":[]}`), "invalid measure groups"},
		"33 groups":                 {goodForm(`{"measuregrps":[` + strings.Repeat(`{"meastime":1766000000,"measures":[`+w+`]},`, 32) + `{"meastime":1766000000,"measures":[` + w + `]}]}`), "invalid measure groups"},
		"depth 17":                  {goodForm(tooDeep), "invalid metric metadata"},
		"group not an object":       {goodForm(`{"measuregrps":[5]}`), "ValueError"},
		"group null":                {goodForm(`{"measuregrps":[null]}`), "ValueError"},
		"no meastime":               {goodForm(`{"measuregrps":[{"measures":[` + w + `]}]}`), "ValueError"},
		"meastime fraction":         {goodForm(`{"measuregrps":[{"meastime":1.5,"measures":[` + w + `]}]}`), "ValueError"},
		"meastime negative":         {goodForm(`{"measuregrps":[{"meastime":-1,"measures":[` + w + `]}]}`), "invalid timestamp"},
		"meastime 2^32":             {goodForm(`{"measuregrps":[{"meastime":4294967296,"measures":[` + w + `]}]}`), "invalid timestamp"},
		"meastime beyond safe":      {goodForm(`{"measuregrps":[{"meastime":9007199254740993,"measures":[` + w + `]}]}`), "ValueError"},
		"meastime text beyond safe": {goodForm(`{"measuregrps":[{"meastime":"99999999999999999999","measures":[` + w + `]}]}`), "ValueError"},
		"no measures":               {goodForm(`{"measuregrps":[{"meastime":1766000000}]}`), "invalid measures"},
		"measures not a list":       {goodForm(`{"measuregrps":[{"meastime":1766000000,"measures":{}}]}`), "invalid measures"},
		"empty measures":            {goodForm(one("")), "invalid measures"},
		"33 measures":               {goodForm(one(big + `{"type":2,"value":1,"unit":0}`)), "invalid measures"},
		"measure not an object":     {goodForm(one(`7`)), "ValueError"},
		"value missing":             {goodForm(one(`{"type":1,"unit":0}`)), "ValueError"},
		"type text":                 {goodForm(one(`{"type":"x","value":1,"unit":0}`)), "ValueError"},
		"unit missing":              {goodForm(one(`{"type":1,"value":1}`)), "ValueError"},
		"unit 13":                   {goodForm(one(`{"type":1,"value":1,"unit":13}`)), "invalid unit"},
		"unit -13":                  {goodForm(one(`{"type":1,"value":1,"unit":-13}`)), "invalid unit"},
		"value 2^31":                {goodForm(one(`{"type":2,"value":2147483648,"unit":0}`)), "invalid measure value"},
		"value -2^31-1":             {goodForm(one(`{"type":2,"value":-2147483649,"unit":0}`)), "invalid measure value"},
		"type 0":                    {goodForm(one(`{"type":0,"value":1,"unit":0}`)), "invalid metric metadata"},
		"type 65536":                {goodForm(one(`{"type":65536,"value":1,"unit":0}`)), "invalid metric metadata"},
		"position negative":         {goodForm(one(`{"type":2,"value":1,"unit":0,"position":-1}`)), "invalid metric metadata"},
		"position 65536":            {goodForm(one(`{"type":2,"value":1,"unit":0,"position":65536}`)), "invalid metric metadata"},
		"position fraction":         {goodForm(one(`{"type":2,"value":1,"unit":0,"position":1.5}`)), "invalid metric metadata"},
		"position text":             {goodForm(one(`{"type":2,"value":1,"unit":0,"position":"6"}`)), "invalid metric metadata"},
		"position null":             {goodForm(one(`{"type":2,"value":1,"unit":0,"position":null}`)), "invalid metric metadata"},
		"weight zero":               {goodForm(one(`{"type":1,"value":0,"unit":-3}`)), "invalid weight"},
		"weight negative":           {goodForm(one(`{"type":1,"value":-5,"unit":-3}`)), "invalid weight"},
		"algo negative":             {goodForm(`{"measuregrps":[{"meastime":1766000000,"algo":-1,"measures":[` + w + `]}]}`), "invalid metric metadata"},
		"algo 2^32":                 {goodForm(`{"measuregrps":[{"meastime":1766000000,"algo":4294967296,"measures":[` + w + `]}]}`), "invalid metric metadata"},
		"algo text":                 {goodForm(`{"measuregrps":[{"meastime":1766000000,"algo":"1","measures":[` + w + `]}]}`), "invalid metric metadata"},
		"algo null":                 {goodForm(`{"measuregrps":[{"meastime":1766000000,"algo":null,"measures":[` + w + `]}]}`), "invalid metric metadata"},
		"devtype 2":                 {formOf("macaddress", "00:24:e4:aa:bb:cc", "devtype", "2", "category", "1", "measuregrps", sample), "unexpected device/category"},
		"category 2":                {formOf("macaddress", "00:24:e4:aa:bb:cc", "devtype", "1", "category", "2", "measuregrps", sample), "unexpected device/category"},
		"no category":               {formOf("macaddress", "00:24:e4:aa:bb:cc", "devtype", "1", "measuregrps", sample), "unexpected device/category"},
	} {
		if got := refusal(t, c.form); got != c.reason {
			t.Errorf("%s: %q, want %q", name, got, c.reason)
		}
	}
	// the limits themselves are accepted
	for name, f := range map[string]Form{
		"depth 16":      goodForm(deep),
		"32 measures":   goodForm(one(strings.TrimSuffix(big, ","))),
		"unit -12 / 12": goodForm(one(`{"type":2,"value":1,"unit":-12},{"type":3,"value":1,"unit":12}`)),
		"value -2^31":   goodForm(one(`{"type":2,"value":-2147483648,"unit":0}`)),
		"value 2^31-1":  goodForm(one(`{"type":2,"value":2147483647,"unit":0}`)),
		"type 65535":    goodForm(one(`{"type":65535,"value":1,"unit":0,"position":65535}`)),
		"eight ids":     goodForm(sample, "userid", "1", "userid", "2", "userid", "3", "userid", "4", "userid", "5", "userid", "6", "userid", "7", "userid", "2147483647"),
		"no userid":     goodForm(sample),
		"attrib -2^31":  formOf("macaddress", "00:24:e4:aa:bb:cc", "devtype", "1", "category", "1", "attribstatus", "-2147483648", "measuregrps", sample),
		"algo 2^32-1":   goodForm(`{"measuregrps":[{"meastime":1766000000,"algo":4294967295,"measures":[` + w + `]}]}`),
		"32 groups":     goodForm(`{"measuregrps":[` + strings.TrimSuffix(strings.Repeat(`{"meastime":1766000000,"measures":[`+w+`]},`, 32), ",") + `]}`),
	} {
		if _, err := ParseMeasure(f, now); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// the weight is the first type-1 measure
	b, _ := ParseMeasure(goodForm(one(`{"type":2,"value":1,"unit":0},{"type":1,"value":5,"unit":0},{"type":1,"value":9,"unit":0}`)), now)
	if b.Groups[0].Weight.Value != 5 {
		t.Errorf("%+v", b.Groups[0].Weight)
	}
}

func TestReasonOfAnyOtherError(t *testing.T) {
	if Reason(fmt.Errorf("x")) != "ValueError" || Reason(&MeasureError{"invalid unit"}) != "invalid unit" {
		t.Error("Reason")
	}
}

func TestExternalIDGolden(t *testing.T) {
	for _, c := range []struct {
		device, meastime int64
		types            []int
		want             string
	}{
		{7, 1766000000, []int{1, 8, 189}, "v1:7:1766000000:w"},
		{7, 1766000000, []int{189, 1}, "v1:7:1766000000:w"},
		{7, 1766000000, []int{11}, "v1:7:1766000000:m11"},
		{12, 1766000123, []int{155, 91, 11, 91}, "v1:12:1766000123:m11-91-155"},
		{1, 0, []int{226}, "v1:1:0:m226"},
		{9223372036854775807, 4294967295, []int{1}, "v1:9223372036854775807:4294967295:w"},
	} {
		if got, err := ExternalID(c.device, c.meastime, c.types); err != nil || got != c.want {
			t.Errorf("%+v: %q %v", c, got, err)
		}
	}
	// the input is not reordered
	types := []int{91, 11}
	_, _ = ExternalID(1, 1, types)
	if !reflect.DeepEqual(types, []int{91, 11}) {
		t.Error("ExternalID sorted its argument")
	}
	// 128 characters is the limit
	var many []int
	for i := 0; i < 30; i++ {
		many = append(many, 1000+i)
	}
	if _, err := ExternalID(1, 1766000000, many); err != ErrExternalIDTooLong {
		t.Errorf("%v", err)
	}
	id, err := ExternalID(1, 1766000000, many[:20])
	if err != nil || len(id) > 128 {
		t.Errorf("%q %v", id, err)
	}
}

func TestExternalIDOfAParsedGroupIsStableAcrossAResendWithOtherValues(t *testing.T) {
	a, _ := ParseMeasure(goodForm(one(`{"type":1,"value":73250,"unit":-3},{"type":8,"value":1850,"unit":-2}`)), now)
	b, _ := ParseMeasure(goodForm(one(`{"type":8,"value":1900,"unit":-2},{"type":1,"value":73300,"unit":-3}`)), now)
	ia, _ := ExternalID(3, a.Groups[0].MeasTime, a.Groups[0].Types())
	ib, _ := ExternalID(3, b.Groups[0].MeasTime, b.Groups[0].Types())
	if ia != ib || ia != "v1:3:1766000000:w" {
		t.Errorf("%q %q", ia, ib)
	}
}

func TestParseEvent(t *testing.T) {
	good := func(kv ...string) Form { return formOf(kv...) }
	e, err := ParseEvent(good("type", "116", "epoch", "1766000000", "userid", "17", "data", `{"a":1}`))
	uid := int64(17)
	if err != nil || e.Type != 116 || e.Epoch != 1766000000 || *e.UserID != uid || e.Data != `{"a":1}` {
		t.Fatalf("%+v %v", e, err)
	}
	e, err = ParseEvent(good("type", " 0 ", "epoch", "4102444800"))
	if err != nil || e.Type != 0 || e.UserID != nil || e.Data != "{}" {
		t.Fatalf("%+v %v", e, err)
	}
	if e, err := ParseEvent(good("type", "", "epoch", "946684800", "data", `"x"`)); err != nil || e.Type != 0 {
		t.Errorf("an empty type is 0 in JavaScript: %+v %v", e, err)
	}
	long := `"` + strings.Repeat("x", 15998) + `"`
	if _, err := ParseEvent(good("type", "1", "epoch", "1766000000", "data", long)); err != nil {
		t.Errorf("16000 bytes: %v", err)
	}
	for name, f := range map[string]Form{
		"no type":       good("epoch", "1766000000"),
		"no epoch":      good("type", "1"),
		"type text":     good("type", "x", "epoch", "1766000000"),
		"type negative": good("type", "-1", "epoch", "1766000000"),
		"type 2^31":     good("type", "2147483648", "epoch", "1766000000"),
		"type fraction": good("type", "1.5", "epoch", "1766000000"),
		"epoch text":    good("type", "1", "epoch", "x"),
		"epoch early":   good("type", "1", "epoch", "946684799"),
		"epoch late":    good("type", "1", "epoch", "4102444801"),
		"userid text":   good("type", "1", "epoch", "1766000000", "userid", "x"),
		"userid zero":   good("type", "1", "epoch", "1766000000", "userid", "0"),
		"userid big":    good("type", "1", "epoch", "1766000000", "userid", "2147483648"),
		"data not JSON": good("type", "1", "epoch", "1766000000", "data", "{"),
		"data empty":    good("type", "1", "epoch", "1766000000", "data", ""),
		"data too long": good("type", "1", "epoch", "1766000000", "data", `"`+strings.Repeat("x", 15999)+`"`),
	} {
		if _, err := ParseEvent(f); err == nil || err.Error() != TextInvalidEvent {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzParseMeasure(f *testing.F) {
	f.Add("00:24:e4:aa:bb:cc", "1", "1", "0", "17", sample)
	f.Add("0024e4aabbcc", "1", "1", "", "", `{"measuregrps":[{"meastime":"1766000000","measures":[{"type":"1","value":"73250","unit":"-3"}]}]}`)
	f.Add("x", "2", "0", "9999999999", "-1", `[[[[[[[[[[[[[[[[[[[`)
	f.Add("00:24:e4:aa:bb:cc", "1", "1", "0", "1", `{"measuregrps":[{"meastime":1,"algo":1e400,"measures":[{"type":1,"value":1,"unit":0,"position":null}]}]}`)
	f.Fuzz(func(t *testing.T, mac, devtype, category, attrib, userid, groups string) {
		form := formOf("macaddress", mac, "devtype", devtype, "category", category, "attribstatus", attrib, "userid", userid, "measuregrps", groups)
		b, err := ParseMeasure(form, now)
		if err != nil {
			if Reason(err) == "" {
				t.Fatal("an error without a reason")
			}
			return
		}
		// what is accepted respects every limit of design 6.4
		if b.DevType != 1 || b.Category != 1 || len(b.Groups) < 1 || len(b.Groups) > MaxGroups || len(b.Candidates) > MaxCandidates || len(b.MAC) != 12 {
			t.Fatalf("%+v", b)
		}
		for _, g := range b.Groups {
			if len(g.Measures) < 1 || len(g.Measures) > MaxMeasures || g.MeasTime < 0 || g.MeasTime > 0xffffffff || !json.Valid(g.Raw) {
				t.Fatalf("%+v", g)
			}
			if g.Weight != nil && g.Weight.Value <= 0 {
				t.Fatalf("weight %+v", g.Weight)
			}
			for _, m := range g.Measures {
				if m.Type < 1 || m.Type > 0xffff || m.Unit < -12 || m.Unit > 12 || m.Value < -(1<<31) || m.Value >= 1<<31 {
					t.Fatalf("%+v", m)
				}
			}
			if _, err := ExternalID(1, g.MeasTime, g.Types()); err != nil && err != ErrExternalIDTooLong {
				t.Fatal(err)
			}
		}
	})
}
