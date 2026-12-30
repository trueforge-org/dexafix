package patch

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/overlay"
)

type oneByteAdapter struct{}

func (oneByteAdapter) Check(_ overlay.Plan, c overlay.Content) error {
	if len(c.Data) != 1 {
		return errors.New("one byte expected")
	}
	return nil
}

type oneByteChange byte

func (oneByteChange) Spans() []overlay.Span { return []overlay.Span{{Start: 0x90, End: 0x91}} }
func (c oneByteChange) Apply(b []byte) error {
	b[0x90] = byte(c)
	return nil
}
func (oneByteChange) Verify(b []byte) error { return nil }

func (oneByteAdapter) Resolve(_ overlay.Plan, c overlay.Content, _ []byte) (overlay.Change, error) {
	return oneByteChange(c.Data[0]), nil
}

func TestApplyOverlaysRepairsTheContainerChecksum(t *testing.T) {
	image := syntheticWBS08(3201, 12)
	sum := sha256.Sum256(image)
	ref := overlay.RecipeRef{Model: "WBS08", StockVersion: 3201, ID: "r", OutputSHA256: hex.EncodeToString(sum[:])}
	selected := []overlay.Overlay{{
		Plan:    overlay.Plan{Adapter: "one", Recipe: ref},
		Content: overlay.Content{Data: []byte{7}},
	}}
	got, err := ApplyOverlays(image, ref, map[string]overlay.Adapter{"one": oneByteAdapter{}}, selected)
	if err != nil {
		t.Fatal(err)
	}
	if got.Image[0x90] != 7 || bytes.Equal(got.Image, image) {
		t.Fatal("overlay was not applied")
	}
	again, err := Repair(got.Image, "WBS08")
	if err != nil || !bytes.Equal(again, got.Image) {
		t.Fatalf("result checksum is not repaired: %v", err)
	}
	if got.SHA256 == ref.OutputSHA256 {
		t.Fatal("result kept the recipe hash")
	}
}

func TestApplyOverlaysReturnsNoImageWhenRepairFails(t *testing.T) {
	image := syntheticWBS08(3201, 12)
	sum := sha256.Sum256(image)
	ref := overlay.RecipeRef{Model: "WBS08", StockVersion: 3201, ID: "r", OutputSHA256: hex.EncodeToString(sum[:])}
	selected := []overlay.Overlay{{Plan: overlay.Plan{Adapter: "one", Recipe: ref}, Content: overlay.Content{Data: []byte{7}}}}
	ref.Model = "unknown"
	selected[0].Plan.Recipe = ref
	if _, err := ApplyOverlays(image, ref, map[string]overlay.Adapter{"one": oneByteAdapter{}}, selected); err == nil {
		t.Fatal("repair for an unknown model was accepted")
	}
}
