package matsim

import (
	"strings"
	"testing"
	"time"
)

func TestMatNewValidateClockQueryAndClient(t *testing.T) {
	m, err := New("00:24:e4:aa:00:01", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if m.Firmware != DefaultFirmware || m.MfgID != DefaultMfgID || m.Battery != DefaultBattery || m.Host != DefaultHost {
		t.Fatalf("defaults %+v", m)
	}
	if got := m.query(); got != "appliver=129&appname=WSM02&apppfm=device" {
		t.Fatalf("query %q", got)
	}
	if m.Clock != nil {
		t.Fatal("a fresh mat has no fixed clock")
	}
	if _, err := m.NewClient("127.0.0.1:1", ClientOptions{}); err != nil {
		t.Fatal(err)
	}
	c, err := m.NewClient("127.0.0.1:1", ClientOptions{})
	if err != nil || c.opts.Host != DefaultHost || c.opts.Addr != "127.0.0.1:1" {
		t.Fatalf("%+v %v", c, err)
	}
	c, _ = m.NewClient("127.0.0.1:1", ClientOptions{Host: "other"})
	if c.opts.Host != "other" {
		t.Fatalf("host %q", c.opts.Host)
	}
	m.Host = "given"
	c, _ = m.NewClient("127.0.0.1:1", ClientOptions{})
	if c.opts.Host != "given" {
		t.Fatalf("host %q", c.opts.Host)
	}
	empty := &Mat{MAC: "00:24:e4:aa:00:01", Secret: "s", Host: ""}
	c, err = empty.NewClient("127.0.0.1:1", ClientOptions{})
	if err != nil || c.opts.Host != DefaultHost {
		t.Fatalf("%+v %v", c, err)
	}
	fixed := time.Unix(1766000000, 0)
	m.Clock = func() time.Time { return fixed }
	if !m.now().Equal(fixed) {
		t.Fatal("clock")
	}
	_ = (&Mat{}).now()
	if _, err := m.NewClient("a", ClientOptions{}); err != nil {
		t.Fatal(err)
	}
	bad := *m
	bad.MAC = "bad"
	if _, err := bad.NewClient("a", ClientOptions{}); err == nil {
		t.Fatal("invalid mat accepted")
	}
	bad = *m
	bad.Secret = ""
	if err := bad.Validate(); err == nil {
		t.Fatal("empty secret accepted")
	}
}

func TestValidMAC(t *testing.T) {
	for _, ok := range []string{"00:24:e4:aa:00:01", "00-24-E4-AA-00-01"} {
		if !validMAC(ok) {
			t.Errorf("%q rejected", ok)
		}
	}
	for _, bad := range []string{"", "0024e4aa0001", "00:24:e4:aa:00:0g", "00:24:e4:aa:00", "00:24:e4:aa:00:01:02", "00x24:e4:aa:00:01"} {
		if validMAC(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestScenarioValidate(t *testing.T) {
	valid := Scenario{Steps: []Step{
		{Kind: StepProbe}, {Kind: StepLogin, Chunked: true, WrongSecret: true},
		{Kind: StepLive, Live: []LiveSample{}}, {Kind: StepCSV},
		{Kind: StepSummary, Summary: &SummaryData{}},
		{Kind: StepActivity, Activity: &ActivityStep{DebugData: `{"a":1}`}},
		{Kind: StepEvent, Event: &EventStep{Type: 74, Epoch: 1, Data: `{"a":1}`}},
		{Kind: StepDelete}, {Kind: StepDrop},
	}}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := []Scenario{
		{},
		{Steps: []Step{{Kind: "unknown"}}},
		{Steps: []Step{{Kind: StepSummary}}},
		{Steps: []Step{{Kind: StepActivity}}},
		{Steps: []Step{{Kind: StepActivity, Activity: &ActivityStep{DebugData: "{"}}}},
		{Steps: []Step{{Kind: StepEvent}}},
		{Steps: []Step{{Kind: StepEvent, Event: &EventStep{Type: -1}}}},
		{Steps: []Step{{Kind: StepEvent, Event: &EventStep{Type: 256}}}},
		{Steps: []Step{{Kind: StepEvent, Event: &EventStep{Epoch: -1}}}},
		{Steps: []Step{{Kind: StepEvent, Event: &EventStep{Epoch: 1 << 32}}}},
		{Steps: []Step{{Kind: StepEvent, Event: &EventStep{Data: "{"}}}},
	}
	for i, sc := range bad {
		if err := sc.Validate(); err == nil || !strings.HasPrefix(err.Error(), "matsim: ") {
			t.Errorf("%d: %v", i, err)
		}
	}
}
