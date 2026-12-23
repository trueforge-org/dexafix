package scalebackend

import (
	"testing"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

func mustModel(t *testing.T, n string) devicemodel.Model {
	t.Helper()
	m, ok := devicemodel.Lookup(n)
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
