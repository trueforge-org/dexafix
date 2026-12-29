package matgateway

import (
	"testing"
	"time"

	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
)

func TestACalibrationReplyHoldsTheStreamWithinABound(t *testing.T) {
	now := time.Unix(1800000000, 0)
	l, _ := newTestLive(t, LiveOptions{Now: func() time.Time { return now }})
	r, p := sessionRequest(t, "00:11:22:aa:bb:cc")
	reply := liveReply(testKeyA, "192.0.2.1:8446", "live")
	reply.LiveSeconds = 3600
	reply.Controls = []matapi.Control{{Op: 99}, {Mat: "001122AABBCC", Op: matapi.ControlOpSetCalibration, Entry: 310}}
	l.observe(r, p, reply)
	now = now.Add(MaxLiveHold - time.Second)
	if got := l.Stats().Bindings; got != 1 {
		t.Fatalf("the binding ended early: %d", got)
	}
	now = now.Add(time.Second)
	if got := l.Stats().Bindings; got != 0 {
		t.Fatalf("the hold is not bounded: %d", got)
	}
}
