package scalebackend

import (
	"testing"

	yowcommon "github.com/trueforge-org/dexafix/pkg/yow/common"
)

func mustModel(t *testing.T, n string) yowcommon.Model {
	t.Helper()
	m, ok := yowcommon.Lookup(n)
	if !ok {
		t.Fatal(n)
	}
	return m
}

func TestOnlyTheReplayingModelsNeedACapture(t *testing.T) {
	if !NeedsCapture(mustModel(t, "WBS06")) || !NeedsCapture(mustModel(t, "WBS04")) || NeedsCapture(mustModel(t, "WBS13")) {
		t.Fatal("only the WBS06 and WBS04 need a capture")
	}
}
