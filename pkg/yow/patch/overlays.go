package patch

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/trueforge-org/dexafix/pkg/overlay"
)

// ApplyOverlays applies selected overlays to an exact recipe output and repairs the container
// checksums. The model in ref must be the recipe's model. A failed replacement or repair returns no
// image. The returned hash is of the repaired image.
func ApplyOverlays(image []byte, ref overlay.RecipeRef, adapters map[string]overlay.Adapter, selected []overlay.Overlay) (overlay.Result, error) {
	result, err := overlay.Resolve(image, ref, adapters, selected)
	if err != nil {
		return overlay.Result{}, err
	}
	repaired, err := Repair(result.Image, ref.Model)
	if err != nil {
		return overlay.Result{}, err
	}
	result.Image = repaired
	h := sha256.Sum256(repaired)
	result.SHA256 = hex.EncodeToString(h[:])
	return result, nil
}
