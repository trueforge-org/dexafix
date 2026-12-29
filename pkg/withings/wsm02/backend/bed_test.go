package matbackend

import (
	"testing"
	"time"

	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
)

func TestBedEmptyFailsClosedAndExpires(t *testing.T) {
	var s Service
	if s.BedEmpty(1) {
		t.Fatal("unknown bed is empty")
	}
	s.ObserveBed(0, true, time.Now())
	s.ObserveBed(1, true, time.Now())
	if !s.BedEmpty(1) {
		t.Fatal("recent empty bed not empty")
	}
	s.ObserveBed(1, false, time.Now())
	if s.BedEmpty(1) {
		t.Fatal("occupied bed reported empty")
	}
	s.ObserveBed(2, true, time.Time{})
	if s.BedEmpty(2) {
		t.Fatal("zero observation reported empty")
	}
	s.ObserveBed(3, true, time.Now().Add(-bedFresh+time.Minute))
	if !s.BedEmpty(3) {
		t.Fatal("fresh observation was dropped")
	}
	s.ObserveBed(4, true, time.Now().Add(-bedFresh-time.Second))
	if s.BedEmpty(4) {
		t.Fatal("stale empty bed reported empty")
	}
	s.ObserveBed(5, true, time.Now().Add(bedFutureSkew))
	if !s.BedEmpty(5) {
		t.Fatal("small future skew was dropped")
	}
	s.ObserveBed(6, true, time.Now().Add(bedFutureSkew+time.Minute))
	if s.BedEmpty(6) {
		t.Fatal("far future observation reported empty")
	}
}

func TestLatestBedStateReadsOnlyRecentTrustedStages(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for name, c := range map[string]struct {
		rows  []p.Minute
		empty bool
		ok    bool
	}{
		"none":     {nil, false, false},
		"no stage": {[]p.Minute{{Time: now.Unix()}}, false, false},
		"empty":    {[]p.Minute{{Time: now.Unix() - 30, Stage: new(p.StageEmpty)}}, true, true},
		"occupied": {[]p.Minute{{Time: now.Unix() - 30, Stage: new(1)}}, false, true},
		"newest wins": {[]p.Minute{
			{Time: now.Unix() - 120, Stage: new(p.StageEmpty)},
			{Time: now.Unix() - 60, Stage: new(2)},
			{Time: now.Unix() - 90, Stage: new(p.StageEmpty)},
		}, false, true},
		"stale":  {[]p.Minute{{Time: now.Add(-bedFresh - time.Second).Unix(), Stage: new(p.StageEmpty)}}, false, false},
		"future": {[]p.Minute{{Time: now.Add(bedFutureSkew + time.Second).Unix(), Stage: new(p.StageEmpty)}}, false, false},
	} {
		empty, ok := latestBedState(c.rows, now)
		if empty != c.empty || ok != c.ok {
			t.Errorf("%s: %v %v", name, empty, ok)
		}
	}
	for typ, want := range map[int]struct {
		empty, ok bool
	}{p.EventOutOfBed: {true, true}, p.EventInBed: {false, true}, p.EventAsleep: {false, true}, p.EventAwake: {false, true}, 99: {false, false}} {
		empty, ok := eventBedState(typ)
		if empty != want.empty || ok != want.ok {
			t.Errorf("event %d: %v %v", typ, empty, ok)
		}
	}
}
